# greenhouse-cli Specification

A read-only, non-interactive CLI for Greenhouse Recruiting, built in Go. Designed for agents and automation. Primary job: let a hiring manager work their reqs (pipeline counts, candidates per stage, review queue, application detail, scorecards, interviews, activity) without a browser, seeing exactly what their own Greenhouse login sees.

## Design Principles

- Read-only. The CLI never writes to Greenhouse. Advance, reject, skip, feedback, and notes endpoints exist in the web app; adding one is a decision recorded here first.
- Agent-first. JSONL output, no interactive prompts, deterministic.
- Thin wrapper. One server page per call by default; `--all` walks pages. The caller controls data volume.
- Resource-verb pattern: `greenhouse <resource> <verb> [flags]`, consistent with `gh`, `kubectl`, `slack`, `lattice`.
- Composable. Stdout for data, stderr for diagnostics.
- Own-eyes only. Auth is the user's browser session, so output can never exceed what the user sees in the UI.

## Output

JSONL on stdout. Each line is a self-contained JSON object. Fields are `snake_case`.

### List commands

One object per item, then a `_meta` trailer, always present:

```
$ greenhouse job pipeline 4563558006
{"input":"4563558006","job_id":4563558006,"stage":"Application Review","count":5,"order":1,"reviewable":true,"interview_stage_id":7423550006}
{"input":"4563558006","job_id":4563558006,"stage":"Preliminary Phone Screen","count":8,"order":3,"reviewable":false}
{"_meta":{"has_more":false}}
```

### Info commands

Accept one or more arguments; each row echoes `input`. Per-item errors are inline and bump `_meta.error_count`:

```
$ greenhouse application get 54368141006 1
{"input":"54368141006","application_id":54368141006,"person_id":50042688006, ...}
{"input":"1","error":"application_not_found","detail":"No application '1' visible to this user"}
{"_meta":{"has_more":false,"error_count":1}}
```

### Fatal errors

A single JSON object on stderr: `error` (stable code), `detail`, `hint` (concrete recovery command), plus `input`/`endpoint` where relevant.

### Exit codes

`0` success, `1` general or partial failure, `2` auth, `3` rate limited after retries, `4` network.

### Timestamps

Fields named `*_ts`, `*_at` gain an `*_iso` sibling when the value is an epoch number. Greenhouse mostly returns ISO 8601 strings or human dates ("September 14, 2026"); a human date is emitted as-is in its original field and parsed into `*_iso` when the format is known.

### HTML bodies

Scorecard notes, activity bodies, and similar rich text arrive as HTML. They are emitted unchanged in `body` with a `body_text` sibling holding the plain text (tags stripped, entities decoded, block elements separated by newlines).

### Pagination

Two models, by source:

- JSON lists (`job list`): one request per page. `--limit N` caps a page where the endpoint supports it; `--cursor` resumes; `--all` walks every page and still emits one trailer.
- HTML lists (`candidate list`): the server renders fixed 30-row pages and ignores page-size parameters. `--cursor N` is the page number (1-based). `--all` walks pages. `--limit` is rejected with `invalid_flags` on these commands rather than silently returning a different page shape. Continuation is read from the pagination links in the page (`aria-label="Page N"`), never inferred from the row count.

A trailer carrying `error` means the walk stopped early; `next_cursor` on it is the resume point only if the server accepted the cursor.

### Parse errors

An HTML page that lacks the expected markup (no candidate list header `tr.table-header`, no `data-react-class` for the component asked for) is `parse_error` (exit 1), never an empty result. A legitimately empty list (header present, zero `table.person`) is an empty result. Markup that is present but inconsistent (row, cell, and `table.person` counts that disagree; a `table.person` whose ids disagree with its link) is `parse_error`. Fixtures cover each case.

## Global flags

- `--fields a,b,c` project output rows. Requesting a field the row lacks emits `null` for it, never an empty object. `input` and `error` always survive.
- `--all`, `--limit`, `--cursor` as above (list commands).
- `--quiet` suppress stdout; exit code and stderr only.
- `--timeout` overall command deadline.
- `--trace` structured diagnostics on stderr: method, path, status, latency, retries. Never cookies, bodies, names, or emails.
- `--api-url` (env `GREENHOUSE_API_URL`) the Greenhouse host, default `https://app6.greenhouse.io`. Tests point it at `httptest.Server`.

## Transport

Greenhouse's public Harvest API is admin-provisioned and its list endpoints require Site Admin, so it cannot give a hiring manager their own view. The CLI instead speaks the web app's internal endpoints at `<api-url>` as the user's browser session.

Auth is one cookie, `_session_id` on `app6.greenhouse.io` (HttpOnly, server-side Rails session, no client-visible expiry). No refresh token, no rotation: Chrome and the CLI hold separate copies of a cookie that address the same server session, and neither logs the other out. The Cloudflare `cf_clearance` cookie and a browser User-Agent are not required (verified 2026-10-08). The CLI sends `User-Agent: greenhouse-cli/<version>`.

Two kinds of endpoint, both `GET` with the cookie:

1. JSON endpoints. Sent with `Accept: application/json, text/javascript, */*; q=0.01` and `X-Requested-With: XMLHttpRequest`. `.json` suffixes and `format=json` are not honored; the exact paths in CLAUDE.md are used.
2. HTML pages. Some data only exists server-rendered: react-rails components as `<div data-react-class="X" data-react-props="{json}">`, and the candidate list as a plain table. The HTML tokenizer decodes attribute entities once; nothing is unescaped a second time.

Redirects are never followed. A `302` whose `Location` path (parsed as a URL; trailing slash and `.json` stripped) is `/users/sign_in` is `not_authed` (exit 2) with the hint `greenhouse auth login --chrome`. `401` is also `not_authed`. `403` is `forbidden` (exit 1): the session is valid but the user lacks permission. `404` is the resource's `*_not_found` error.

Retries with exponential backoff, `Retry-After` honored: `429`, `502`/`503`/`504`, and an HTML body that positively identifies a Cloudflare challenge ("Just a moment..."). Any other HTML from a JSON endpoint is `parse_error`. Exhausting the retry budget on `429` or on a Cloudflare challenge is `rate_limited` (exit 3); exhausting it on `502`/`503`/`504` is `http_error` (exit 1).

### Application resolution

The application id is the only identifier callers pass. Detail endpoints live under `/people/<person>/applications/<app>/redesign/...`, so `person_id` is resolved first with `GET /applications/<app>`, which answers `302 Location: /people/<person>?application_id=<app>` for any application the user can see (verified on review-stage, interview-stage, and rejected applications). Any other response is `application_not_found`. One resolution per input id, reused for every dependent request of that item. Items are processed sequentially.

### Tenant constants

Numeric status ids are tenant configuration, not Greenhouse constants. They live in one named table in `internal/greenhouse` with the source of each:

| Name | Value | Source |
|---|---|---|
| `stage_status_id` active | `4000005006` | nav and dashboard links, 2026-10-08 |
| `stage_status_id` rejected | `4000000006` | job dashboard `counts.rejected.path` |
| `stage_status_id` hired | `4000003006` | job dashboard `hired.path` |
| `interview_status_id` to schedule | `4000001006` | `pipeline_tasks.needsInterview` |
| `interview_status_id` scheduled | `4000002006` | tasks widget "Upcoming Interviews Today" |
| `interview_status_id` scorecards due | `4000007006` | tasks widget "Scorecards Due" |
| `interview_status_id` take-home to send | `4000004006` | tasks widget |
| `interview_status_id` take-home to grade | `4000005006` | tasks widget |

### Privacy

Rows never carry resume or attachment URLs (`data_url`, `preview_path`, `/person_attachments/...`); the presence of a resume is `has_resume: true`. Traces, errors, and hints carry paths and numeric ids only.

## Commands

### `version`

One row `{"version": ...}` and a trailer.

### `auth login | logout | status`

`auth login --chrome [--profile NAME]` reads `_session_id` from Chrome's cookie store for host `app6.greenhouse.io`, decrypting with the "Chrome Safe Storage" keychain password (one macOS prompt; `GREENHOUSE_CHROME_SAFE_STORAGE_PASSWORD` skips it). Without `--profile`, every profile holding a `_session_id` is validated over the network and the first that authenticates wins (the cookie has no stored expiry to rank by). `auth login --stdin` reads a raw `Cookie:` header value from stdin and keeps only `_session_id`. Either way login validates the session with `GET /dashboard`, reads the user id from the page's `data-key="Greenhouse.userId"` metadata, and stores `{host, cookies:{_session_id}, user_id, auth_method, saved_at}` in `credentials.json` (0600) under `os.UserConfigDir()/greenhouse-cli/`. `GREENHOUSE_COOKIE` (a raw `Cookie:` header value) overrides the file. On success login prints the `auth status` row with `"logged_in":true` as its first key.

`auth status` validates the stored session over the network (there is no local expiry to report) and prints `{user_id, auth_method, saved_at, path, source}`. `user_id` is a number and always comes from the network check. With `GREENHOUSE_COOKIE` the source is `env` and `path`/`saved_at` are omitted. A credentials file whose `host` differs from `--api-url` (case and trailing slash normalized) is `not_authed` before any request. A dead session exits 2 with `not_authed`.

Error codes: `not_authed`, `missing_session_cookie` (stdin without `_session_id`, exit 2), `chrome_auth_failed` (exit 2; the hint names the keychain password when a profile held a cookie that did not decrypt, and sign-in when none did), `invalid_flags` (including `--profile` without `--chrome`).

`auth logout` deletes the file and prints `{"logged_out":true,"path":...}`.

### `job list [--status open|closed|all|draft]`

Source: `GET /alljobs/list?showing=<status>[&page=N]`. Default `open`. Rows:

`id`, `name`, `requisition_id`, `department`, `location`, `active_candidates`, `new_candidates`, `days_open`, `is_template`, `approval_pending`, `following`, `job_tags`, `role_tags`.

Pagination: page 1 carries a trustworthy `total_count`; later pages have returned an empty `jobs` with a wrong `total_count`, so the walk stops on the first empty page and `has_more` is false once a page returns fewer rows than the previous one. `--limit` is not supported (the endpoint has no page-size parameter); it is rejected with `invalid_flags`.

### `job pipeline <job>...`

Source: `GET /sdash/<job>/stages_for_pipeline`. One row per stage, in order:

`input`, `job_id`, `stage`, `order` (1-based), `count`, `reviewable` (`isAppReviewable`), `review_permitted`, `interview_stage_id` (from `appReviewPath`, reviewable stages only).

### `job tasks <job>...`

Source: `GET /sdash/<job>/pipeline_tasks`. One row per job, flattened:

`input`, `job_id`, `application_review_count`, `hiring_manager_review_count`, `needs_decision_all`, `needs_decision_mine`, `needs_interview_all`, `needs_interview_mine`, `interviews_today`, `scorecards_due`, `forms_to_send`, `forms` (`[{name, stage, count}]`), `take_home_to_send`, `take_home_to_grade`, `offers_count` (`offers.count`, null when absent), `alerts_count` (`alerts.totalCount`). Only counts are read from `offers` and `alerts`; their item shapes are unverified and may carry candidate data.

### `candidate list --job <id> [--stage NAME] [--status active|rejected|hired] [--cursor N] [--all]`

Source: `GET /plans/<job>/candidates?hiring_plan_id=<job>&stage_status_id=<status>&type=all[&in_stages=<stage>]&sort=last_activity+desc[&page=N]`, server-rendered HTML: one header table (`tr.table-header`) then one `table.person` per candidate. Default `--status active`. `--stage` is the stage display name as Greenhouse shows it (the server filter is by name). Rows:

`job_id`, `person_id`, `application_id`, `interview_stage_id` (`table.person[current-interview-stage-id]`, omitted when absent), `name`, `company` (`p.title`, verify live: may be current title), `stage`, `status_text`, `interview_kit_pending` (presence of `a.submit-feedback-link`; live this link is on every row, so the field is always true and is slated for removal in the next breaking release).

`div.status` has two shapes. Active rows: `<Stage> · <status text>`. Rejected and hired rows lead with a `span.status-*` and read `<status text> · <Stage>`, e.g. `status_text` "Rejected Sep 30, 2026", `stage` "Hiring Manager Review". `status_text` is verbatim; no date is parsed out. The page is recognized by the header table: header and zero `table.person` is an empty result, no header is `parse_error`. A `table.person` whose `person`/`application` attributes disagree with its link ids is `parse_error`.

`--limit` is rejected with `invalid_flags`. Parsing rules in "Parse errors".

### `review list --job <id> [--stage application_review|hiring_manager_review]`

Sources: `GET /sdash/<job>/pipeline_tasks` to map `--stage` to a `reviewPath` via `reviewableStages[].reviewType` (never by display name), then the `ApplicationReview.Wrapper` props on `GET /applications/review/app_review?hiring_plan_id=<job>&interview_stage_id=<id>`. Default: both reviewable stages, one trailer. Rows:

`job_id`, `review_type`, `application_id` (`applications[].id`), `person_id` (`applications[].person_id`), `position` (1-based order in the queue), `total` (`len(applications)`).

`applications[]` entries are exactly `{id, person_id, url}`; there is no name, date, or source in the props, so the caller uses `application get` for those. `totalApplicationsWithFilter` and `totalApplicationsWithoutFilter` are JSON strings and read `"0"` with five entries queued; the CLI ignores them. A props object without `applications` is `parse_error`; `[]` is an empty queue.

### `application get <app>...`

Sources: resolver, then `GET /people/<person>/applications/<app>/redesign/candidate_details`, `.../application_details`, `GET /candidate_profiles/<person>/header?application_id=<app>`. One row per input:

`input`, `application_id`, `person_id`, `job_id`, `job_name`, `job_location`, `applied_at`, `name` (`full_name`), `first_name`, `last_name`, `preferred_name`, `emails` (`[{type, value}]`, verify live), `phones` (verify live), `location` (verify live), `company` (most recent employment, verify live), `title` (verify live), `employment` (`[{company, title, start, end}]`, verify live), `education` (verify live), `links` (verify live), `source`, `referrer` (verify live), `is_private`, `tags`, `followed`, `current_stage` (verify live), `has_resume`, `custom_fields` (`{name: value}`, verify live).

### `application scorecards <app>...`

Source: resolver, then `GET .../redesign/scorecards`. One row per scorecard:

`input`, `application_id`, `scorecard_id`, `interview` (verify live), `interviewer` (verify live), `submitted_at` (verify live), `overall_recommendation` (verify live), `body` (notes html), `body_text`, `attributes` (`[{name, rating}]`, verify live).

### `application interviews <app>...`

Source: resolver, then `GET .../redesign/stages` (the per-stage `tasks` carry interviews with times, interviewers, and scorecard state; `.../redesign/interviews` only lists kit options). One row per interview:

`input`, `application_id`, `stage`, `stage_id`, `interview` (name), `interview_id` (verify live), `scheduled_at` (verify live), `interviewers` (verify live), `status` (verify live), `scorecard_submitted` (verify live).

### `application activity <app>...`

Source: resolver, then `GET .../redesign/activity_feed`. One row per entry:

`input`, `application_id`, `activity_id` (from `activity_path`), `kind` (verify live), `author`, `created_at` (verify live), `body`, `body_text`.

### `application stages <app>...`

Source: resolver, then `GET .../redesign/stages`. One row per stage:

`input`, `application_id`, `stage_id`, `interview_stage_id` (`hpis_id`), `stage`, `order`, `is_current`, `app_reviewable`, `task_count`.

## Decisions

- 2026-10-08 Transport: internal web-app endpoints with the Chrome session cookie. Harvest v3 list endpoints require Site Admin; the TA request for a credential went unanswered.
- 2026-10-08 Read-only v1.
- 2026-10-08 Only `_session_id` is stored and sent; no `cf_clearance`, no browser UA, no refresh machinery.
- 2026-10-08 Chrome profile selection validates each candidate session over the network; `--profile` overrides.
- 2026-10-08 `auth status` is a network check. A file-only status would say nothing useful because the cookie carries no expiry.
- 2026-10-08 `not_authed` is the sign-in redirect or 401; 403 is `forbidden`.
- 2026-10-08 `internal/api` returns raw responses; `internal/greenhouse` owns decoding, react-props extraction, table parsing, row shapes. Missing markup is `parse_error`.
- 2026-10-08 HTML lists: fixed 30-row pages, `--cursor` = page number, `--limit` rejected. A `{page, offset}` cursor was considered and rejected as more machinery than the contract is worth.
- 2026-10-08 Application id is the public identifier; `GET /applications/<app>` is the resolver. `/applications/review/app_review/<app>` is not (answers `{"skip":true}` outside review stages).
- 2026-10-08 No resume URLs in output; `has_resume` only.
- 2026-10-08 Tenant status ids are hard-coded in one named table for this tenant.
- 2026-10-08 `review list --stage` keys on `reviewType`, not display names.
- 2026-10-09 Retry exhaustion: only `429` and Cloudflare challenges are `rate_limited`; 5xx exhaustion is `http_error` exit 1.
- 2026-10-09 `review list` ignores `appReviewPermitted`; a 403 on a queue page is fatal `forbidden` after any earlier queue's rows were printed. The flag's semantics are unverified.
- 2026-10-09 Fatal pre-flight errors (`invalid_flags`, and `invalid_job_id` on list commands) emit no stdout trailer, matching the siblings: nothing was fetched, so nothing is incomplete.
- 2026-10-09 `review list --stage` is validated by hand because Kong cannot express an optional enum.
- 2026-10-09 `review list` `total` is `len(applications)`; the props' totals are strings and wrong live.
- 2026-10-09 `--trace` keeps the query string. Consequence: no endpoint may ever carry a name or email in a query parameter.
- 2026-10-08 Deferred: `dashboard tasks|interviews`, `user me|list`, `application notes`, `job list` filters other than status.
