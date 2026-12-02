# greenhouse-cli Specification

A non-interactive CLI for Greenhouse Recruiting, built in Go. Read-only except for the write commands listed under "Write commands". Designed for agents and automation. Primary job: let a hiring manager work their reqs (pipeline counts, candidates per stage, review queue, application detail, scorecards, interviews, activity) without a browser, seeing exactly what their own Greenhouse login sees.

## Design Principles

- Read-only except for the write commands listed here, each a recorded decision. Today that list is `review feedback`, `tracking-link create`, and `scorecard submit`. Advance, reject, skip, and notes endpoints exist in the web app; adding one is a decision recorded here first, never a flag added in passing.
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

- JSON lists (`job list`): one request per page. `--cursor` resumes; `--all` walks every page and still emits one trailer. `--limit` is rejected with `invalid_flags` because the endpoint has no page-size parameter.
- HTML lists (`candidate list`): the server renders fixed 30-row pages and ignores page-size parameters. `--cursor N` is the page number (1-based). `--all` walks pages. `--limit` is rejected with `invalid_flags` on these commands rather than silently returning a different page shape. Continuation is read from the pagination links in the page (`aria-label="Page N"`), never inferred from the row count.

A trailer carrying `error` means the walk stopped early; `next_cursor` on it is the resume point only if the server accepted the cursor.

### Parse errors

An HTML page that lacks the expected markup (no candidate list header `tr.table-header`, no `data-react-class` for the component asked for) is `parse_error` (exit 1), never an empty result. A legitimately empty list (header present, zero `table.person`) is an empty result. Markup that is present but inconsistent (a `table.person` with no candidate row and no prospect marker, or with more than one; a candidate row or person cell outside any `table.person`; a `table.person` whose ids disagree with its link; a linkless row without numeric table ids) is `parse_error`. Fixtures cover each case.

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

1. JSON endpoints. Sent with `Accept: application/json, text/javascript, */*; q=0.01` and `X-Requested-With: XMLHttpRequest`. `.json` suffixes and `format=json` are not honored; the exact paths in AGENTS.md are used.
2. HTML pages. Some data only exists server-rendered: react-rails components as `<div data-react-class="X" data-react-props="{json}">`, and the candidate list as a plain table. The HTML tokenizer decodes attribute entities once; nothing is unescaped a second time.

Write commands `POST` JSON to the web app's own endpoints with the same cookie, the JSON `Accept`, `X-Requested-With: XMLHttpRequest`, `Content-Type: application/json`, and `X-CSRF-Token`. The token is read once per client from `<meta name="csrf-token">` on `GET /dashboard` (HTML); a dashboard without the meta is `parse_error`. Neither the token nor a request body ever appears in `--trace` output.

Redirects are never followed. A `302` whose `Location` path (parsed as a URL; trailing slash and `.json` stripped) is `/users/sign_in` is `not_authed` (exit 2) with the hint `greenhouse auth login --chrome`. `401` is also `not_authed`. `403` is `forbidden` (exit 1): the session is valid but the user lacks permission. `404` is the resource's `*_not_found` error.

Retries with exponential backoff, `Retry-After` honored: `429`, `502`/`503`/`504`, an HTML body that positively identifies a Cloudflare challenge ("Just a moment..."), and a 2xx whose entire body is `Retry later` (the origin's own throttle answer, seen live 2026-10-15). Any other HTML from a JSON endpoint is `parse_error`. Exhausting the retry budget on `429`, a Cloudflare challenge, or a `Retry later` body is `rate_limited` (exit 3); exhausting it on `502`/`503`/`504` is `http_error` (exit 1).

A `POST` follows the same retry policy, but before every attempt after the first the command runs an idempotency check against the server; when the check shows the write landed, the retry loop stops without posting again and the command reports that result. A non-2xx answer to a `POST` that is not auth, forbidden, not-found, or retryable is `http_error` whose `detail` carries a sanitized excerpt of the body: the JSON `error` or `message` field when the body is JSON, the text when it is plain text, nothing when it is HTML, capped at 200 bytes on a rune boundary. The excerpt is the server's own words and may quote the request; `GET` errors carry no excerpt.

`scorecard submit` is the one exception to both rules. Its `POST` is sent once and never retried, and its errors carry no body excerpt, because the excerpt could quote the notes. See the command.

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

Rows never carry resume or attachment URLs (`downloadUrl`, `previewUrl`, `data_url`, `preview_path`, `/person_attachments/...`); the presence of a resume is `has_resume: true` and `application documents` lists and downloads files without ever printing a URL. Traces, errors, and hints carry paths and numeric ids only; the one request to a presigned host is traced as scheme, host, and path with the query string dropped (it carries the signature and the file name).

The one URL a row may carry is `url`: a browser link to the Greenhouse page for the row, built by the CLI from `--api-url` and numeric ids, never copied from a server response. `greenhouse.PageURL` is the single place that builds it. Application rows link to `<api-url>/people/<person>?application_id=<app>`, the form Greenhouse itself uses in candidate-table links and in the `/applications/<app>` redirect (the server then 302s once more to `/people/<person>/applications/<app>/redesign`, the profile page; verified 2026-10-14). Job rows link to `<api-url>/sdash/<job>`, the job dashboard and the `href` that `/alljobs/list` returns. `StripPaths` keys off `_url`/`Url` suffixes and does not touch a key named `url`; keep it that way.

The one exception to "never copied from a server response" is `tracking-link create`, whose `url` is the `https://grnh.se/<token>` short link the server returns: that link is the command's deliverable, carries no personnel data, and is emitted only after the CLI has validated its host and shape.

The one other URL field is `scorecard_url` on `application interviews` rows: a browser link to the interview's scorecard form, `<api-url>/guides/<interview_kit_id>/people/<person>?application_id=<app>#scorecard`. It follows the `url` rule in full (built by `greenhouse.PageURL` from `--api-url` and numeric ids, never copied from the server's `new_scorecard_path`) and has its own name because the row is an interview, not a page. It is a typed field, so `StripPaths`, which only runs on raw passthroughs, never sees it.

## Commands

### `version`

One row `{"version": ...}` and a trailer.

### `auth login | logout | status`

`auth login --chrome [--profile NAME]` reads `_session_id` from Chrome's cookie store for host `app6.greenhouse.io`, decrypting with the "Chrome Safe Storage" keychain password (one macOS prompt; `GREENHOUSE_CHROME_SAFE_STORAGE_PASSWORD` skips it). Without `--profile`, every profile holding a `_session_id` is validated over the network and the first that authenticates wins (the cookie has no stored expiry to rank by). `auth login --stdin` reads a raw `Cookie:` header value from stdin and keeps only `_session_id`. Either way login validates the session with `GET /dashboard`, reads the user id from the page's `data-key="Greenhouse.userId"` metadata, and stores `{host, cookies:{_session_id}, user_id, auth_method, saved_at}` in `credentials.json` (0600) under `os.UserConfigDir()/greenhouse-cli/`. `GREENHOUSE_COOKIE` (a raw `Cookie:` header value) overrides the file. On success login prints the `auth status` row with `"logged_in":true` as its first key.

`auth status` validates the stored session over the network (there is no local expiry to report) and prints `{user_id, user_name, email, auth_method, saved_at, path, source}`. `user_id` is a number and always comes from the network check. `user_name` and `email` are read from the same page's `ZendeskConfig.userName` and `ZendeskConfig.userEmail` metadata, are null when either key is absent (only `Greenhouse.userId` is required), and are never written to `credentials.json`. With `GREENHOUSE_COOKIE` the source is `env` and `path`/`saved_at` are omitted. A credentials file whose `host` differs from `--api-url` (case and trailing slash normalized) is `not_authed` before any request. A dead session exits 2 with `not_authed`.

Error codes: `not_authed`, `missing_session_cookie` (stdin without `_session_id`, exit 2), `chrome_auth_failed` (exit 2; the hint names the keychain password when a profile held a cookie that did not decrypt, and sign-in when none did), `invalid_flags` (including `--profile` without `--chrome`).

`auth logout` deletes the file and prints `{"logged_out":true,"path":...}`.

### `job list [--status open|closed|all|draft]`

Source: `GET /alljobs/list?showing=<status>[&page=N]`. Default `open`. Rows:

`id`, `name`, `requisition_id`, `department`, `location`, `active_candidates`, `new_candidates`, `days_open`, `is_template`, `approval_pending`, `following`, `job_tags`, `role_tags`, `url` (`<api-url>/sdash/<id>`).

Pagination: page 1 carries a trustworthy `total_count`; later pages have returned an empty `jobs` with a wrong `total_count`, so the walk stops on the first empty page and `has_more` is false once a page returns fewer rows than the previous one. `--limit` is not supported (the endpoint has no page-size parameter); it is rejected with `invalid_flags`.

### `job pipeline <job>...`

Source: `GET /sdash/<job>/stages_for_pipeline`. One row per stage, in order:

`input`, `job_id`, `stage`, `order` (1-based), `count`, `reviewable` (`isAppReviewable`), `review_permitted`, `interview_stage_id` (from `appReviewPath`, reviewable stages only).

### `job tasks <job>...`

Source: `GET /sdash/<job>/pipeline_tasks`. One row per job, flattened:

`input`, `job_id`, `application_review_count`, `hiring_manager_review_count`, `needs_decision_all`, `needs_decision_mine`, `needs_interview_all`, `needs_interview_mine`, `interviews_today`, `scorecards_due`, `forms_to_send`, `forms` (`[{name, stage, count}]`), `take_home_to_send`, `take_home_to_grade`, `offers_count` (`offers.count`, null when absent), `alerts_count` (`alerts.totalCount`). Only counts are read from `offers` and `alerts`; their item shapes are unverified and may carry candidate data.

### `job posts <job>...`

Source: `GET /plans/<job>/jobapp` (HTML, the Job Setup > Job Posts page). The page is recognized by `table#job_applications`; a page without it is `parse_error`, a `404` is `job_not_found`. One row per `tr.job-application`:

`input`, `job_id`, `job_post_id` (`td.primary-column input[name=primary_post]` value), `title` (`span.job-application-title` text minus its `span.job-tag` children), `internal` (row class `internal`; `external` is false; neither or both is `parse_error`), `live` (row class `live`), `primary` (the radio is `checked`), `tracking_links_supported` (an `a.js-tracking-link-icon` whose `modal_path` is `/sourcing/tracking_links/new?greenhouse_job_application_id=<job_post_id>` for this row's id; a modal path naming another id is `parse_error`), `location` (`span.job-application__offices` text, surrounding parentheses stripped), `first_published_at` (`td.first-published-column` text as shown, `MM/DD/YYYY`; null when empty), `first_published_at_iso` (`YYYY-MM-DD`, omitted when the text does not parse), `job_board_id` and `job_board` (`td.board-column a[href=/jobboard/<id>]` and its text), `url` (`PageURL.JobPosts`: `<api-url>/plans/<job>/jobapp`).

Live shape 2026-11-04 on two open jobs: one external post on the company board and one internal post per job, both live, the external one primary, only the external one carrying the tracking-link icon. The LinkedIn status column and the application count are not read. A non-numeric post or board id, or a duplicate post id on one page, is `parse_error`.

Error codes: `invalid_job_id`, `job_not_found`, `forbidden`, `not_authed`, `parse_error`.

### `candidate list --job <id> [--stage NAME] [--status active|rejected|hired] [--cursor N] [--all]`

Source: `GET /plans/<job>/candidates?hiring_plan_id=<job>&stage_status_id=<status>&type=all[&in_stages=<stage>]&sort=last_activity+desc[&page=N]`, server-rendered HTML: one header table (`tr.table-header`) then one `table.person` per candidate. Default `--status active`. `--stage` is the stage display name as Greenhouse shows it (the server filter is by name). Rows:

`job_id`, `person_id`, `application_id`, `interview_stage_id` (`table.person[current-interview-stage-id]`, omitted when absent), `name`, `company` (`p.title`, verify live: may be current title), `stage`, `status_text`, `url` (`<api-url>/people/<person>?application_id=<app>`).

`div.status` has two shapes. Active rows: `<Stage> · <status text>`. Rejected and hired rows lead with a `span.status-*` and read `<status text> · <Stage>`, e.g. `status_text` "Rejected Sep 30, 2026", `stage` "Hiring Manager Review". `status_text` is verbatim; no date is parsed out. Without a separator, `Needs decision in <Stage>` (the only separatorless form seen live) is `status_text` "Needs decision" and `stage` `<Stage>`; any other separatorless text is the stage alone (e.g. "Offer") with empty `status_text`, or on a status-first row the status text alone.

The page is recognized by the header table: header and zero `table.person` is an empty result, no header is `parse_error`. Prospects (a `table.person` whose row lacks the `candidate` class and whose `p.job` starts with `Prospect:`) are skipped, not emitted: they have no application in the pipeline and `job list` does not count them in `active_candidates`. A candidate row without a person link takes `person_id` and `application_id` from the `table.person` attributes and its name from the `p.name` text (the whole cell when there is no `p.name`) without the `span.job-tag` labels and `p.title`; without those attributes it is `parse_error`. A `table.person` whose `person`/`application` attributes disagree with its link ids is `parse_error`.

`--limit` is rejected with `invalid_flags`. Parsing rules in "Parse errors".

### `candidate duplicates [--job <id>...] [--status active|all] [--cross-person]`

Finds people who applied more than once: one `person_id` holding several applications (`same_person`), and with `--cross-person`, two person records Greenhouse itself flags as the same human.

Sources, in order:

1. `GET /alljobs/list?showing=open` (every page) when `--job` is absent: the jobs to sweep. With `--job`, `showing=all` is fetched instead, only to name the jobs; a job the list does not carry keeps an empty `job_name`. Every `--job` is validated (`invalid_job_id`) before any request.
2. For each job, in list order, every page of `candidate list` for `--status active` (default), or for active, rejected, and hired when `--status all`. Rows are keyed by `application_id`; an application seen twice counts once.
3. With `--cross-person`, for each distinct `person_id` in sweep order, `GET /people/<person>/applications/<app>/redesign/alerts` with that person's first swept application, `{alerts:{dwellTime:[...], duplicate:{same_email, same_name, same_phone, same_linkedin, additional_message}|null}}`. When `duplicate` is not null, `GET .../redesign/merge_modal` on the same prefix, `{potentialPrimaryPerson:{label, value}, secondaryPerson:{label, value}, duplicatePersonOptionsPath, cardDetailsPath}`: the two `value`s are the person ids of the pair (one of them the swept person). Only `value` is read; `label` is a name, `additional_message` is prose, `dwellTime` and the paths are never read.

Rows, `same_person` groups first in order of the person's first appearance, then cross-person pairs in the same order, each pair once:

`person_ids` (ascending), `matches` (`["same_person"]`, or the true flags among `same_email`, `same_name`, `same_phone`, `same_linkedin` in that order; `["duplicate"]` when the alert is present with no flag set), `applications` (`[{person_id, application_id, job_id, job_name, stage, status_text, url}]`, every swept application of every person in `person_ids`, in sweep order; `job_name` from the job list), `url` (`<api-url>/people/<person>` for the first of `person_ids`).

A `same_person` row needs more than one distinct `application_id`. A cross-person row needs the alert; the counterpart's applications appear only when the sweep covered them, so a pair can list applications for one person only. A person can appear in both kinds of row. Requests are sequential and nothing is cached across runs.

A `same_person` row is printed only after the whole sweep, so a job that fails to list yields zero rows, the fatal error on stderr (`job_not_found` for a 404, `forbidden`, `parse_error`, and the transport codes), and a trailer `{"has_more":true,"error":<code>}`. In the cross-person pass a `403` or `404` on one person's alerts or merge modal is an inline row `{person_ids:[<person>], error: forbidden|not_found, detail, hint}` that bumps `_meta.error_count` and exits 1 at the end; the other persons are still checked (a private candidate is listed in the table but every profile endpoint answers 403, seen live 2026-10-15). Any other failure in that pass is fatal and leaves the `same_person` rows already printed above a trailer carrying `error`. An alerts body without `alerts`, or a merge modal whose `value`s do not include the swept person plus one other, is `parse_error`. `--limit`, `--cursor`, and `--all` are not accepted: the command always sweeps everything it was asked for.

### `review list --job <id> [--stage application_review|hiring_manager_review]`

Sources: `GET /sdash/<job>/pipeline_tasks` to map `--stage` to a `reviewPath` via `reviewableStages[].reviewType` (never by display name), then the `ApplicationReview.Wrapper` props on `GET /applications/review/app_review?hiring_plan_id=<job>&interview_stage_id=<id>`. Default: both reviewable stages, one trailer. Rows:

`job_id`, `review_type`, `application_id` (`applications[].id`), `person_id` (`applications[].person_id`), `position` (1-based order in the queue), `total` (`len(applications)`), `url` (`<api-url>/people/<person>?application_id=<app>`, built from the ids; `applications[].url` is never read).

`applications[]` entries are exactly `{id, person_id, url}`; there is no name, date, or source in the props, so the caller uses `application get` for those. `totalApplicationsWithFilter` and `totalApplicationsWithoutFilter` are JSON strings and read `"0"` with five entries queued; the CLI ignores them. A props object without `applications` is `parse_error`; `[]` is an empty queue.

### `application get <app>...`

Sources: resolver, then `GET /people/<person>/applications/<app>/redesign/candidate_details`, `.../redesign/application_details`, `GET /candidate_profiles/<person>/header?application_id=<app>`, `.../redesign/stages`. One row per input:

`input`, `application_id`, `person_id`, `job_id` (header `jobId`), `job_name`, `job_location` (application_details `details.jobName`, `jobLocation`), `applied_at` (`details.applicationDate`, "September 14, 2026" as served) with `applied_at_iso` (`YYYY-MM-DD`) when it parses, `name` (`candidateName.full_name`), `first_name`, `last_name`, `preferred_name` (null allowed), `pronouns` (null allowed), `emails` (`[{type, value}]` from header `emails[].email_type.label` and `email_address`), `phones` (same from `phoneNumbers[].phone_type.label` and `phone_number`), `addresses` (`[{type, value}]` from candidate_details `details.addresses[].address_type_id.label` and `value`), `location` (null allowed), `company` and `title` (`details.currentJob`, each null allowed), `employment` (`details.employments`, raw), `education` (`details.educations`, raw), `websites` (`details.websites`, raw), `source` (header `statusLabels.source.display`), `is_referral`, `is_internal`, `is_agency` (`source.referral`, `internal`, `agency`), `is_private` (`statusLabels.isPrivate`), `tags` (`[]string` from header `tags[].label`), `followed` (`isFollowed`), `current_stage` and `current_stage_id` (the stages entry with `is_current_stage`, `name` and `id`; both null when none), `has_resume` (header `resume != null`), `custom_fields` (`{name: value}` from `details.customFields`, null values skipped), `questions` (`[{question, answer, answer_text, private}]` from application_details `jobPostQuestions.questions[]`, see below), `url` (`<api-url>/people/<person>?application_id=<app>`).

`questions` carries the candidate's answers to the job post's application questions (relocation, work authorization, and the like), one entry per `jobPostQuestions.questions[]` element in server order: `question` (`label`, the question text as shown in the UI), `answer` (`value` as served; live values are strings, usually an HTML fragment such as `<p>Yes</p>`, with autolinked `<a>` for URL answers; null when the question was asked but not answered), `answer_text` (`BodyText` of `answer` when it is a string, null otherwise), `private` (`private`). A non-string `value` passes through like a custom field value (decoded as `any`, paths stripped). `description` and `id` are not emitted. `jobPostQuestions` null or absent, or `questions` empty or null, gives `questions: []` and is never `parse_error`: an application whose job post questions have not been sent (`status: "to_be_sent"`, seen on sourced candidates) has `questions: []`.

Raw passthroughs (`employment`, `education`, `websites`, custom field values) have every key ending `_path`, `_url`, `Path`, or `Url` removed at any depth; their element shapes are unverified (empty on the application captured 2026-10-09). Nothing from the header's `resume` object is emitted beyond its presence. A candidate_details without `candidateName` or a stages payload without `applicationStages` is `parse_error`.

### `application scorecards <app>...`

Source: resolver, then `GET .../redesign/scorecards` (`{scorecards, awaiting_feedback, candidate_attributes:{all, by_interviewer, by_stage}}`), then, when there is at least one scorecard, the same `GET .../redesign/stages` and per-stage `GET <stage_interviews_path>` that `application interviews` reads, to join each scorecard to its interviewer's user id through `interviewers[].scorecard.id` and `interviewers[].user_id` (the scorecards payload names interviewers but carries no id). One row per `scorecards[]` entry:

`input`, `application_id`, `scorecard_id` (`id`), `interview` (`interview_name`), `interviewer` (`interviewer_name`), `interviewer_id` (the `user_id` of the interviewer whose `scorecard.id` matches; null when none does, as for a transferred scorecard or when the join failed), `is_mine` (true or false when `interviewer_id` and the session's `user_id` are both known, else null; the session user id is the one saved at login, so with `GREENHOUSE_COOKIE` it is unknown and `is_mine` is null on every row), `submitted_at` (`updated_at`, ISO 8601 with offset), `overall_recommendation` (string, e.g. `yes`), `edited`, `body` (`notes`, html), `body_text`, `attributes` (`candidate_attributes`, raw, paths stripped), `questions` (`scorecard_questions`, raw, paths stripped). `attributes` and `questions` were empty on the captured application; their element shapes are unverified. Zero scorecards is zero rows and a normal trailer with no join requests; a payload without `scorecards` is `parse_error`. When the join fails (a stage request fails after retries, or a stages or interviews payload does not parse), every scorecard row is still emitted with `interviewer_id` and `is_mine` null, and the failure is reported for the input under its own code: `parse_error` and the like are inline rows that bump `error_count`, while `forbidden` ends the run as on every `application` command, after the rows.

### `application stages <app>...`

Source: resolver, then `GET .../redesign/stages`. One row per `applicationStages[]` entry, in server order:

`input`, `application_id`, `stage_id` (`id`), `interview_stage_id` (`hpis_id`), `stage` (`name`), `order`, `is_current` (`is_current_stage`), `app_reviewable`, `entered_at` (`entered_date`, ISO or null), `exited_at` (`exit_date`, ISO or null), `days_in_stage` (null when never entered), `task_count`, `tasks` (`[{type, status, name, action_time}]` from `tasks[].type`, `status`, `payload.name`, `action_time`; types seen `application_review` and `interview`, statuses `to_do` and `completed`).

### `application interviews <app>...`

Sources: resolver, `GET .../redesign/stages`, then for every stage in order `GET <stage_interviews_path>` (`/application_stages/<stage>/interviews/redesign`, a JSON array; `[]` for a stage without interviews, e.g. Offer). The stage `tasks` carry only names and scheduling paths, and `.../redesign/interviews` lists kit options, so neither is a source. One row per interview, stages in server order and interviews in server order within a stage:

`input`, `application_id`, `stage`, `stage_id`, `interview_stage_id`, `interview` (`name`), `interview_id` (`id`, null until scheduled), `interview_step_id` (`hiring_plan_interview_step_id`), `status` (string: `TO_BE_SCHEDULED`, `SCHEDULED`, `AWAITING_FEEDBACK`, `COLLECT_FEEDBACK`, `COMPLETE`, `SKIPPED` seen), `scheduled_at` (`starts_at`, null allowed), `ends_at`, `location`, `video_provider` (`video_conferencing_provider.key`; the provider is `{key}` or null, and a null provider is a null `video_provider`), `interviewers` (`[{name, user_id, needs_scorecard, scorecard_id, scorecard_submitted}]` from `interviewers[].display_name`, `user_id`, `needs_scorecard`, `scorecard.id`; `scorecard_id` null and `scorecard_submitted` false when `scorecard` is null), `scorecard_submitted` (true when any interviewer has a scorecard), `take_home_test`, `scorecard_only`, `priority`, `interview_kit_id` (null allowed), `scorecard_url` (the interview's scorecard form, `<api-url>/guides/<interview_kit_id>/people/<person>?application_id=<app>#scorecard`, built by the CLI. Null when `interview_kit_id` is null).

`scorecard_url` is one per interview, not per interviewer: the page shows the form to whichever logged-in interviewer opens it. It is emitted whatever `needs_scorecard` and `status` say, so a link on a `SKIPPED` or `COMPLETE` interview does not mean a scorecard is due.

`video_conferencing_join_url` and every path (`view_interview_kit_path`, `new_scorecard_path`, `scorecard_view_path`, `scorecard_edit_path`, ...) are never emitted. A stage without `stage_interviews_path` is `parse_error`.

### `application activity <app>...`

Source: resolver, then `GET .../redesign/activity_feed` (`{activity_feed, has_more}`). One row per entry, in server order:

`input`, `application_id`, `activity_id` (`id`), `kind` (`type`: `activity`, `email`, `interview`, `note` seen), `author`, `created_at` (ISO), `subject` (null allowed), `visibility` (`admin_only_visible` or `publicly_visible`), `email_from`, `email_to`, `email_cc` (each omitted when empty), `body` (html), `body_text`.

`activity_path`, `raw_body`, and the `interview` object are not emitted. When the feed's `has_more` is true the trailer carries `has_more: true` without a `next_cursor`: no pagination parameter for the feed is known.

### `application documents <app>... [--type resume|cover_letter|other] [--out DIR]`

Lists the documents attached to an application (resume, cover letter, anything else) and, with `--out`, writes them to disk. The in-app route `/applications/<app>/attachments/<id>` answers 403 to a GET (2026-10-14), so the presigned S3 `downloadUrl` is the only download path. The URL lives one hour and needs no cookie.

Source: `GET /candidate_profiles/<app>/documents` (JSON, XHR headers; keyed by application id, not person id, so no resolver call). A JSON array of `{id, downloadUrl, previewUrl, extension, display_name, file_name, type, set_tht, virus_status, visibility, pdf_preview, adobeAgreementId, stage_name, fromMyGreenhouseProfile}`. `[]` is an application with no documents (zero rows, normal trailer). 404 is `application_not_found` inline; a body that is not a JSON array (`null` included), or an element without a positive integer `id` or a string `type`, is `parse_error`. `downloadUrl` is validated (non-empty, absolute, `https`) only for a document about to be downloaded; a metadata listing never fails on it. `type` values seen live: `resume`, `cover_letter`, `other`; extensions `pdf`, `docx`, `txt`.

One row per document, in server order, filtered by `--type` when given (validated before any request, `invalid_flags`):

`input`, `application_id`, `document_id` (`id`), `type`, `extension`, `display_name`, `file_name`, `visibility`, `virus_status`, `stage_name` (null allowed), `from_profile` (`fromMyGreenhouseProfile`). `downloadUrl`, `previewUrl`, `pdf_preview`, `set_tht`, and `adobeAgreementId` are never emitted.

With `--out DIR` (resolved to an absolute path and created with `0700` if missing; `invalid_flags` before any request when it exists and is not a directory or cannot be created) each row additionally carries `path` (absolute) and `bytes`. The file is `<application_id>-<type>-<document_id>.<extension>` under `DIR`: deterministic and stable across reruns, which overwrite whatever is at that path. `type` and `extension` are server strings, not enums: in the file name both are lower-cased and reduced to `[a-z0-9_]` and `[a-z0-9]`, empty becoming `other` and `bin`; the row keeps the originals. The target's directory must equal `DIR` after cleaning, or the row is `download_failed`. Every element is validated for `id` and `type` before filtering; a filtered-out document skips only the `downloadUrl` check and the download. Downloads run sequentially in server order.

The download is a GET of `downloadUrl` through a separate `http.Client` with no cookie jar, no `Cookie`, CSRF, or XHR headers, and `CheckRedirect` returning `http.ErrUseLastResponse` (a 3xx is a failure); the session cookie never reaches the presigned host, even if that host equals `--api-url`. The body streams to a temp file in `DIR` and is renamed into place only after a complete copy; on any failure the temp file is removed and an existing destination is left untouched. Statuses `429`, `500`, `502`, `503`, `504` retry on the same URL under the client's normal attempt budget and backoff (GET is idempotent, the URL lives an hour); other statuses, transport errors, redirects, and filesystem errors do not. A document whose `virus_status` is not `no_virus_detected` is never requested or written. Both failures are inline error rows carrying the document's identity, `{input, application_id, document_id, type, error, detail, hint}` plus `virus_status` for `document_not_downloadable`; `detail` is the final status code, a sanitized transport cause (never `url.Error.Error()`, which embeds the URL), or the OS error. Each bumps `error_count` and the remaining documents and inputs still run. `--fields` projects output only; it never changes what is downloaded.

Error codes: `invalid_flags`, `invalid_application_id`, `application_not_found`, `forbidden` (fatal, as for the other `application` commands), `not_authed`, `parse_error`, `document_not_downloadable`, `download_failed`.

### `tracking-link sources <post>`

Source: `GET /sourcing/tracking_links/new?greenhouse_job_application_id=<post>` (HTML fragment, the "Get a Tracking Link" modal; XHR headers). Exactly one job post id. The fragment is recognized by `form#create_tracking_link_form` whose hidden `greenhouse_job_application_id` equals `<post>`; anything else is `parse_error`. An unknown id answers the generic HTML error page with a `500` (verified live 2026-11-04 with three unknown ids), so exactly a `500` or a `404` is `job_post_not_found`; any other status, including a retryable one (`429`, `502`, `503`, `504`) whose budget ran out, keeps its own code (`http_error`). An internal post answers the form like an external one. One row per `<option>` with a non-empty `value` inside `select#tracking_link_source_id`:

`input`, `job_post_id`, `source_id`, `name`, `group` (the enclosing `optgroup` label).

Source names are not unique across groups (the live select had 410 options in 9 groups with a handful of repeated names), so each option is its own row and `source_id` is the only key. A non-numeric `value` or a repeated `source_id` is `parse_error`.

Error codes: `invalid_job_post_id`, `job_post_not_found`, `forbidden`, `not_authed`, `parse_error`, `http_error`.

### Write commands

The CLI is read-only except for the commands in this section. Each exists because of a Decisions entry below. None advances, rejects, skips, or moves an application. Today the list is `review feedback`, `tracking-link create`, and `scorecard submit`.

### `review feedback <app> --rating strong_no|no|yes|strong_yes [--notes TEXT]`

Leaves the Hiring Manager Review quick rating (the review page's "Leave feedback" button) with optional notes on one application. Exactly one application id; `--rating` is required and validated before any request (`invalid_flags`, no trailer). Ratings map to `candidate_rating_id` `1`, `2`, `3`, `4` in that order. `definitely_not` is an accepted alias of `strong_no` (id `1`); the row always emits `strong_no`. The help text and the `invalid_flags` hint list the four canonical names, then the alias.

Sources, in order:

1. Preflight `GET /applications/review/app_review/<app>` (JSON). `{"skip":true}` without `app` is fatal `not_reviewable` (exit 1): the application is not in a reviewable stage. Any other non-redirect, non-retryable failure maps as the resolver does (`application_not_found`); `403` is `forbidden`, the sign-in redirect `not_authed`. From `app` the command reads `id`, `person_id`, `submit_scorecard_feedback_path` (used verbatim; absent is `parse_error`), and `current_scorecard` (null, or the user's existing quick-feedback scorecard, shape below), whose `id` and `submitted_at` it snapshots.
2. `GET /dashboard` for the CSRF token (once per client).
3. `POST <submit_scorecard_feedback_path>` with body `{"candidate_rating_id":N,"notes":"...","notes_with_tags":"..."}`, `notes_with_tags` equal to `notes` (`""` when `--notes` is absent). Response `{"scorecard":{id, decision:{key, label}, body, raw_body, submitted_at, author, candidate_rating_id}}` (verified live 2026-10-14; `current_scorecard` and `scorecards_and_feedbacks[]` on the preflight carry the same shape). `raw_body` is the notes as submitted, `body` the same wrapped in HTML, `submitted_at` ISO 8601 with offset. `decision.key` uses the bundle names (`definitely_not`, `no`, `yes`, `strong_yes`) and is ignored: `rating` comes from `candidate_rating_id`. A JSON response without `scorecard.id` is `parse_error`, and a `2xx` whose body is not JSON is `write_outcome_unknown` (the server accepted something, but what it stored cannot be read).

Idempotency check (before each retry of the `POST`): re-`GET` the preflight endpoint. The write landed when `current_scorecard` is non-null, its `candidate_rating_id` equals the request, and it differs from the snapshot (the snapshot was null, the `id` differs, or `submitted_at` is later). Then that scorecard is the result and no further `POST` is sent. If the budget runs out, the server answers any `5xx`, the connection or response read fails, the context is cancelled or expires, or the check itself fails, the command is fatal `write_outcome_unknown` (exit 1): the `POST` failed and whether it landed is unknown; the hint is `greenhouse application scorecards <app>`.

One row:

`input`, `application_id`, `person_id`, `scorecard_id` (`scorecard.id`), `rating` (`candidate_rating_id` mapped to `strong_no`, `no`, `yes`, `strong_yes`), `notes` (the server's `scorecard.raw_body`, not the request's; when empty or absent, the plain text of `scorecard.body`), `submitted_at` (`scorecard.submitted_at`). `author` and `body` are not emitted.

Error codes: `invalid_flags`, `invalid_application_id`, `application_not_found`, `not_reviewable`, `forbidden`, `not_authed`, `parse_error`, `http_error` (a `4xx` other than `401`/`403`/`404`, e.g. `422`, with sanitized detail), `write_outcome_unknown`. A failure while fetching the CSRF token happens before any `POST` and keeps its own code (`parse_error`, `not_authed`, `http_error`, `network_error`), never `write_outcome_unknown`.

A second submission for the same application updates the existing quick-feedback scorecard rather than adding one (the review page replaces the entry with the same `id`; unverified live).

### `tracking-link create <post> --source <source_id> [--credit <user_id>|me]`

Creates (or recovers) the job-post tracking link Greenhouse shows in the "Get a Tracking Link" modal: the short URL `https://grnh.se/<token>`, which 301s to the public job post URL with `gh_src=<token>` appended. Exactly one job post id. `--source` is required and numeric; `--credit` is a positive numeric user id, the literal `me`, or absent (nobody gets credit, the UI's default). Flags are validated before any request (`invalid_flags`, no trailer). `me` is `sessionUserID()`; when that is `0` (a `GREENHOUSE_COOKIE` session) the command is fatal `identity_unavailable` with the hint to pass a numeric id or run `greenhouse auth login --chrome`.

Sources, in order:

1. Preflight `GET /sourcing/tracking_links/new?greenhouse_job_application_id=<post>` exactly as `tracking-link sources` reads it (same recognition, same errors). The requested `--source` must be one of the options, else fatal `source_not_found` listing the hint `greenhouse tracking-link sources <post>`; the option's `name` becomes the row's `source`. This preflight is what makes the server's `404` unambiguous: after it, a `404` from the `POST` is `http_error`, not `job_post_not_found`.
2. `GET /dashboard` for the CSRF token (once per client).
3. `POST /sourcing/tracking_links`, `application/x-www-form-urlencoded`, fields `greenhouse_job_application_id=<post>`, `user_id=<id or empty>`, `source_id=<id>`, with the JSON `Accept`, `X-Requested-With: XMLHttpRequest`, and `X-CSRF-Token`. Response `200 {"status":"success","url":"https://grnh.se/<token>"}` (verified live 2026-11-04). The endpoint is idempotent per `(post, user_id, source_id)`: three identical `POST`s answered the same token, and a different `user_id` or `source_id` answered a new one. `user_id` is sent empty, never `0`, for nobody, because the empty form is the one verified to be stable. An unknown post or source answers `404 {"status":"error"}`.

Retry policy: the `POST` follows the normal retry set with no separate idempotency check, because the replay is the check: the same triple returns the existing link and never creates a second one. A `2xx` whose body is not JSON, or JSON whose `status` is not `success`, or without a `url` that parses as `https://grnh.se/<token>` (exactly one non-empty path segment, no query, no userinfo), is `write_outcome_unknown`; so is an exhausted retry budget, a `5xx`, or a transport failure after the first `POST` was sent. The hint for `write_outcome_unknown` is to rerun the identical command, which recovers the same link.

One row:

`input`, `job_post_id`, `source_id`, `source`, `credited_user_id` (null for nobody), `token` (the path segment of `url`), `url` (the server's short URL, verbatim after validation).

Error codes: `invalid_flags`, `invalid_job_post_id`, `job_post_not_found`, `source_not_found`, `identity_unavailable`, `forbidden`, `not_authed`, `parse_error`, `http_error`, `write_outcome_unknown`. A failure while fetching the CSRF token keeps its own code.

There is no list command. Greenhouse Recruiting has no page or endpoint that lists existing tracking links (the job post page, the job's Sourcing tab, and the job board page only offer the create modal; Greenhouse's own doc says a lost link must be regenerated). Harvest v3 `GET /v3/tracking_links` lists them but needs an API credential this user cannot mint. Because the endpoint is idempotent, rerunning `tracking-link create` with the same post, source, and credit recovers the existing link.

### `scorecard submit <app> --interview <interview_id> --rating strong_no|no|mixed|yes|strong_yes --notes-file PATH`

Submits the session user's scorecard for one interview: an overall rating and the notes, the form behind `scorecard_url` on `application interviews` rows. Exactly one application id. It does not edit an existing scorecard, rate attributes, answer scorecard questions, or fill the private and public notes boxes. A form that needs any of those is refused.

`--interview` is the `interview_id` from `application interviews`. `--rating` takes the five names above. `mixed` is the UI's "Mixed", which the form calls `neutral`. `neutral` is accepted as an alias of `mixed` and `definitely_not` as an alias of `strong_no`. The row always emits the canonical name. `--notes-file` is a path, or `-` for stdin. The whole file is read, trailing line breaks are dropped, and the rest is sent verbatim. Notes that are empty, only whitespace, or not valid UTF-8 are rejected.

All local input is read and validated before any request (`invalid_flags`, `invalid_application_id`, no trailer): the rating, the interview id, and the notes.

Sources, in order:

1. The resolver, `GET .../redesign/stages`, and each stage's `GET <stage_interviews_path>`, as `application interviews` reads them. The interview whose `id` equals `--interview` is the target. None is `interview_not_found`. A target with a null `interview_kit_id` is `scorecard_form_unavailable`: there is no form the CLI can reach.
2. `GET /guides/<interview_kit_id>/people/<person>?application_id=<app>` (HTML), props of `InterviewKitsShow.InterviewKitPage`. Only four keys are decoded: `scorecard`, `ratings`, `currentUser`, and `lastAutosave`. The props also carry the candidate's phone, email, address, and attachment URLs under `sidebar`. Nothing else on the page is decoded, and nothing from it reaches output, errors, or traces. The session user is `currentUser.id`, so the command works under `GREENHOUSE_COOKIE`. A page without the component, without `scorecard`, `ratings`, or a numeric `currentUser.id`, is `parse_error`.
3. Refusals, checked in this order with no further request:
   - `not_interviewer`: the session user is not in the target's `interviewers[]`.
   - `scorecard_exists`: the session user's interviewer entry already has a `scorecard`.
   - `scorecard_needs_fields`: `scorecard.scorecardQuestionAnswers[]` holds a question whose `scorecardQuestion.answerType` is not `instruction`, or an attribute in `scorecard.candidateAttributesByType[].attributes[]` has `require_note`.
   - `scorecard_draft_exists`: `lastAutosave` is set (anything but absent, null, `""`, or `false`), or the form already holds a value: `candidateRatingId`, `notes`, `privateNotes`, `publicNotes`, or any attribute's `candidate_attribute_rating_id` or `note`. Question answers need no separate check, because a form with an answerable question is already refused.
   - `parse_error`: `scorecard.submitPath` is not exactly `/guides/<kit>/people/<person>/scorecards?application_id=<app>` for the ids in hand (the edit page serves `/scorecards/<id>` there), the page's `ratings` map lacks the chosen key or maps it to null, an attribute has neither `id` nor `hiring_plan_candidate_attribute_id`, two attributes share a key, or `scorecard.interviewedAt` is a string that does not start with a `YYYY-MM-DD` date.
4. `GET <stage_interviews_path>` of the target's stage again, immediately before the write, with the same `interview_not_found`, `not_interviewer`, and `scorecard_exists` checks.
5. `GET /dashboard` for the CSRF token (once per client).
6. `POST <submitPath>` once, with the JSON headers and `X-CSRF-Token`, body:

```json
{
  "draft": "false",
  "scorecard": {
    "interviewer_id": 4321709006,
    "interviewed_at": "2026-11-30",
    "notes": "...", "notes_with_tags": "...",
    "private_notes": null, "private_notes_with_tags": null,
    "public_notes": null, "public_notes_with_tags": null,
    "candidate_rating_id": 3,
    "scorecard_question_answers_attributes": {},
    "scorecard_candidate_attributes_attributes": {
      "9010103006": {"id": null, "hiring_plan_candidate_attribute_id": 9010103006, "candidate_attribute_rating_id": null, "note": ""}
    }
  }
}
```

`interviewer_id` is `currentUser.id`. `candidate_rating_id` comes from the page's `ratings` map (`{strong_no:1, no:2, neutral:5, yes:3, strong_yes:4, no_decision:null}` on 2026-11-30), never from a table in the CLI. `notes_with_tags` equals `notes`. Every attribute on the form is sent unrated, as the form sends it, keyed by its `id` when that is not null and by its `hiring_plan_candidate_attribute_id` otherwise. `interviewed_at` is the date part of `scorecard.interviewedAt` as written, with no timezone conversion. When `interviewedAt` is null the CLI sends today's local date, as the bundle does.

7. The outcome, read with `GET`s only (these retry as usual): the target's `<stage_interviews_path>` again, then `.../redesign/scorecards` when the session user's interviewer entry now carries a `scorecard.id`.

The `POST` is never replayed. This is a named exception to the `review feedback` retry contract. The endpoint is a create with no verified update semantics, so a replay after a lost response could add a second scorecard. A `429`, a `5xx`, a Cloudflare challenge, or a `Retry later` body ends the `POST` after one attempt.

How the result is decided:

- The session user's entry on the interview carries a `scorecard.id`, and that scorecard in `.../redesign/scorecards` has the requested `candidate_rating_id`: success, whatever the `POST` answered.
- The `POST` was definitively rejected and the entry has no scorecard: the `POST`'s own error. Definitive means a `4xx` other than `429` (`http_error`), a `403` (`forbidden`), or a 2xx whose JSON body has `status: "error"` (`scorecard_rejected`).
- The `POST` failed ambiguously and the entry has no scorecard: `write_outcome_unknown`. Ambiguous means a `5xx`, a `429`, a Cloudflare challenge, a `Retry later` body, or a transport error or timeout after the request was sent. None proves the form rejected the request, the outcome read runs at once, and a create that lands late would be doubled by a rerun.
- Anything else is also `write_outcome_unknown` (exit 1): a 2xx with no scorecard afterward, a scorecard with a different rating or missing from `.../redesign/scorecards`, an interview or interviewer entry that disappeared, or an outcome read that failed.

Two failures skip the outcome read because the `POST` never reached the form: a failure while fetching the CSRF token, and `not_authed` on the `POST` itself. Both keep their own code.

One row:

`input`, `application_id`, `person_id`, `interview_id`, `scorecard_id`, `rating` (the stored `candidate_rating_id` mapped back to the CLI name through the page's `ratings` map), `notes` (the plain text of what the server stored, `BodyText` of the scorecard's `notes`, not the request's), `submitted_at` (the scorecard's `updated_at`).

The notes and the request body never appear in `--trace` output or in an error's `detail`. An `http_error` from this `POST` carries the status and endpoint only.

Error codes and hints:

| Code | Meaning | Hint |
|---|---|---|
| `invalid_flags` | Unknown `--rating`, non-numeric `--interview`, unreadable `--notes-file`, empty or non-UTF-8 notes | The accepted values, or the fix |
| `invalid_application_id` | `<app>` is not a positive integer | As on every `application` command |
| `application_not_found` | The resolver did not answer for `<app>` | `greenhouse candidate list --job <id>` |
| `interview_not_found` | No interview with that id on the application | `greenhouse application interviews <app>` |
| `not_interviewer` | The session user is not an interviewer on it | `greenhouse application interviews <app>` |
| `scorecard_exists` | The session user already has a scorecard on it | `greenhouse application scorecards <app>` |
| `scorecard_form_unavailable` | The interview has no kit, so there is no form to read | Submit in the browser from the candidate profile `url` |
| `scorecard_needs_fields` | The form needs a question answered or an attribute note | Submit in the browser at the `scorecard_url` |
| `scorecard_draft_exists` | The form holds an autosaved draft or a value | Finish or clear the draft in the browser at the `scorecard_url` |
| `scorecard_rejected` | The server answered 2xx with `status: "error"` and no scorecard was created | Submit in the browser at the `scorecard_url` |
| `write_outcome_unknown` | The result could not be established, including a `POST` that failed ambiguously with no scorecard found | `greenhouse application scorecards <app>`, and never rerun before checking |
| `parse_error` | The page or a payload is not the shape read during discovery | Rerun with `--trace` |
| `http_error`, `not_found`, `forbidden`, `not_authed`, `rate_limited`, `network_error`, `timeout` | Transport, as everywhere | As everywhere. After the `POST` only `http_error` (a `4xx`), `forbidden`, and `not_authed` occur |

Every refusal is fatal: the error on stderr, a trailer carrying `error`, exit 1.

Not verified live. Everything about the `POST` was read from the JS bundle (`3009-456cd83898ef526f.js`) on 2026-11-30, and no `POST` has been made:

- That the server accepts `Content-Type: application/json` with `X-CSRF-Token` on this path.
- The response shape. The bundle treats a 2xx whose `status` is `error` as a failure and otherwise navigates to `goto`. The CLI reads only `status`.
- The read-side name for rating id 5. The form says `neutral`, the 2026-10-15 decision says `overall_recommendation` reads `mixed`. The CLI compares ids, not names, so either works.
- Draft records. A scorecard's edit page read `isDraft: true` with a `lastAutosave` after submission and named a second scorecard id. Whether a submit leaves a draft record, and what `lastAutosave` holds on an untouched form, is unknown. A value other than null, `""`, or `false` on an untouched form would make every run `scorecard_draft_exists`.
- The `interviewed_at` format the server accepts, and the null `interviewedAt` case.
- How plain-text line breaks in `notes` render in the stored scorecard.
- The `scorecardQuestionAnswers[]` element shape. No job with scorecard questions has been read, so an element without `scorecardQuestion.answerType` counts as answerable and is refused.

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
- 2026-10-15 A 2xx whose whole trimmed body is `Retry later` is retried and exhausts to `rate_limited`. Exact-body match only; no general "non-HTML 2xx is retryable" rule, so a changed endpoint stays `parse_error`.
- 2026-10-09 `review list` ignores `appReviewPermitted`; a 403 on a queue page is fatal `forbidden` after any earlier queue's rows were printed. The flag's semantics are unverified.
- 2026-10-09 Fatal pre-flight errors (`invalid_flags`, and `invalid_job_id` on list commands) emit no stdout trailer, matching the siblings: nothing was fetched, so nothing is incomplete.
- 2026-10-09 `review list --stage` is validated by hand because Kong cannot express an optional enum.
- 2026-10-09 `review list` `total` is `len(applications)`; the props' totals are strings and wrong live.
- 2026-10-09 `--trace` keeps the query string. Consequence: no endpoint may ever carry a name or email in a query parameter.
- 2026-10-09 `application interviews` reads each stage's `stage_interviews_path` instead of the stage `tasks`: live, tasks carry only `payload.name` and scheduling paths, while the per-stage endpoint has times, interviewers, status, and scorecards. One extra request per stage.
- 2026-10-09 `application` commands treat 403 as fatal `forbidden` (the session cannot see candidate data at all), unlike `job` commands where it is an inline row. The activity feed's `has_more` surfaces on the trailer with no cursor.
- 2026-10-14 First write command. The design principle becomes "read-only except for the write commands listed in SPEC.md, each a recorded decision". `review feedback` is the only one.
- 2026-10-14 `review feedback` lives under `review`, not `application`: the endpoint is in the review namespace and only works for applications in a reviewable stage.
- 2026-10-14 `review feedback` takes exactly one application and requires `--rating`. No `--all`, no stdin batching, no notes-only submission, no confirmation prompt.
- 2026-10-14 `review feedback` preflights with `GET /applications/review/app_review/<app>`; `{"skip":true}` is `not_reviewable` before any CSRF fetch or `POST`. The `POST`'s behaviour outside a reviewable stage is unknown and never exercised.
- 2026-10-14 A `POST` retries under the normal policy with an idempotency check before each retry (re-read `current_scorecard`); an exhausted budget or a failed check is `write_outcome_unknown`, never a silent duplicate and never a false "failed".
- 2026-10-14 CSRF token from `GET /dashboard` `<meta name="csrf-token">`, fetched once per client, sent as `X-CSRF-Token`. Rails only checks it on non-GET requests, so nothing read-only needed it.
- 2026-10-14 The quick-feedback scorecard has no `notes` or `updated_at`; its live shape is `{id, decision:{key, label}, body, raw_body, submitted_at, author, candidate_rating_id}`. The first live run (1.2.0) emitted empty `notes` and `submitted_at` for that reason; 1.2.1 reads `raw_body` (falling back to the text of `body`) and `submitted_at`. The `/redesign/scorecards` endpoint reports the same record with `overall_recommendation: "strong_no"`, so recommendation keys differ between endpoints; `rating` stays mapped from `candidate_rating_id`.
- 2026-10-15 One rating vocabulary on the CLI surface: the read-side one (`strong_no`, `no`, `yes`, `strong_yes`), which is what `P/scorecards` `overall_recommendation` and the scorecards UI show. `review feedback` emits `rating: "strong_no"` for `candidate_rating_id` 1 (1.x emitted `definitely_not`, the bundle's name for the same id, so a caller comparing `rating` to `overall_recommendation` saw a false mismatch on that one value). `definitely_not` stays accepted as an input alias. `application scorecards` `overall_recommendation` stays pass-through and is not remapped through the quick-feedback id table: interview scorecards carry values outside it (`mixed`).
- 2026-10-16 `auth status` (and the login row) report `user_name` and `email` from the dashboard's `ZendeskConfig.userName` and `ZendeskConfig.userEmail` js-metadata, the only cheap source of the signed-in user's name found. Both are optional (null when absent) so a Zendesk widget change cannot break status; neither is persisted, since `credentials.json` holds the session and its id only.
- 2026-10-16 `application scorecards` rows carry `interviewer_id` and `is_mine`. The scorecards endpoint has no interviewer id (only `interviewer_name`), and a display name is not a safe key (nicknames, duplicates), so the CLI joins through the stage interviews, the only path from a scorecard id to a user id. The join is always on, with no flag: a caller that wants its own scorecard should not have to know the join exists, and the cost is bounded (2 requests per application become 3 + one per stage, 8 stages on the verified application). It is skipped for zero scorecards. `is_mine` is tri-state because either side can be unknown: no interviewer matches (transferred scorecards), or the session has no stored user id (`GREENHOUSE_COOKIE`). A failed join never hides the scorecards and never relabels its error.
- 2026-10-14 `HTTPError` carries a sanitized `detail` excerpt (JSON `error`/`message`, or plain text, capped, never HTML) so a `422` on a `POST` says why without echoing a page.
- 2026-10-08 Deferred: `dashboard tasks|interviews`, `user me|list`, `application notes`, `job list` filters other than status.
- 2026-10-15 `application get` emits `questions` from `application_details.jobPostQuestions.questions[]` as `{question, answer, answer_text, private}`. Private questions are emitted with the flag: the payload is already filtered by the user's permissions. An unanswered question stays in the array with `answer: null` (asked but unanswered differs from not asked). Missing `jobPostQuestions` is `questions: []`, not `parse_error`. Live answers are HTML fragments, so `answer_text` follows the `body`/`body_text` rule.
- 2026-10-14 Documents come from `GET /candidate_profiles/<app>/documents`, not from `application get`: the header's `resume` and the `packets` array (interview packets, not candidate files) stay as they are, and `has_resume` stays. The 2026-10-08 "no resume URLs in output" decision stands; `application documents --out` consumes the presigned URL inside the CLI and prints only the path it wrote.
- 2026-10-14 Download file names are `<app>-<type>-<id>.<ext>` with both server strings sanitized, never `file_name`: candidate-supplied names are unsafe as path components. The row carries `file_name` for a caller that wants to rename.
- 2026-10-14 The presigned S3 request goes through a structurally separate cookie-less client and is traced as host and path only. A `virus_status` other than `no_virus_detected` is never written to disk.
- 2026-10-14 Presigned downloads retry transient statuses (`429`, `5xx` listed above) on the same URL under the normal budget; `500` is retried here but not added to the Greenhouse policy. Nothing else is retried. Per-document failures are inline rows with the document's identity; `runInfo` gains a per-result error count so a mixed result exits 1.
- 2026-10-15 `candidate list` walks `table.person` elements instead of requiring page-wide equal counts of tables, rows, and cells: prospects share the list as tables without a candidate row and broke 5 of 18 open jobs with `parse_error`. Only the positively identified prospect shape (`p.job` prefixed `Prospect:`) is skipped; any other rowless table is still `parse_error`. A linkless candidate row is a normal row with ids from the table attributes, not a warning row: no `_meta.warning_count` and no `warning` field. `Needs decision in <Stage>` is split because it was the only separatorless form on 50 rows across 14 jobs; new forms are added as they are observed, never guessed.
- 2026-10-15 `candidate duplicates` sweeps `candidate list` pages and groups by `person_id` client-side. `GET /applications/review/app_review/<app>/history` was considered as a cheaper `same_person` source and rejected: it answered `allApplicationsCount: 1` with empty arrays for both applications of a known cross-person pair, so it does not reach across person records, and it still costs one call per application while the sweep costs one call per 30 rows.
- 2026-10-15 `--cross-person` is opt-in: one `alerts` call per distinct person on top of the sweep. The alert is read once per person with that person's first swept application; whether Greenhouse computes it per person or per application is unverified (both applications of the known pair flagged the same way, and all three applications of a single-person group answered `duplicate: null`). The duplicate alert and the merge modal live under `/people/<person>/applications/<app>/redesign/`, not under `app_review` (that path 404s). The merge modal's `value`s are the only source of the counterpart `person_id`; its `label`s and `additional_message` are names and prose and are never read or emitted.
- 2026-10-15 `candidate duplicates --cross-person` treats a per-person `403`/`404` as an inline error row, unlike the `application` commands where `403` is fatal: the sweep already proved the session can see the table, one private candidate must not hide every other pair, and `error_count` on the trailer plus exit 1 keeps the result from reading as complete.
- 2026-10-15 `same_person` and cross-person findings are separate rows, not merged into one group: a merged row would need transitive closure over pairs and would hide which signal came from where. `matches` is a list so a pair flagged on several signals is one row.
- 2026-10-14 Rows for jobs and applications carry `url`, a CLI-built browser link from `--api-url` and numeric ids. An agent reporting to Tammer guessed `app.greenhouse.io` and produced a 404; the CLI already knows the host. `url` is the only URL a row carries and the only exemption to the no-URLs rule; it never comes from a server field.
- 2026-11-04 Second write command: `tracking-link create`. The web app's `POST /sourcing/tracking_links` is idempotent per `(post, user_id, source_id)` (verified with three identical posts), so the write pattern's idempotency check is the replay itself and `write_outcome_unknown` is recoverable by rerunning the command. No `list`: the web app has none and Harvest v3 needs a credential the user cannot get. `tracking-link` is its own resource (not nested under `job post`) because a link is addressed by job post id alone and a future read command would sit beside it.
- 2026-11-04 `tracking-link create` emits the server's short URL as `url`. It is the deliverable, so the Privacy rule gains a named exception rather than a renamed field (`link`) that dodges `StripPaths`.
- 2026-11-30 `application interviews` rows carry `interview_kit_id` and `scorecard_url`. Nothing else links to the scorecard form, and the web URL's guide id is the kit id (verified live on one stage: `view_interview_kit_path` is `/guides/<interview_kit_id>/people/<person>?application_id=<app>` and `new_scorecard_path` is the same with `#scorecard`). The URL is CLI-built like `url`, row-level because the form is one per interview, and emitted regardless of `needs_scorecard`. The Privacy rule names it as the second URL field. No write: submitting a scorecard is not a command.
- 2026-11-30 Third write command: `scorecard submit`, approved by Tammer before any live capture of the request. It is its own resource because a scorecard is addressed by application and interview, and a future edit command would sit beside it. The `POST` is sent once and never replayed, a named exception to the 2026-10-14 retry decision: the endpoint is a create with no verified update semantics, so the outcome is established with `GET`s and anything unclear is `write_outcome_unknown`, including a `5xx`, throttling, or a transport error on the `POST` with no scorecard found right afterward. Only a definitive rejection (a `4xx`, `forbidden`, `not_authed`, `scorecard_rejected`) keeps its own code. Success requires the landed scorecard to carry the requested rating. The command refuses on any sign of a draft and on any form that needs more than a rating and notes. Local input is read before the first request and the interview is re-read last before the write. The session user comes from the page's `currentUser.id`, not the credentials file. This supersedes "submitting a scorecard is not a command" in the entry above.
- 2026-11-04 `--credit` defaults to nobody (the UI default); `me` resolves through `sessionUserID()` and is an error under `GREENHOUSE_COOKIE` rather than a silent `0`. `--source` is id-only: names repeat across groups, and `tracking-link sources` is the lookup.
- 2026-11-04 `job posts` exists because nothing else exposes job post ids. `first_published_at` keeps the page's `MM/DD/YYYY` with an `_iso` sibling, following `applied_at`.
