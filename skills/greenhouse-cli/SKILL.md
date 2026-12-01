---
name: greenhouse-cli
description: "Read Tammer's Greenhouse hiring pipeline: his reqs, candidates per stage, the HM review queue, and per-application detail (contact, stages, scorecards, interviews, activity, attached documents with download), leave his quick review rating on an application, submit his interview scorecard, and mint job post tracking links. Load this BEFORE running any `greenhouse` command - the CLI has its own grammar (`greenhouse job pipeline <job>`, `greenhouse candidate list --job <id>`), not Greenhouse URL paths. Reach for it on any question about who is in a req, what stage they are in, what is waiting on Tammer, or what happened with a candidate."
argument-hint: ""
allowed-tools:
  - Bash(greenhouse *)
---

# Greenhouse CLI

CLI over Greenhouse's internal web-app API, authenticated with Tammer's
Chrome session, so it sees exactly what his login sees. Every command is
read-only except `review feedback`, which leaves a quick rating with
optional notes on one application, `scorecard submit`, which submits his
scorecard for one interview, and `tracking-link create`, which mints a job
post tracking link. Nothing else writes: no advancing, rejecting, skipping,
notes, tags, or following.

## Auth

`greenhouse auth status` validates the stored session over the network and
prints `{user_id, user_name, email, auth_method, saved_at, path, source}`
(`user_name` and `email` may be null). Exit 2 with
`error: not_authed` means the session is dead. Tammer must then sign in to
Greenhouse in Chrome and run `greenhouse auth login --chrome` himself (macOS
keychain prompt; he has to be present) or `pbpaste | greenhouse auth login
--stdin` with a `Cookie:` header value. `GREENHOUSE_COOKIE` overrides the
stored file. Never print, log, or store the cookie.

## Output

JSONL on stdout, one object per line, then a `_meta` trailer, always
present: `{"_meta":{"has_more":false}}`. List commands add `next_cursor`.
Info commands (`job pipeline`, `job tasks`, `job posts`, every `application` verb) take
one or more ids, echo each as `input`, and report a bad id inline
(`{"input":"1","error":"job_not_found",...}`) with `_meta.error_count`.
Fatal errors are one JSON object on stderr with `error`, `detail`, `hint`.
A trailer carrying `error` means the rows above it are incomplete; never
read a rate limit or auth failure as "no results".

Exit codes: `0` success, `1` general or partial failure (including
`forbidden` and `parse_error`), `2` auth, `3` rate limited after retries,
`4` network.

Global flags: `--fields a,b,c` projects rows (a missing field is `null`;
`input` and `error` always survive); `--cursor N` and `--all` page list
commands (`--cursor` is a 1-based page number); `--limit` is rejected with
`invalid_flags` on `job list` and `candidate list` because Greenhouse serves
fixed pages; `--quiet`; `--timeout 2m`; `--trace` writes per-request
diagnostics to stderr (paths, status, latency; never cookies, bodies, or
names).

## Commands

Job `4563558006` and `<app>` are placeholders; ids come from `job list`,
`candidate list`, and `review list`.

| Task | Command | Row |
|---|---|---|
| My jobs | `greenhouse job list [--status open\|closed\|all\|draft] [--all]` | `id`, `name`, `requisition_id`, `department`, `location`, `active_candidates`, `new_candidates`, `days_open`, `is_template`, `approval_pending`, `following`, `job_tags`, `role_tags`, `url` |
| Count per stage | `greenhouse job pipeline 4563558006` | `input`, `job_id`, `stage`, `order`, `count`, `reviewable`, `review_permitted`, `interview_stage_id` (reviewable stages only) |
| What is waiting on the job | `greenhouse job tasks 4563558006` | `input`, `job_id`, `application_review_count`, `hiring_manager_review_count`, `needs_decision_all`, `needs_decision_mine`, `needs_interview_all`, `needs_interview_mine`, `interviews_today`, `scorecards_due`, `forms_to_send`, `forms`, `take_home_to_send`, `take_home_to_grade`, `offers_count`, `alerts_count` |
| Job posts and their ids | `greenhouse job posts 4563558006` | `input`, `job_id`, `job_post_id`, `title`, `internal`, `live`, `primary`, `tracking_links_supported`, `location`, `first_published_at`, `first_published_at_iso`, `job_board_id`, `job_board`, `url` |
| Candidates on a job | `greenhouse candidate list --job 4563558006 [--stage "Onsite"] [--status active\|rejected\|hired] [--cursor 2] [--all]` | `job_id`, `person_id`, `application_id`, `interview_stage_id`, `name`, `company`, `stage`, `status_text`, `url` |
| People who applied more than once | `greenhouse candidate duplicates [--job 4563558006 ...] [--status active\|all] [--cross-person]` | `person_ids`, `matches` (`same_person`, or the alert flags `same_email`, `same_name`, `same_phone`, `same_linkedin`), `applications` (`[{person_id, application_id, job_id, job_name, stage, status_text, url}]`), `url` |
| Review queue | `greenhouse review list --job 4563558006 [--stage application_review\|hiring_manager_review]` | `job_id`, `review_type`, `application_id`, `person_id`, `position`, `total`, `url` |
| Candidate and application detail | `greenhouse application get <app>...` | `input`, `application_id`, `person_id`, `job_id`, `job_name`, `job_location`, `applied_at`, `applied_at_iso`, `name`, `first_name`, `last_name`, `preferred_name`, `pronouns`, `emails`, `phones`, `addresses`, `location`, `company`, `title`, `employment`, `education`, `websites`, `source`, `is_referral`, `is_internal`, `is_agency`, `is_private`, `tags`, `followed`, `current_stage`, `current_stage_id`, `has_resume`, `custom_fields`, `questions` (`[{question, answer, answer_text, private}]`, the job post application answers such as relocation and work authorization; `[]` when not sent), `url` |
| Stage history | `greenhouse application stages <app>...` | `input`, `application_id`, `stage_id`, `interview_stage_id`, `stage`, `order`, `is_current`, `app_reviewable`, `entered_at`, `exited_at`, `days_in_stage`, `task_count`, `tasks` (`[{type, status, name, action_time}]`) |
| Interviews, scheduled or not | `greenhouse application interviews <app>...` | `input`, `application_id`, `stage`, `stage_id`, `interview_stage_id`, `interview`, `interview_id`, `interview_step_id`, `status`, `scheduled_at`, `ends_at`, `location`, `video_provider`, `interviewers` (`[{name, user_id, needs_scorecard, scorecard_id, scorecard_submitted}]`), `scorecard_submitted`, `take_home_test`, `scorecard_only`, `priority`, `interview_kit_id`, `scorecard_url` |
| Submitted scorecards | `greenhouse application scorecards <app>...` | `input`, `application_id`, `scorecard_id`, `interview`, `interviewer`, `interviewer_id`, `is_mine`, `submitted_at`, `overall_recommendation`, `edited`, `body`, `body_text`, `attributes`, `questions` |
| Leave a review rating (writes) | `greenhouse review feedback <app> --rating strong_no\|no\|yes\|strong_yes [--notes TEXT]` | `input`, `application_id`, `person_id`, `scorecard_id`, `rating`, `notes`, `submitted_at` |
| Submit an interview scorecard (writes) | `greenhouse scorecard submit <app> --interview <interview_id> --rating strong_no\|no\|mixed\|yes\|strong_yes --notes-file PATH\|-` | `input`, `application_id`, `person_id`, `interview_id`, `scorecard_id`, `rating`, `notes`, `submitted_at` |
| Tracking link sources for a job post | `greenhouse tracking-link sources <post>` | `input`, `job_post_id`, `source_id`, `name`, `group` |
| Mint a tracking link (writes) | `greenhouse tracking-link create <post> --source <source_id> [--credit <user_id>\|me]` | `input`, `job_post_id`, `source_id`, `source`, `credited_user_id`, `token`, `url` |
| Attached files, optionally downloaded | `greenhouse application documents <app>... [--type resume\|cover_letter\|other] [--out DIR]` | `input`, `application_id`, `document_id`, `type`, `extension`, `display_name`, `file_name`, `visibility`, `virus_status`, `stage_name`, `from_profile`, plus `path` and `bytes` with `--out` |
| Activity feed | `greenhouse application activity <app>...` | `input`, `application_id`, `activity_id`, `kind` (`activity`, `email`, `interview`, `note`), `author`, `created_at`, `subject`, `visibility`, `email_from`, `email_to`, `email_cc`, `body`, `body_text` |

`candidate list` defaults to `--status active`, 30 rows per page.
`review list` defaults to both queues in one run. `application` verbs
resolve `person_id` from the application id themselves; pass only
application ids.

When linking Tammer to a candidate or a job, paste the row's `url` verbatim.
Never assemble a Greenhouse link yourself: the host is tenant-specific
(`app.greenhouse.io` is a 404) and the CLI already built the right one.

## Writing: `review feedback`

`greenhouse review feedback <app> --rating yes [--notes "..."]` is one of
the three commands that change Greenhouse (the others are `scorecard
submit` and `tracking-link create`). It submits the review page's "Leave
feedback" quick rating on one application. It does not advance, reject, or
skip the application, and it cannot be batched. Only run it when Tammer has
said which application to rate and how; never infer a rating from a
scorecard or resume. The application must be in a reviewable stage
(`application_review` or `hiring_manager_review` in `review list`); otherwise
the command exits 1 with `not_reviewable`.

The row's `rating` uses the same names as `overall_recommendation` on
`application scorecards` (`strong_no`, `no`, `yes`, `strong_yes`), so verify
a write by comparing the two directly. `definitely_not` is accepted as an
alias of `strong_no` on input only.

A second run on the same application updates the same scorecard rather than
adding one. `write_outcome_unknown` (exit 1) means the POST failed after
retries and the result is not known: run `greenhouse application scorecards
<app>` and look for the quick-feedback scorecard before resubmitting.
`notes` in the row is what the server stored, not what was sent.

## Writing: `scorecard submit`

`greenhouse scorecard submit <app> --interview <interview_id> --rating yes
--notes-file notes.txt` submits Tammer's scorecard for one interview: the
overall rating and the notes. It is the form behind `scorecard_url`. It
does not edit a submitted scorecard, rate attributes, or answer scorecard
questions, and it cannot be batched.

Only run it when Tammer has given both the rating and the notes for that
interview. Never infer a rating from the notes, a transcript, or another
scorecard, and never write the notes yourself and submit them unreviewed.
If either is missing, ask.

1. `greenhouse application interviews <app>` for the `interview_id`: the
   row whose `interviewers[]` entry for Tammer has `needs_scorecard: true`
   and `scorecard_submitted: false`.
2. Write the notes to a file (or pipe them with `--notes-file -`). Plain
   text, sent verbatim.
3. Run the command once.

`--rating` is `strong_no`, `no`, `mixed`, `yes`, or `strong_yes`. `mixed`
is the UI's "Mixed". `neutral` and `definitely_not` are input aliases of
`mixed` and `strong_no`.

The command refuses before writing anything (exit 1, nothing changed):

- `interview_not_found`: no such `interview_id` on the application.
- `not_interviewer`: Tammer is not an interviewer on it.
- `scorecard_exists`: he already submitted one. Read it with `application
  scorecards`. There is no edit command.
- `scorecard_form_unavailable`: the interview has no kit, so there is no
  form to submit. Hand Tammer the candidate link in the hint.
- `scorecard_needs_fields`: the form has questions to answer or an
  attribute that requires a note. Hand Tammer the link in the hint.
- `scorecard_draft_exists`: the form already holds an autosaved draft or a
  value, probably his own half-finished scorecard. Hand him the link in the
  hint. Never try to work around it.
- `parse_error`: the form is not the shape the CLI knows. Stop and report.

`scorecard_rejected` means Greenhouse answered the submit with an error and
created nothing. Hand Tammer the link in the hint.

`write_outcome_unknown` (exit 1) means the POST was sent and the result
could not be established. That includes a gateway error, throttling, or a
dropped connection on the POST with no scorecard found right afterward: it
may still land. The POST is a create and is never retried, so never rerun
the command after it. Run `greenhouse application scorecards
<app>`, look for a row with `is_mine: true` on that interview, and tell
Tammer what is there. Rerun only when he says so.

An `http_error` (a 4xx) or `forbidden` from the submit means Greenhouse
refused the request and created nothing. Report it. Do not retry.

On success the row's `rating`, `notes`, and `submitted_at` are what the
server stored. Confirm with `application scorecards`.

## Writing: `tracking-link create`

A tracking link is a `https://grnh.se/<token>` short URL that opens the
public job post with `gh_src=<token>`, so applications through it are
attributed to a source (and optionally a user). To mint one:

1. `greenhouse job posts <job>` for the `job_post_id` (the external post,
   `tracking_links_supported: true`).
2. `greenhouse tracking-link sources <post>` for the `source_id`. Names
   repeat across groups (`LinkedIn` exists in several); pick by `group` and
   pass the id.
3. `greenhouse tracking-link create <post> --source <source_id>` and, when
   Tammer wants the credit, `--credit me`. Nobody is credited by default,
   as in the UI.

The row's `url` is the link to hand to Tammer; `token` is its path. The
endpoint is idempotent per post, source, and credited user: rerunning the
same command returns the same link and never makes a second one, so
`write_outcome_unknown` (exit 1) is recovered by rerunning the identical
command. There is no list command; Greenhouse has no page that lists
existing links, so a lost link is recovered the same way. `--credit me`
needs the stored session (`identity_unavailable` under `GREENHOUSE_COOKIE`);
pass the numeric user id from `greenhouse auth status` instead.

## Recipes

What is in my review queue: `greenhouse review list --job <job>` gives only
ids and queue position, so follow with `greenhouse application get <app>...`
over the `application_id`s for names, source, and `applied_at`.

Who is in stage X: `greenhouse candidate list --job <job> --stage "<Stage
Name>" --all`. The name must match the stage display name from
`job pipeline` exactly.

What happened with this candidate: `greenhouse application activity <app>`
(read `body_text`, filter on `kind`) plus `greenhouse application scorecards
<app>` for `overall_recommendation` and `body_text`. `application stages`
gives the dates in and out of each stage.

Which scorecard is Tammer's: filter `application scorecards` rows on
`is_mine: true`. Never match on `interviewer` (a display name). `is_mine`
is null when the row's `interviewer_id` is unknown (a scorecard
transferred from another application) or when the session has no stored
user id (`GREENHOUSE_COOKIE`); then fall back to `interviewer_id` against
`auth status` `user_id`, and only then to the name. Exit 1 with a
`parse_error` row for the input means the rows are complete but the
`interviewer_id`/`is_mine` join failed, so both are null.

Who applied to several roles, or exists twice in Greenhouse: `greenhouse
candidate duplicates` (all open jobs, active applications, about 20 seconds)
and read `applications[]` for the jobs and stages. Add `--cross-person` for
Greenhouse's own duplicate-person pairs (one request per person, about a
minute more); a pair's second person often has no application in the sweep,
so `applications` may cover one person only. `--status all` includes
rejected and hired applications and takes minutes. Exit 1 with
`error_count` on the trailer means a private candidate could not be checked;
the rows above are still complete for everyone else.

What is scheduled: `greenhouse application interviews <app>` and filter on
`status` and `scheduled_at`. `scheduled_at` can be null while `status` is
`COMPLETE` for scorecard-only interviews (`scorecard_only: true`). `status`
values seen: `TO_BE_SCHEDULED`, `SCHEDULED`, `AWAITING_FEEDBACK`,
`COLLECT_FEEDBACK`, `COMPLETE`, `SKIPPED`.

To hand Tammer the scorecard form for an interview, paste the row's
`scorecard_url` verbatim. It is null when the interview has no kit
(`interview_kit_id: null`), and it is present whether or not a scorecard is
due, so check `interviewers[].needs_scorecard` for what he owes.

## Gotchas

- `--stage` on `candidate list` is the display name, and the filter is
  server-side. `review list --stage` is the review type, not a name.
- Rejected and hired rows from `candidate list` put the status and date in
  `status_text` ("Rejected Sep 30, 2026") and the stage they left from in
  `stage`. Nothing parses the date out.
- Three stage ids. `interview_stage_id` is the job's stage definition (the
  one `job pipeline` and `candidate list` carry). `stage_id` is this
  application's instance of that stage. `interview_step_id` is one
  interview within a stage. Join on `interview_stage_id` across commands.
- Resume and attachment URLs are never emitted; `has_resume` is the only
  signal on `application get`. To read a resume, run `greenhouse application
  documents <app> --type resume --out DIR` and open the `path` in the row.
  Files are named `<app>-<type>-<id>.<ext>` and reruns overwrite them. A
  `document_not_downloadable` row means Greenhouse has not virus-cleared the
  file; a `download_failed` row means rerun. Join URLs for video calls are
  stripped too.
- `job list` fits on one page in practice; `--all` is harmless.
- Job post ids are not job ids. `tracking-link` commands take the
  `job_post_id` from `job posts`; a job id there is `job_post_not_found`.
- `candidate duplicates` has no `--cursor` or `--all`: it always sweeps
  everything asked for. A trailer with `error` and `has_more: true` means
  the sweep stopped early and the rows above are incomplete; rerun it.
- `review list` `total` is the count of entries in that queue, computed
  client-side. Greenhouse's own totals on the page are wrong.
- `application activity` sets `has_more: true` on the trailer when the feed
  continues, with no `next_cursor`; there is no way to page it yet.
- `activity` and `scorecards` bodies are HTML in `body`; read `body_text`.
- A 403 is an inline `forbidden` row on `job` commands and fatal on
  `application` commands.

## Privacy

Every row past `job list` is personnel data. Never paste candidate names,
emails, phones, addresses, notes, scorecard text, or activity bodies into a
repo, test fixture, doc, commit message, or Slack message. Summaries go in
the brain repo only where its CLAUDE.md allows. Numeric ids are fine.
