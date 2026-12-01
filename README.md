# greenhouse-cli

CLI for Greenhouse Recruiting, built for agents and automation. Pulls what your own Greenhouse login can see as JSONL: jobs, pipeline counts per stage, candidates per stage, the review queue, application detail, scorecards, interviews, activity. Read-only except for three commands: `review feedback` leaves a quick rating on an application in review, `scorecard submit` submits your scorecard for an interview, and `tracking-link create` mints a job post tracking link.

Greenhouse's public API cannot scope a credential to one hiring manager. The CLI speaks the web app's internal endpoints using your browser session cookie instead. Private repository.

## Install

The module is private, so tell Go to skip the proxy once, then install:

```bash
go env -w GOPRIVATE=github.com/tammersaleh/greenhouse-cli
go install github.com/tammersaleh/greenhouse-cli/v2/cmd/greenhouse@latest
```

Git clones over HTTPS with your `gh` credentials. The binary lands in `$(go env GOBIN)`.

## Log in

```bash
greenhouse auth login --chrome
```

Reads the Greenhouse session cookie from Google Chrome. macOS asks once for access to the "Chrome Safe Storage" keychain item. Sign in to Greenhouse in Chrome first. Alternatively paste a `Cookie:` header value:

```bash
pbpaste | greenhouse auth login --stdin
```

Without `--profile`, every Chrome profile holding a Greenhouse session is validated over the network and the first that authenticates wins; `--profile "Profile 1"` pins one. Login validates the session with `GET /dashboard` and stores `_session_id` and your user id in `credentials.json` (mode 0600) under `os.UserConfigDir()/greenhouse-cli/`. Setting `GREENHOUSE_COOKIE` to a raw `Cookie:` header value overrides the file. `GREENHOUSE_CHROME_SAFE_STORAGE_PASSWORD` skips the keychain prompt.

```bash
greenhouse auth status    # validates over the network; exit 2 when dead
greenhouse auth logout    # deletes credentials.json
```

The session is shared with Chrome and has no client-side expiry. When Greenhouse ends it server-side, commands exit 2 with `not_authed`; sign in again in Chrome and rerun `auth login --chrome`.

## Use

Every command prints JSONL rows and a `_meta` trailer. See `skills/greenhouse-cli/SKILL.md` for the row shapes and `SPEC.md` for the contract.

### Jobs

```bash
greenhouse job list                      # open jobs, one page
greenhouse job list --status closed --all
greenhouse job list --cursor 2           # resume from a trailer's next_cursor
greenhouse job pipeline 4563558006       # one row per stage with its active count
greenhouse job tasks 4563558006 4563559006
greenhouse job posts 4563558006          # one row per job post, with its job_post_id
```

`job list` takes `--status open|closed|all|draft` (default `open`). Greenhouse serves fixed pages, so `--limit` is rejected; `--all` walks every page. Each row carries `url`, the job dashboard link (`<api-url>/sdash/<id>`). `job pipeline` and `job tasks` take one or more job ids, echo each as `input`, and report an unknown id inline as `job_not_found` (exit 1, `_meta.error_count`). Reviewable stages carry `interview_stage_id`. `job posts` reads the Job Setup > Job Posts page: `job_post_id`, `title`, `internal`, `live`, `primary`, `tracking_links_supported`, `location`, `first_published_at` (with `_iso`), `job_board_id`, `job_board`, `url`. It is the only place job post ids come from.

### Candidates

```bash
greenhouse candidate list --job 4563558006                      # active candidates, first page
greenhouse candidate list --job 4563558006 --stage "Offer" --all
greenhouse candidate list --job 4563558006 --status rejected --cursor 2
```

Greenhouse renders the candidate table 30 rows per page, so `--limit` is rejected. `--cursor N` is the page number, `--all` walks pages, and `has_more` comes from the page's pagination links. `--stage` is the stage display name exactly as Greenhouse shows it. Rows carry `person_id`, `application_id`, `interview_stage_id`, `name`, `company`, `stage`, `status_text`, and `url` (the candidate profile, `<api-url>/people/<person>?application_id=<app>`). For rejected and hired candidates `status_text` is the status and date ("Rejected Sep 30, 2026") and `stage` is the stage they left from.

### Duplicate candidates

```bash
greenhouse candidate duplicates                                  # one person, several applications, across every open job
greenhouse candidate duplicates --job 4551308006 --job 4551309006 --status all
greenhouse candidate duplicates --cross-person                   # also Greenhouse's own "possible duplicate" pairs
```

Sweeps every page of `candidate list` for the jobs (default: all open jobs, active applications) and prints one row per person holding more than one application: `person_ids`, `matches` (`["same_person"]`), `applications` (`[{person_id, application_id, job_id, job_name, stage, status_text, url}]`), `url` (the person's profile). `--status all` adds the rejected and hired sweeps. `--cross-person` then reads Greenhouse's duplicate alert once per person and emits a row per flagged pair of person records with `matches` from `same_email`, `same_name`, `same_phone`, `same_linkedin`; the counterpart's applications are listed only when the sweep covered them. A private candidate the session cannot open is an inline `forbidden` row with `error_count` on the trailer. Live on 18 open jobs: the default sweep is about 25 requests and 20 seconds, `--cross-person` adds one request per person (about 270, 75 seconds in all), and `--status all` is about 220 requests and 4 minutes.

### Review queue

```bash
greenhouse review list --job 4563558006
greenhouse review list --job 4563558006 --stage hiring_manager_review
```

One row per application waiting in the job's review queues (`application_review`, `hiring_manager_review`, both by default): `application_id`, `person_id`, `position`, `total`, `url` (the candidate profile). The queue carries nothing else; `application get` fills in the rest.

### Leaving feedback

```bash
greenhouse review feedback 54368141006 --rating yes
greenhouse review feedback 54368141006 --rating strong_yes --notes "Strong systems background."
```

One of the three commands that write (the others are `scorecard submit` and `tracking-link create`). It leaves the review page's quick rating (`strong_no`, `no`, `yes`, `strong_yes`; `definitely_not` is accepted as an alias of `strong_no`) with optional notes on one application, the same as the "Leave feedback" button. It does not advance, reject, or skip. The application must be in a reviewable stage; otherwise the command exits 1 with `not_reviewable`. The row carries `scorecard_id`, `rating`, `notes`, and `submitted_at` as the server stored them; `rating` uses the same names as `overall_recommendation` on `application scorecards`. Submitting again updates the same scorecard.

If the POST fails in a way that leaves the result open (a gateway error after retries, a lost connection), the command exits 1 with `write_outcome_unknown`; check `greenhouse application scorecards <app>` before resubmitting.

### Submitting a scorecard

```bash
greenhouse application interviews 54368141006                  # find the interview_id you owe a scorecard on
greenhouse scorecard submit 54368141006 --interview 55176590006 --rating yes --notes-file notes.txt
pbpaste | greenhouse scorecard submit 54368141006 --interview 55176590006 --rating mixed --notes-file -
```

Submits your scorecard for one interview: an overall rating (`strong_no`, `no`, `mixed`, `yes`, `strong_yes`) and the notes from a file or stdin. `neutral` is accepted as an alias of `mixed` and `definitely_not` of `strong_no`. It does not edit a submitted scorecard, rate attributes, or answer scorecard questions. The row carries `interview_id`, `scorecard_id`, `rating`, `notes`, and `submitted_at` as the server stored them.

The command refuses before writing when it cannot do the whole job:

- `interview_not_found` and `not_interviewer` mean the interview id is wrong or you are not on it.
- `scorecard_exists` means you already submitted one.
- `scorecard_form_unavailable` means the interview has no kit, so there is no form to submit.
- `scorecard_needs_fields` means the form has questions to answer or an attribute that requires a note.
- `scorecard_draft_exists` means the form already holds an autosaved draft or a value.

For the last three the hint carries the link to finish in the browser.

The POST is sent once and never retried, because a replay could create a second scorecard. If the result cannot be established the command exits 1 with `write_outcome_unknown`. That includes a gateway, throttling, or network error on the POST with no scorecard found right afterward. Check `greenhouse application scorecards <app>` before running it again.

### Tracking links

```bash
greenhouse tracking-link sources 4712768006                                   # the modal's source list for a job post
greenhouse tracking-link create 4712768006 --source 4000008006                # mint the link, nobody credited
greenhouse tracking-link create 4712768006 --source 4000008006 --credit me    # credit the session user
```

`sources` lists one row per option of the "Get a Tracking Link" modal for a job post (`source_id`, `name`, `group`); names repeat across groups, so pass the id. `create` also writes: it POSTs the modal's form and prints `source`, `credited_user_id` (null for nobody), `token`, and `url`, the `https://grnh.se/<token>` short link Greenhouse returned. `--credit` takes a numeric user id or `me`; `me` needs a stored session (`identity_unavailable` under `GREENHOUSE_COOKIE`). An unknown job post is `job_post_not_found`, a source the modal does not offer is `source_not_found`.

There is no list: Greenhouse Recruiting has no page or endpoint that lists existing tracking links. The create endpoint is idempotent per post, source, and credited user, so rerunning `create` with the same arguments returns the existing link, which is also the recovery for `write_outcome_unknown`.

### Applications

```bash
greenhouse application get 54368141006            # candidate and application detail, one row
greenhouse application scorecards 54368141006     # one row per submitted scorecard; is_mine marks yours
greenhouse application stages 54368141006         # one row per pipeline stage
greenhouse application interviews 54368141006     # one row per interview, in stage order, with scorecard_url
greenhouse application activity 54368141006       # notes, emails, stage moves
greenhouse application documents 54368141006      # attached files: resume, cover letter, other
greenhouse application documents 54368141006 --type resume --out ~/Downloads/candidates
```

Every subcommand takes one or more application ids (from `candidate list` or `review list`), echoes each as `input`, and reports an unknown id inline as `application_not_found`. `get` carries contact details, source, tags, current stage, `has_resume`, custom fields, and `url` (the candidate profile, `<api-url>/people/<person>?application_id=<app>`); resume links are never emitted. `interviews` rows carry `interview_kit_id` and `scorecard_url`, the link to that interview's scorecard form (`<api-url>/guides/<kit>/people/<person>?application_id=<app>#scorecard`, null without a kit). `url` and `scorecard_url` are the only links a row carries, built by the CLI from `--api-url` and the ids, never copied from Greenhouse. Scorecard notes and activity bodies arrive as HTML in `body` with a plain-text `body_text`. `activity` sets `has_more` on the trailer when Greenhouse says the feed continues; there is no way to page it yet.

`documents` lists one row per attached file: `document_id`, `type` (`resume`, `cover_letter`, `other`), `extension`, `display_name`, `file_name`, `visibility`, `virus_status`, `stage_name`, `from_profile`. No URL is ever printed. With `--out DIR` each file is downloaded to `DIR/<application_id>-<type>-<document_id>.<extension>` (the directory is created if missing, reruns overwrite) and the row gains `path` and `bytes`. A file Greenhouse has not cleared (`virus_status` other than `no_virus_detected`) is reported inline as `document_not_downloadable` and never written; a download that fails is `download_failed`. Either bumps `error_count` and exits 1 while the rest of the run continues. Each file is written to a `.greenhouse-*.part` temp file in `DIR` and renamed on completion, so a killed run can leave one behind; delete it.

## Development

```bash
mise run setup-hooks   # once: pre-push runs mise run check
mise run check         # test + lint + build
```
