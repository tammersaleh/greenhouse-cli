# greenhouse-cli

You are the owner and long-term maintainer of this codebase, and its design is up to you.

Agent-first CLI for reading Greenhouse Recruiting as the logged-in user. The binary is `greenhouse`; the repository and Go module are `greenhouse-cli` (mirroring `lattice-cli` -> `lattice`, `slack-cli` -> `slack`). Go, Kong, JSONL output, non-interactive and scriptable.

`SPEC.md` is the source of truth for the command surface and output contract. `README.md` is user-facing usage. `skills/greenhouse-cli/SKILL.md` is the agent-facing skill. The sibling repo at `~/src/github.com/tammersaleh/lattice-cli` is the reference implementation for everything below (its `internal/output` is copied here verbatim, its `internal/auth/chrome.go` is the Chrome cookie reader to adapt); when this file is silent, do what it does. The project plan with the discovery narrative lives in the brain repo at `~/brain/cw/projects/greenhouse-cli/plan.md`.

## Status

Scaffolded 2026-10-09: `version`, output package, mise/lint/goreleaser/release-please, SPEC.md. Landed 2026-10-09: `internal/api` (client, retries, tracer), `internal/auth` (credentials file, Chrome reader), `internal/greenhouse` js-metadata extractor, `auth login|status|logout`, `job list|pipeline|tasks`, react-props and candidate-table parsers, `candidate list`, `review list`, `application get|scorecards|stages|interviews|activity` (shared `runInfo` loop, `BodyText`, `StripPaths`). All five `application` commands verified live on the installed 1.1.0 binary 2026-10-09. Skill installed 2026-10-09. `review feedback` (first write; `api.Client.PostJSON`, CSRF, idempotency hook) shipped 1.2.0 on 2026-10-14 and verified live the same day: the POST landed but the row mapped the wrong scorecard fields (`notes`, `updated_at` do not exist), fixed in 1.2.1. `application documents` (list and download resume, cover letter, other; `internal/api` download client) shipped 1.3.0 on 2026-10-14 and verified live the same day: listing, both downloads, `--type`, `--trace` with no signature or file name in the trace. `url` on job, candidate, review, and application rows shipped 1.4.0 on 2026-10-14 and verified live the same day on all four commands. 2026-10-15: `candidate list` parse fix for prospect tables, linkless rows, and `Needs decision in <Stage>` (1.4.1); `candidate duplicates` with `--cross-person` (1.5.0); `questions` on `application get` rows (1.6.0); `review feedback` emits `strong_no` with `definitely_not` as an input alias (`feat!`, 2.0.0). Four parallel worktree agents, serial integration, each release installed and verified live the same day. `Retry later` 2xx bodies retried as throttling (2.0.2). 2026-10-16: `video_conferencing_provider` object fix, `user_name` and `email` on `auth status`, `interviewer_id` and `is_mine` on `application scorecards` via the stages-and-interviews join (2.1.0, verified live on the installed binary the same day). 2026-11-04: `job posts`, `tracking-link sources`, `tracking-link create` (second write command, form-encoded `api.Client.PostForm`; the endpoint is idempotent per post, user, source, so a rerun recovers the link) shipped 2.2.0 and were verified live the same day; 2.2.1 maps the modal's live 500 for an unknown post to `job_post_not_found` (the 404 claim in the first SPEC draft had only been verified on the POST, a lesson: verify each status on the exact request the CLI makes). Greenhouse Recruiting has no tracking-link list; see the API notes. 2026-11-30: `interview_kit_id` and `scorecard_url` on `application interviews` rows (the CLI-built link to the interview's scorecard form). 2026-11-30: `scorecard submit` (third write command; `api.Client.PostJSONOnce`, the POST sent once and never replayed, the outcome read with GETs). Tammer approved it before any live capture: the request was read from the JS bundle and no live POST has been made, so the first real submit is the live test. SPEC.md lists what that run must verify. Next: the deferred commands in SPEC.md.

## Greenhouse API notes

Discovered 2026-10-08 against the live tenant `app6.greenhouse.io` by fetching pages with the Chrome session cookie and reading react-rails props and JS bundles. Nothing here is documented by Greenhouse; re-verify a path when it 404s or changes shape.

### Session

- Rails app (Devise). Unauthenticated or expired session: 302 to `/users/sign_in` (HTML request) or `/users/sign_in.json` (XHR request). A bogus `_session_id` behaves the same. 403 means the session is fine but the user lacks permission. 404 for an id the user cannot see.
- The only cookie that matters is `_session_id` on `app6.greenhouse.io` (HttpOnly, no stored expiry; a browser session cookie that Chrome keeps across restarts). `cf_clearance` on `.greenhouse.io` is not required and neither is a browser User-Agent (`Go-http-client` answered 200). Everything else in Chrome's jar for the host is analytics.
- No refresh token, no rotation. Chrome and the CLI hold separate copies of a cookie that address the same server-side session; about 60 CLI requests did not disturb Chrome. Server-side idle timeout is unknown: note the date of every forced re-login in the brain plan.
- CSRF token is in `<meta name="csrf-token">`; only POSTs need it, so not v1.
- Cloudflare fronts the host but challenged nothing during discovery. Retry only on 429, 502/503/504, a body that positively identifies a challenge ("Just a moment..."), or a 2xx whose whole body is `Retry later` (the origin's own throttle, seen once 2026-10-15 on a candidate list page via curl, 12 bytes with a trailing newline; the refetch 2 s later succeeded. Headers were not captured and JSON endpoints are unverified). Any other HTML from a JSON endpoint is `parse_error` or `not_authed`.
- Chrome profile holding the session on Tammer's machine: `Profile 1`. Cookie decryption is lattice-cli's `internal/auth/chrome.go` with `_session_id` as the marker cookie and host filter `host_key = 'app6.greenhouse.io'`. There is no expiry to rank profiles by, so validate each over the network.
- Tammer's Greenhouse user id: `4321709006`, from `<script class="js-metadata" data-key="Greenhouse.userId" data-value="...">` on every page. `auth status` reads it from `/dashboard`.
- The dashboard also carries `ZendeskConfig.userName` and `ZendeskConfig.userEmail` js-metadata (2026-10-16); `auth status` emits them as `user_name` and `email`. The other non-route keys are analytics config (`amplitude*`, `ZendeskConfig.*`, `Config.Recurly.public_key`, `DateFormat`, `TimeFormat`).

### Transport

Two kinds of endpoint, both GET with the cookie:

1. JSON endpoints. Send `Accept: application/json, text/javascript, */*; q=0.01` and `X-Requested-With: XMLHttpRequest`. `.json` suffixes and `format=json` mostly 500 or 404; use the exact paths below.
2. HTML pages carrying react-rails props: `<div data-react-class="X" data-react-props="{html-escaped JSON}">`. Tokenize with `golang.org/x/net/html`, take the attribute value (the tokenizer already decodes entities; do not `html.UnescapeString` again), `json.Unmarshal`. The candidate list is a plain HTML table. Every page also carries `<script class="js-metadata" data-key="Routes.*" data-value="...">` route templates (80 of them) if a path is ever needed that is not listed here.

### Endpoint map (verified 200 unless noted)

Jobs

- `GET /alljobs/list?showing=open|closed|all|draft[&user_filter=all_users][&type_filter=any_role|hiring_manager|recruiter|coordinator|sourcer|following][&page=N]` -> `{status, total_count, jobs:[{id, name, href, requisition_id, department_name, location, active_candidates, active_candidates_path, new_candidates, new_candidates_path, days_open, is_template, approval_pending, following, job_tags, role_tags, follow_path, unfollow_path, can_follow}]}`. `showing` is the status filter (18 open, 2 closed, 20 all for Tammer). The `job_status=`, `type=`, `job_status_filter=`, `per_page=` parameters are ignored. Everything fit on page 1; page 2 returned 0 jobs and a bogus `total_count: 30`. Trust `total_count` only on page 1 and stop on an empty page.
- `GET /jobs_filter_list` -> `{results:[{id, name, offices, department, requisition_id, is_template}]}`.

Job pipeline (`<job>` = hiring plan id)

- `GET /sdash/<job>/stages_for_pipeline` -> `{status, stages:[{name, count, path, isAppReviewable, appReviewPermitted, appReviewPath}]}`. `appReviewPath` carries `interview_stage_id` for reviewable stages (Application Review `7423550006`, Hiring Manager Review `7423551006` on job 4563558006).
- `GET /sdash/<job>/pipeline_tasks` -> `{alerts:{alerts, totalCount, viewAllPath}, reviewableStages:{stages:[{count, priority, reviewType: application_review|hiring_manager_review, reviewPath, appReviewPermitted}]}, needsDecision:{allDecisionCount, allDecisionPath, myDecisionCount, myDecisionPath}, formsToSend:{forms:[{name, id, stage_name, count, peoplePath}], count}, needsInterview:{allInterviewCount, allInterviewPath, myInterviewCount, myInterviewPath}, interviewsToday:{count, interviews, viewAllPath}, scorecards:{count, scorecards, allScorecardsPath}, takeHomeTestsToBeSent:{label, count, viewAllPath}, takeHomeTestsToBeGraded:{...}, offers:{count, ...}}`. `offers.count` and `alerts.totalCount` verified live 2026-10-09 (both 0 on job 4563558006; `job tasks` emits only those two counts from the objects). The `my*` paths carry `recruiter_id=`/`coordinator_id=` set to the current user id.
- `GET /plans/<job>/openings` -> array of openings with custom fields.
- `GET /sdash/<job>/application_counts` -> 500 without the widget's parameters; skip.

Candidate lists (server-rendered HTML, 30 rows per page, `?page=N`, pagination links `<a aria-label="Page N" href=...>`; verified 2026-10-09 on job 4563558006: 16 active rows with no page links, rejected 30 + 17 rows with "Page 1" and "Page 2" links on both pages, an empty stage page)

- `GET /plans/<job>/candidates?hiring_plan_id=<job>&stage_status_id=<status>&type=all[&in_stages=<Stage+Name>][&sort=last_activity+desc][&page=N]`
- `GET /people?stage_status_id=<status>&sort_by=last_activity&sort_order=desc[&hiring_plan_id=...][&page=N]` (cross-job)
- Page layout: one header `<table>` holding `<tr class="table-header">` with `td.table-header-item` cells (one `table-header-name-column`), then one `<table class="person" application="<app>" person="<person>" data-provides="application_row" data-provides-for="<app>" current-interview-stage-id="<stage>" candidate_hiring_plan="<job>">` per candidate, each holding a single `<tr class="basic-info clickable candidate">`. The rows are not inside the header table. An empty result keeps the header table and shows "No candidate or prospect applications found".
- Row: `td.person-info-column` (itself carrying an `href`) holds `p.name a[href="/people/<person>?application_id=<app>&src=search"]` (person id, application id, name) and `p.title` (current company). `td.job-info-column` holds `p.job` (empty on job-scoped lists, the job name cross-job) and `div.status`.
- `div.status`, active rows: `<a class="toggle-interviews">Stage<span style="padding...">·</span>status text</a>`. The separator is in its own span with no surrounding whitespace in the text nodes.
- `div.status`, rejected rows: no anchor; `<span class="status-rejected semi-bold">Rejected</span> Sep 30, 2026<span>·</span>Stage`. Status first, stage second. Hired rows presumably use `status-hired`; the job had none to verify.
- `a.submit-feedback-link` ("Select Interview Kit", `modal_path=/people/<person>/applications/<app>/submit_feedback_options`) is on every row, active and rejected alike. It does not signal a pending kit, so the row carries no interview-kit field (removed 2026-10-09 after 0.4.0).
- XHR headers do not change the response: it is HTML either way.
- Tenant status ids are in SPEC.md "Tenant constants".
- Prospects (2026-10-15, 15 tables across 3 open jobs): a person added to the job without an application renders as a `table.person` too, with `current-interview-stage-id=""` and `candidate_hiring_plan=""`, a `tr.basic-info` that lacks the `candidate` class (with or without `clickable`), `p.job` reading `Prospect: <job name>`, and `div.status` reading `Uncategorized Prospects`. Some carry the person link, some do not. They are not counted in `active_candidates` and the parser skips them, keyed on the `p.job` prefix.
- Linkless candidate row (2026-10-15, 1 row on 1 open job): a `tr.basic-info candidate` (no `clickable`) whose `p.name` holds the name as plain text followed by `span.job-tag` labels, no `<a>`, no `href` on the cells, an empty `div.status`, and the usual numeric `person`, `application`, and `current-interview-stage-id` attributes on the table. Possibly a candidate the user cannot open.
- Separatorless status (2026-10-15, 50 rows across 14 open jobs): `div.status` holding plain text `Needs decision in <Stage>` with no anchor and no `·`. The only separatorless form observed on active lists; the parser maps it to `status_text` `Needs decision` and `stage` `<Stage>`. Any other separatorless text stays whole in `stage` (active) or `status_text` (status-first).
- Parser rules (confirmed live 2026-10-09, revised 2026-10-15): the page is recognized by `tr.table-header`; none is `parse_error`. The parser walks each `table.person`: exactly one `tr.candidate` is a row, none plus the prospect marker is skipped, none without it or more than one is `parse_error`. A `tr.candidate` or `td.person-info-column` outside any `table.person` is `parse_error`, so renamed markup is never an empty page. A row's ids come from the person link, and `table.person[person]` and `[application]`, when present, must equal them; without a link the ids come from those attributes (both required and numeric, else `parse_error`) and the name is the `p.name` text (the whole cell when there is no `p.name`) minus its `span.job-tag` and `p.title` children. The status cell is split on the first `·` (U+00B7) with whitespace and `&nbsp;` trimmed; a `span.status-*` in the cell means status first, stage second. Pagination links `a[aria-label="Page N"]` are collected from the whole page and `has_more` is "some link names a page greater than the current one".

Application review queue

- `GET /applications/review/app_review?hiring_plan_id=<job>[&interview_stage_id=<stage>]` -> HTML; props of `ApplicationReview.Wrapper` (confirmed 2026-10-09): `hiring_plan`, `reviewable_stages:[{app_stage_id, application_review, name, next_stage_path}]`, `applications:[{id, person_id, url:/applications/review/app_review/<app>}]` (exactly those three keys; `[]` for an empty queue), `current_application` (full: `transfer_modal_path`, `resume`, `advance_url`, `reject_url`, `skip_url`, `candidate_profile_url`, ...), `totalApplicationsWithFilter` and `totalApplicationsWithoutFilter` (JSON strings, both `"0"` with 5 entries in `applications`; unreliable, the CLI counts `applications`), `isFilteredView`, `appReviewSessionId`, `currentUserId`, `organizationId`, plus feature flags.
- `review list` decodes `applications[]` as `{id, person_id, url}`. Props without `applications` are `parse_error`, never an empty queue; `[]` is an empty queue. An entry without a numeric `id` or `person_id` is `parse_error`; `url` is not read. `total` is `len(applications)`. `reviewPath` from `pipeline_tasks` is requested with its own query string, never rebuilt.
- `GET /applications/review/app_review/<app>` -> JSON `{app:{id, person_id, applied_date, job_post:{title, url}, socials, websites, source, from_agency, resume, ...paths}}` for an application in a reviewable stage; `{"skip":true}` for any other application. Not a general resolver.
- Same endpoint, full shape (2026-10-14): `{app:{...}, skip, pending}`. `app` also carries `current_stage`, `submit_scorecard_feedback_path` (`/applications/review/app_review/<app>/submit_scorecard_feedback`), `current_scorecard` (null until the current user leaves quick feedback), `scorecards_and_feedbacks:[...]`, `scorecards:[...]`, `create_feedback_path` (`/applications/review/hiring_manager_feedback/<app>/feedback`) and `update_feedback_path` (null). The last two are referenced nowhere in the review JS bundle; the "Leave feedback" button uses `submit_scorecard_feedback_path`. `review feedback` uses this endpoint as its preflight and its idempotency check.
- `POST /applications/review/app_review/<app>/submit_scorecard_feedback` with JSON `{candidate_rating_id, notes, notes_with_tags}` (ratings definitely_not=1, no=2, yes=3, strong_yes=4, from `scorecard.ratings` in the bundle, re-read 2026-10-15 from `application_review-ba28a407953a122f.js`, which never mentions `strong_no`; the CLI names id 1 `strong_no` and accepts `definitely_not` as an alias; `notes_with_tags` is the @-mention markup form, sent equal to `notes`) -> 200 `{scorecard:{...}}`. Verified live 2026-10-14. The only write the CLI makes. Headers: the JSON Accept, `X-Requested-With: XMLHttpRequest`, `Content-Type: application/json`, `X-CSRF-Token` from `<meta name="csrf-token">` on `/dashboard` (accepted live; the token is per session, masked per page render, and only rotates on sign-in/out). The UI also allows notes-only with rating 0; untested.
- Quick-feedback scorecard shape (`current_scorecard`, `scorecards_and_feedbacks[]`, the POST response), verified live 2026-10-14: `{id, decision:{key, label}, body (html), raw_body (plain text as submitted), submitted_at (ISO with offset), author (display name), candidate_rating_id}`. `decision.key` uses the bundle names above (a `yes` record read live 2026-10-15 carried `decision.key: "yes"` with `candidate_rating_id: 3`; the id 1 case was seen on the 2026-10-14 POST response and is not re-readable by GET once the application leaves the reviewable stage, when the preflight answers `{"skip":true}`). No `notes` and no `updated_at`. The same record on `P/scorecards` reads `overall_recommendation: "strong_no"`, `candidate_rating_id: 1`, `interview_name: "Application Review"` (re-read 2026-10-15): recommendation keys differ between endpoints, and the CLI's `rating` uses the `P/scorecards` names. `app.scorecards[]` is a third shape (`{notes, notes_with_tags, interview_date, interview_time, overall_recommendation:{key,label}, interviewer_name, candidate_rating}`).
- `GET /applications/review/app_review/<app>/history` -> `{allApplicationsCount, activeApplications, previousApplications, candidateProfileUrl, showSeeAllLink}` (works for any application).
- `GET /applications/review/app_review/<job>/preload` -> `[]`.

Application resolution and detail

- `GET /applications/<app>` -> 302 `Location: https://app6.greenhouse.io/people/<person>?application_id=<app>`. The resolver; verified on review-stage, interview-stage, and rejected applications (re-verified 2026-10-09). An id that does not exist answers 500, not 404 (verified 2026-10-09 with `application get 1`); the resolver treats any non-redirect, non-retryable response as `application_not_found`. A JSON-mode request also redirects, so `api.Client.Get` in HTML mode is used and `Location` read.
- Browser pages (2026-10-14): `GET /people/<person>?application_id=<app>` is itself a 302 to `/people/<person>/applications/<app>/redesign` (200, `CandidateProfileRedesign.CandidateProfile` props). The `?application_id=` form is what Greenhouse puts in its own links, so `url` rows emit it. `GET /sdash/<job>` is the job dashboard (200, `JobDashboard.*` props) and the `href` in `/alljobs/list`; `/plans/<job>` is the job setup page (200) and `/plans/<job>/dashboard` is 404.
- `GET /applications/<app>/result` -> HTML `<table class="person ..." application="<app>" person="<person>" current-interview-stage-id="...">` (single search-result row; alternative resolver, also carries the current stage id).
- `P = /people/<person>/applications/<app>/redesign` (all JSON, XHR headers). Shapes captured 2026-10-09:
  - `GET P/candidate_details` -> `{candidateName:{first_name, legal_name, preferred_name|null, last_name, full_name, full_legal_name}, details:{currentJob:{title|null, company|null}, educations:[], employments:[], addresses:[{id, value, address_type_id:{value, label}}], tags:[{label, value}], customFields:[{id, name, value, value_type, field_type, private, ...}], websites:[]}, pronouns|null, location|null, permissions, gdprRule, educationOptions, emailOptions, phoneNumberOptions, addressOptions, websiteOptions, currencyOptions, referralFields}`. Emails and phones are not here; they are on the header. `educations`, `employments`, `websites` element shapes are unverified (empty live).
  - `GET P/application_details` -> `{details:{applicationDate ("September 14, 2026"), jobName, jobLocation}, formsPath, customFieldsPath, packets:[{id, name, url, can_download, permission_types}], jobPostQuestions:{questions:[{id, label, value, description, private}], status, can_send_job_post, updated_date, requested_by_name, submitted_through, paths:{sendJobPostQuestionsModalPath, sendJobPostQuestionsPath, resendJobPostQuestionsPath}}, agency_info, eeoc, ...}`. `packets[].url` is an attachment link: never emitted. `packets` are interview packets (offer approval and the like), not candidate files. `jobPostQuestions` verified 2026-10-15 on 6 applications across 5 jobs: `label` is the question text as shown in the UI, `value` is always a string (41 of 41 answers; 7 plain, 29 `<p>…</p>`, 5 `<p>` with an autolinked `<a>` for URL answers), `description` is a string (empty or long help text, up to 2.2k chars), `private` true on at most one question per application, `status` is `submitted` (answers present, `submitted_through` = job post title) or `to_be_sent` (`questions: []`, `submitted_through` null, seen on two sourced candidates). `jobPostQuestions` was never null or absent and `value` was never null, so those branches are untested live; `application get` treats them as `questions: []` and `answer: null`.
  - `GET P/stages` -> `{applicationStages:[{id, hpis_id, name, is_current_stage, app_reviewable, order, tasks:[{type (application_review|interview), status (to_do|completed), action_time (iso), payload:{name}, stage_name, is_dismissable, dismiss_hash}], entered_date (iso|null), exit_date (iso|null), days_in_stage (int|null), interview_kit_id (int|null), offer (bool), is_take_home_test, is_background_check, stage_interviews_path (/application_stages/<stage>/interviews/redesign), stage_take_home_tests_path, schedule_all_path, ...}]}`. `hpis_id` is the interview stage id. `id` here is the application stage id, distinct from the job's stage id.
  - `GET /application_stages/<stage>/interviews/redesign` -> JSON array of `{id|null, starts_at|null, ends_at|null, hiring_plan_id|null, hiring_plan_interview_step_id, name, priority, status (TO_BE_SCHEDULED|COLLECT_FEEDBACK|COMPLETE|AWAITING_FEEDBACK|SCHEDULED|SKIPPED seen), take_home_test, scorecard_only, location|null, video_conferencing_provider:{key}|null (a bare string during discovery, an object since 2026-10-16), video_conferencing_join_url|null, interviewers:[{id, display_name, user_id, interview_id, needs_scorecard, scorecard:{...scorecard shape}|null, scorecard_view_path, scorecard_edit_path, ...}], interview_kit_id (int|null), view_interview_kit_path, new_scorecard_path, non_schedulable_interview, can_self_schedule, candidate_event, ai_notetaker_enabled, ...many *_path}`. `[]` for a stage without interviews (Offer). `id` is null until the interview is scheduled. Verified 2026-11-30 on one stage: `view_interview_kit_path` is `/guides/<interview_kit_id>/people/<person>?application_id=<app>` and `new_scorecard_path` is the same with `#scorecard`, so the guide id in the web URL is the kit id, and `application interviews` builds `scorecard_url` from it. `scorecard_view_path` (`/scorecards/<id>`) and `scorecard_edit_path` (`/scorecards/<id>/edit`) appear on an interviewer once a scorecard exists. An interview read `AWAITING_FEEDBACK` before its scorecard was submitted and `COMPLETE` after. A `SKIPPED` interview had `interviewers: []`.
  - `GET P/scorecards` -> `{scorecards:[{id, notes (html), private_notes|null, public_notes|null, interview_name, interviewer_name, scorecard_questions:[], candidate_rating_id, overall_recommendation (yes|...), candidate_attributes:[], updated_at (iso), edited, transferred, can_edit, can_destroy, view_path, edit_path, destroy_path}], awaiting_feedback:[], candidate_attributes:{all:[], by_interviewer:[], by_stage:[]}}`. `scorecard_questions` and `candidate_attributes` element shapes are unverified (empty live). No interviewer id anywhere in the entry, and `GET /scorecards/<id>` (`view_path`, JSON `{candidate, interview, interview_kit, job_details, scorecard, user}`) has no author id either (2026-10-16); the only scorecard-to-user join is `interviewers[].user_id` and `interviewers[].scorecard.id` on the per-stage interviews endpoint, which is what `application scorecards` uses for `interviewer_id`.
  - `GET P/interviews` -> `{interviews:[{label, value (stage id), items:[{label, value (kit path)}], disabled}]}` (kit options, not scheduled interviews; unused).
  - `GET P/activity_feed` -> `{activity_feed:[{id, type (activity|email|interview|note), activity_path (/notes/<id> or /scorecards/<id>), author, subject|null, body (html), raw_body|null, created_at (iso), visibility (admin_only_visible|publicly_visible), email_from|null, email_to|null, email_cc ("" when none), interview:{scorecard_path, step_name, overall_rating, attributes, questions, ...}|null, touchpoint, can_edit, can_delete}], has_more (bool)}`. 11 entries and `has_more: false` on the captured application; no page or cursor parameter is known, so feed pagination is unverified.
  - `GET P/notes` -> array of `{id, body, ...}` (deferred).
- `GET /candidate_profiles/<person>/header?application_id=<app>` -> `{statusLabels:{isPrivate, source:{referral, internal, agency, display, display_url}}, tags:[{label, value}], isFollowed, jobId, allJobsPath, currentJobPath (/sdash/<job>), offices:[{label, value}], department:{label, value}, currentJobName|null, candidatePronouns|null, emails:[{id, email_address, email_type:{value, label}}], phoneNumbers:[{id, phone_number, phone_type:{value, label}}], timezone|null, resume:{id, downloadUrl, previewUrl, extension, display_name, file_name, ...}|null, hasOutstandingOffers, ...paths}`. `resume.downloadUrl`/`previewUrl` are attachment links: only `resume != null` is emitted.

Documents (2026-10-14)

- `GET /candidate_profiles/<app>/documents` (JSON, XHR headers; keyed by application id, not person id) -> array of `{id, downloadUrl, previewUrl (/attachment_previews/<id>?width=800), extension, display_name, file_name, type, set_tht, virus_status, visibility, pdf_preview, adobeAgreementId, stage_name, fromMyGreenhouseProfile}`. `[]` for no documents, 404 for an unknown application. `type` seen: `resume`, `cover_letter`, `other`; `extension` seen: `pdf`, `docx`, `txt`; `virus_status` seen: `no_virus_detected`. The same array is `documents` in the `CandidateProfileRedesign.CandidateProfile` props on `/people/<person>?application_id=<app>`, whose `paths.documentsPath` names the endpoint. Header `resume` is the entry with `type == resume`.
- `downloadUrl` is a presigned S3 URL (`grnhse-use1-prod-s6-ghr.s3.amazonaws.com/person_attachments/data/...`, `X-Amz-Expires=3600`, `response-content-disposition` carrying the file name). A plain GET without any cookie answers 200. The route template `Routes.Person.person_attachment_path_template` (`/applications/<app>/attachments/<id>`) answers 403 to a GET and is not a download path. Of 70 applications on job 4563558006, 5 had a cover letter and 6 had no documents.

Duplicates (2026-10-15)

- `GET /people/<person>/applications/<app>/redesign/alerts` (JSON, XHR headers) -> `{alerts:{dwellTime:[{name, profilePath (/people/<person>?application=<app>), stageName, dwellTime}], duplicate:{same_email, same_name, same_phone, same_linkedin, additional_message}|null}}`. `duplicate` is Greenhouse's "possible duplicate" signal for the person; `additional_message` is prose naming the people. The `/applications/review/app_review/<app>/redesign/alerts` form answers the HTML 404 page. Verified on a known pair (persons `49506294006` and `50838099006`, both on job `4551308006`): both answered `same_phone: true` only, even though the names match too. All three applications of a single person with several applications answered `duplicate: null`, so the alert is cross-person only.
- `GET /people/<person>/applications/<app>/redesign/merge_modal` -> `{potentialPrimaryPerson:{label, value}, secondaryPerson:{label, value}, duplicatePersonOptionsPath (/people/<person>/redesign/merge_search_results), cardDetailsPath (/people/redesign/duplicate_card_details)}`. `value` is a person id; on both sides of the pair the asked-about person was `secondaryPerson` and the counterpart `potentialPrimaryPerson`. `label` is the name. `merge_search_results` is a name search returning `{results:[{label, value}]}` (35 entries live), not a duplicate list. Merging needs Site Admin (`canMerge: false` for Tammer); the CLI only reads.
- `GET /applications/review/app_review/<app>/history` answered `allApplicationsCount: 1` with empty `activeApplications` and `previousApplications` for both applications of that pair, so it does not reach across person records.
- A private candidate appears in the candidate table but every profile endpoint under `/people/<person>/applications/<app>/redesign/` and `/candidate_profiles/<person>/header` answers 403, as does the `/applications/<app>` resolver (one such application on job `4563558006`, 2026-10-15).
- Live cost of `candidate duplicates` on 18 open jobs, 2026-10-15: default 25 requests, 21 s, 6 `same_person` rows; `--cross-person` 323 requests (266 alerts, 32 merge modals), 75 s, 31 pairs plus 1 forbidden row; `--status all` 220 requests (179 rejected pages), 241 s, 596 rows.

Tracking links (2026-11-04, verified live with the session cookie)

- `GET /plans/<job>/jobapp` (HTML, Job Setup > Job Posts) -> `table#job_applications`, one `tr.job-application live|… external|internal` per post. `td.name-column span.job-application-title` (internal posts append `span.job-tag` "Internal"), `span.job-application__offices` "(City, ST / City, ST)", `td.primary-column input[name=primary_post][value=<post>]` (`checked` on the primary), `td.first-published-column` `MM/DD/YYYY`, `td.board-column a[href=/jobboard/<board>]` with the board name, and on external posts `a.js-tracking-link-icon[modal_path="/sourcing/tracking_links/new?greenhouse_job_application_id=<post>"]`. React islands per row: `JobApplicationToggle` `{id, canToggle, live, togglePath, hasJobAd, liveStatusId, draftStatusId, campaignsPath, featured}`, `LinkedinAcStatus` (LinkedIn listing state), `LinkIcon`/`PreviewIcon` (icons only). Two posts per job on the two jobs read: external primary on the company board (`4002165006`) and internal (`4002166006`).
- `GET /sourcing/tracking_links/new?greenhouse_job_application_id=<post>` (HTML fragment; an unknown post answers the generic HTML error page with status 500, verified with three unknown ids 2026-11-04, and the CLI maps 500 and 404 alike to `job_post_not_found`; an internal post answers the form too) -> `form#create_tracking_link_form[action=/sourcing/tracking_links][method=post]` with hidden `utf8`, `authenticity_token`, `greenhouse_job_application_id`, hidden `user_id` (select2, `data-url=/people/user_options.json?type=mapped_url`), and `select#tracking_link_source_id[name=source_id]` holding every tenant source as `<optgroup label>`/`<option value=<id>>` (410 options, 9 groups, names repeat across groups). The `?hiring_plan_id=<job>` variant (linked from `/plans/<job>/sourcing` "Create Tracking Link") replaces the hidden post id with a `<select name=greenhouse_job_application_id>` of the job's posts.
- `GET /people/user_options.json?type=mapped_url[&term=<text>]` -> `{results:[{text, id}]}`, every user who has signed in, with `{"text":"No one","id":0}` first. Names in the response; never trace a `term`.
- `POST /sourcing/tracking_links` form-encoded `greenhouse_job_application_id`, `user_id` (empty for nobody), `source_id`, with CSRF and XHR headers -> `200 {"status":"success","url":"https://grnh.se/<token>"}`. Idempotent per `(post, user_id, source_id)`: three identical posts returned one token; a different `user_id` or `source_id` returned a new token; an empty `source_id` is accepted (the UI forbids it). Unknown post or source -> `404 {"status":"error"}`. `https://grnh.se/<token>` 301s (no cookie) to the public post URL with `&gh_src=<token>`; an unknown token is 404.
- No list exists in the web app: `/sourcing/tracking_links`, `/tracking_links`, `/mapped_urls`, `/plans/<job>/tracking_links`, `/plans/<job>/sourcing/tracking_links`, `/jobboard/<board>/tracking_links` all 404; the job's Sourcing pages (`/plans/<job>/sourcing`, `/sourcing/stats`, `/sourcing/agencies`, `/sourcing/company_marketing`, `/sourcing/referrals`, `/social_media`, `/sourcing/jobboards/campaigns`) show per-source candidate counts and the create button only. Harvest v3 `GET /v3/tracking_links` (scope `harvest:tracking_links:list`, filters `job_post_ids`, `token`, ...) is the only list; `/configure/dev_center` is 403 for Tammer.

Interview scorecard form (2026-11-30, GETs verified live on one application, the POST from the bundle and not verified live)

- `GET /guides/<interview_kit_id>/people/<person>?application_id=<app>` (HTML) -> props of `InterviewKitsShow.InterviewKitPage`: `scorecard:{submitPath, isDraft, editMode, edited, interviewerId, interviewerName, interviewedAt, candidateRatingId, notes, privateNotes, publicNotes, canViewPrivateNotes, scorecardQuestionAnswers:[], candidateAttributesByType:[{name, attributes:[{id, name, candidate_attribute_rating_id, note, hiring_plan_candidate_attribute_id, focus, prompt_note, require_note}]}]}`, `ratings:{strong_no:1, no:2, neutral:5, yes:3, strong_yes:4, no_decision:null}`, `actionMenu:{canCreateScorecard, canDeleteScorecard, editScorecardUrl, newScorecardUrl, destroyScorecardUrl}`, `lastAutosave`, `closeButtonUrl`, `currentUser.id`. `submitPath` on a new form is `/guides/<kit>/people/<person>/scorecards?application_id=<app>`. Attribute `id` is null on a new form and numeric once a scorecard exists. The job read had one attribute type with 5 attributes, none with `require_note`, and no questions, so the `scorecardQuestionAnswers[]` element shape is unverified.
- The same props carry the candidate's phone, email, address, and attachment URLs under `sidebar`. `scorecard submit` decodes `scorecard`, `ratings`, `currentUser`, and `lastAutosave` into typed structs and nothing else. Never decode this page into a map or `any`.
- `GET /scorecards/<id>/edit` (an interviewer's `scorecard_edit_path`) answers the same component with `editMode: true`, the stored `candidateRatingId`, and `submitPath: /scorecards/<id>`. On a submitted scorecard it read `isDraft: true` with a `lastAutosave` 10 seconds after `submitted_at`, and `actionMenu.editScorecardUrl` named a different scorecard id. Whether an autosave made a second draft record is unknown.
- `POST <submitPath>`, from the bundle (`3009-456cd83898ef526f.js`, `HT.post`, the shared axios helper), not verified live: JSON `{draft: "false", scorecard: {interviewer_id, interviewed_at (YYYY-MM-DD), notes, notes_with_tags, private_notes, private_notes_with_tags, public_notes, public_notes_with_tags, candidate_rating_id, scorecard_question_answers_attributes: {<index>: {id, scorecard_question_id, answer, answer_with_tags, boolean_value, scorecard_question_option_ids}}, scorecard_candidate_attributes_attributes: {<id or hiring_plan_candidate_attribute_id>: {id, hiring_plan_candidate_attribute_id, candidate_attribute_rating_id, note}}}}` with `X-CSRF-Token`. Autosave is the same request with `draft: "true"`. The form sends every attribute, rated or not, and leaves out questions of `answerType: "instruction"`. A 2xx whose body has `status: "error"` is a failure. Success carries `goto`. The UI puts a submit without `candidate_rating_id` behind a confirm modal.
- Before the browser submit the `application interviews` row read `status: AWAITING_FEEDBACK`, `needs_scorecard: true`, `scorecard_id: null`. After, `COMPLETE`, `needs_scorecard: false`, and the scorecard on `P/scorecards` with the submitted rating. `scorecard submit` reads its outcome from the same two places.

Deferred but verified: `GET /dashboards/widgets/tasks` (array of `{id, label, count, url}`), `/dashboards/widgets/my_interviews` (`{meta:{count}, interviews:[...]}`), `/dashboards/widgets/approvals`; `GET /people/user_options` (`{results:[{text, id}]}`, every user), `/tags`, `/people/source_options`, `/tags/hiring_team/<app>`, `/people/hiring_team_email_options?application_id=<app>`.

## Shell gotchas seen here

In zsh, `GID` and `path` are special variables, and a bare `=====` separator is an `=cmd` expansion that fails with "not found". Use other names and quote separators. BSD `sed` has no `\b`.

## This repo is private, but it is not a dumping ground

Private means real Greenhouse identifiers (job ids, stage ids, application ids, Tammer's user id) may appear in tests, docs, and `todo/` when live verification needs them. It does not mean:

- Credentials. Session cookies and tokens never land in the tree. Secrets live in 1Password and reach the shell via envsec (the `secrets` skill).
- Candidate data. Names, emails, phone numbers, resumes, scorecard text, notes, and activity bodies are personnel data. They stay out of tests, fixtures, docs, commit bodies, and this file. Fixtures use synthetic people (Alice Adams, Bob Brown, Carol Chen, Example Corp, `@example.com`) and are hand-written, never sanitized captures. Record shapes and counts from live runs, never the words.
- Resume and attachment URLs. `data_url`, `preview_path`, `/person_attachments/...` grant access to files; they never appear in output, traces, fixtures, or docs.
- Query strings in traces. `--trace` logs the request path including its query string, so no endpoint may ever carry a name, email, or other personnel value in a query parameter. Numeric ids and stage names are fine. If one is unavoidable, strip it in the tracer first.

Grep before committing when a live run fed the change: `git grep -niE '_session_id=|cookie:|person_attachments|@coreweave\.com'` should only match code paths and docs, never values.

## Design constraint: read-only except the write commands in SPEC.md

The CLI is read-only except for the commands SPEC.md lists under "Write commands", each backed by a Decisions entry. Today that is `review feedback` (quick rating with notes via `submit_scorecard_feedback_path`), `tracking-link create` (the modal's form POST), and `scorecard submit` (an interview scorecard's rating and notes via the guide page's `submitPath`). No advancing, rejecting, skipping, notes, tags, or following. A new write endpoint is a `SPEC.md` decision first, not a flag added in passing, and it follows the `review feedback` pattern: preflight GET, CSRF via `api.Client.PostJSON`, idempotency check before each retry, `write_outcome_unknown` when the result cannot be established. `scorecard submit` is the named exception to the retry part: its POST is a create, so it goes through `api.Client.PostJSONOnce` exactly once and the outcome is read with GETs. Never give a create endpoint a retry loop. Tests never POST to the live tenant; the fake in `cmd/testhelpers_test.go` records method, headers, and body.

## Output and error contract

Identical to the siblings. Full detail in `SPEC.md`.

- Data rows: JSONL to stdout, one JSON object per line, `snake_case` fields.
- Every command ends with a `_meta` trailer, always present: `{"_meta":{"has_more":false}}`. List commands carry `next_cursor`; bulk commands carry `error_count`.
- Info/bulk commands echo an `input` field per row; recoverable per-item errors appear inline on stdout and bump `_meta.error_count`.
- Fatal errors go to stderr as a single JSON object with `error` (stable snake_case code), `detail`, `hint` (a concrete recovery command), and where relevant `input` and `endpoint`.
- Timestamps: `*_ts` and `*_at` fields gain an `*_iso` sibling when the value is an epoch number.
- HTML bodies are emitted as `body` with a `body_text` sibling.
- A trailer carrying an `error` field means the output above it is incomplete. A rate limit, auth failure, or parse failure must never read as "no results".

### Exit codes

- `0` success
- `1` general error, including partial failure in a bulk command, `forbidden`, and `parse_error`
- `2` authentication error
- `3` rate limited after exhausting retries
- `4` network error

## Workflow

Work is driven by `SPEC.md`. Every change - feature, bug fix, perf fix, refactor - follows the same workflow. No shortcuts for "small" fixes:

1. Read `SPEC.md` for the relevant command/feature.
2. Create a feature branch off main (or work directly on main for hot fixes - still follow every other step).
3. Red-green-refactor: write failing tests first, then implement, then clean up.
4. Run `mise run check` (test + lint + build) after every change. It must pass before committing. Gate on its exit code directly; piping it through `grep` masks a nonzero exit.
5. Keep commits small and conventional. Commit type drives releases - see "Release versioning".
6. MANDATORY code review before push (code changes only; skip when every modified file is Markdown or plain-text documentation): spawn a `feature-dev:code-reviewer` sub-agent on the pending changes (`git diff main...HEAD` for a branch, or the commits about to push for direct-to-main work). Tell the reviewer to scrutinize tests: tests that don't test what they claim, useless tests, missing coverage, and any candidate data in fixtures. Address every important or critical finding, then re-run the reviewer to confirm the fixes are clean. Never push code without a clean review pass.
7. Merge to main and push. The pre-push hook runs `mise run check`; never bypass with `--no-verify`.
8. Not done until installed and verified locally. After a release-cutting push, wait for the tag, install the real artifact (see "Distribution"), confirm `greenhouse version` is the version just cut, and exercise the new behavior with the installed binary against the live tenant. Skill changes ship via `skills add tammersaleh/greenhouse-cli --skill greenhouse-cli -g -y`; the installed copy and the lock file live in `~/.agents/skills/greenhouse-cli` and `~/.agents/.skill-lock.json` (a plain directory, not a git repo; verified 2026-10-09), same as lattice-cli. Nothing in the public dotfiles may name this repo except the Brewfile `go` entry.
9. Retrospective: update this file with anything learned that would help a future session. Endpoint shape discoveries go in "Greenhouse API notes"; re-login dates go in the brain plan.
10. Move on to the next feature.

Never ask permission to run this workflow. Committing, pushing to main, and waiting out the release are the documented process, not a decision point.

### One sub-agent per feature

Agents that run at the same time must not share this checkout. Give each concurrent agent its own `git worktree add` under the scratchpad directory; two agents on one working tree switch branches under each other and end up committing onto each other's branches (happened 2026-10-09).

Run each feature in its own sub-agent (`fork` when it needs the current conversation, otherwise `general-purpose`) to keep test output, diffs, and review transcripts out of the main thread's context. The sub-agent does steps 1 through 7 end to end. The main thread keeps the brain plan current, reads the agent's report, does step 8 (install and verify) and step 9 (retrospective), then starts the next feature's agent. Give the agent the SPEC.md section, the plan file path, and the sibling-repo pointers up front so it starts cold without re-discovery.

## Bug reports and todos

`bugs/` and `todo/` are ignored scratch space holding work orders, not artifacts. Delete the file when the work lands - findings belong in this file, SPEC.md, and the commit body. `todo/README.md` describes the house style.

- `bugs/` - something is broken now. Verify, fix, delete.
- `todo/` - work deferred out of the current change.

## Release versioning

Releases are automated via release-please + GoReleaser. `release.yml` runs `verify` (the steps in `ci.yml` plus govulncheck) on every push to main except the release commit itself. Release-please runs only after `verify` passes. A version-bumping commit opens a release PR that merges at once. The merge push cuts a tag and GitHub Release, and GoReleaser builds binaries. Nobody runs `git tag` by hand and nobody clicks Merge on the release PR.

Commit type is the release trigger, not a style choice:

- `feat:` minor bump. New commands, flags, outputs, API surface.
- `fix:` patch bump. Behavior that was promised but broken.
- `feat!:` / `BREAKING CHANGE:` footer. Anything that breaks a caller: removed or renamed flags, changed output shape, exit codes, behavior.
- `chore:`, `docs:`, `test:`, `refactor:`, `perf:`, `style:`, `ci:` - no release.

The config has no `bump-minor-pre-major`, so the 2026-10-09 `fix!:` cut 1.0.0 straight from 0.4.0. The CLI is now 1.x: a `!` commit bumps the major, so removing or renaming an output field is a 2.0.0 decision, not a casual cleanup.

Rules: one type per commit (split mixed intent); never downgrade a type to avoid a release or upgrade one to force it; imperative subject under ~70 chars. The version number is never a reason to ask.

The `RELEASE_PAT` repository secret opens and merges the release PR. It is a fine-grained PAT covering the six CLI repos with contents and pull requests write, and nothing else. It must be set on this repo before the first release. The sibling repos with a Homebrew cask also carry `HOMEBREW_TAP_TOKEN` (tap repo only) for the cask push. This repo publishes no cask and needs no tap token. Copy `RELEASE_PAT` from the "Github Release Automation Token" item in the personal 1Password vault (`op item get` needs `--account my.1password.com`; check the value's length before piping into `gh secret set`, which accepts empty stdin silently). The manifest starts at `0.1.0`; the first `feat:` cuts `0.2.0`.

## Distribution

Install and upgrade with `go install`; the Brewfile carries it as a Go tool (`go 'github.com/tammersaleh/greenhouse-cli/v2/cmd/greenhouse'` in `~/dotfiles/public/packages/Brewfile`, read that directory's README before editing), so `~/packages/go` installs and upgrades it. The module is private, so `GOPRIVATE=github.com/tammersaleh/greenhouse-cli` must be set once with `go env -w`; git then clones over HTTPS through the gh credential helper. The binary lands in `$(go env GOBIN)`. `greenhouse version` reports the module version from the build info because `go install` sets no ldflag.

```bash
go env -w GOPRIVATE=github.com/tammersaleh/greenhouse-cli   # once
go install github.com/tammersaleh/greenhouse-cli/v2/cmd/greenhouse@latest
```

No Homebrew formula or cask: a private repo cannot be fetched from the public tap (see lattice-cli's CLAUDE.md for the failed attempt). `.goreleaser.yml` keeps building tarballs for the GitHub Release but has no `homebrew_casks` block. Never add one.

The module path carries `/v2` since 2.0.1: Go refuses `go install ...@v2.0.0` for a module whose path lacks the major suffix ("module path must match major version"), so the 2.0.0 tag is not installable and 2.0.1 renamed the module. A future `feat!:` that cuts 3.0.0 needs the same rename to `/v3` in the same commit (go.mod, every import, the goreleaser ldflag, README, this file, and the Brewfile entry), or the release ships uninstallable.

"Installed and verified" in the Workflow means `go install` of the tag just cut, then `greenhouse version` matching it.

## Autonomy

Work through features independently. Never stop to ask "should I continue?" - the answer is always yes. After a status summary, keep working. Escalate only when a design decision is not covered by `SPEC.md`, or something feels wrong (scope creep, a Greenhouse endpoint that disappeared, a write operation creeping in).

Neither exception covers releases. Commit type, version bump, pushing to main, and cutting a release are workflow, never questions.

## Testing

Tests live next to the code they test (`foo_test.go`). Table-driven tests. Mock Greenhouse with `httptest.Server`; tests set `--api-url` and the credential via env vars so no test touches the network. Test helpers isolate the environment (clear any `GREENHOUSE_*` vars that could leak from the developer's shell) before setting the scenario's own values.

HTML fixtures live in `internal/greenhouse/testdata/` and are hand-written minimal fragments with synthetic people. Each parser needs fixtures for: the happy path, attribute reordering and unrelated surrounding markup, escaped quotes/ampersands/Unicode inside `data-react-props` (including `&amp;lt;` to prove single decoding), a legitimately empty table, and missing expected markup producing `parse_error`.

golangci-lint is v2. `errcheck` is disabled for `_test.go` only (`.golangci.yml`). gopls "modernize" hints are not part of the gate; don't chase them.

## Git

Personal project. Commit on a branch or directly on main, merge, push. Don't open pull requests; `gh pr create` is not part of any flow here. The only PRs are release-please's and Dependabot's.

Dependabot opens monthly grouped PRs for `gomod` and `github-actions`, and `pr.yml` merges them once tests pass. A merged bump cuts no release by itself. It ships with the next pushed release. Major versions are ignored, so bump those by hand.

Three workflow files: `ci.yml` holds the test steps and is reusable only, `pr.yml` calls it for pull requests and merges Dependabot PRs, `release.yml` calls it as `verify` for pushes to main. Jobs in `ci.yml` must stay at `contents: read`. A called workflow cannot request more than its caller grants.

The SSH remote key is fingerprint-gated, so a non-interactive `git push origin` over SSH fails. Push over HTTPS with the gh credential helper (`gh auth setup-git` once, then `git push https://github.com/tammersaleh/greenhouse-cli.git main:main`). Exception: changes under `.github/workflows/` need a token with the `workflow` scope; push those over SSH with the fingerprint. Because release-please's merge advances remote main, fetch and rebase over HTTPS before each subsequent push:

```bash
git fetch https://github.com/tammersaleh/greenhouse-cli.git main && git rebase FETCH_HEAD
```

## Toolchain

Run Go through mise: `mise run ...` or `GOTOOLCHAIN=local mise exec -- go ...`. A bare `go` in the shell may be a different version than `mise.toml` pins (1.27) and downloads a toolchain to satisfy `go.mod`. Check `go.mod` before committing.

## Sandbox

GPG-signed commits and `mise run` commands require `dangerouslyDisableSandbox: true` (Go build cache and GPG keyring access).

## Project structure

```
cmd/
  root.go        # CLI struct, global flags, Context (--timeout, --trace), credentials resolution, newClient, ClassifyError
  errors.go      # recoverable output.Error constructors
  auth.go        # auth login|logout|status; validate() = GET /dashboard + greenhouse.UserID
  version.go
  greenhouse/    # main
  info.go        # runInfo: the info-command loop (ids as args, inline errors, error_count, fatal trailer, has_more)
  job.go         # job list|pipeline|tasks; runJobInfo wraps runInfo with job_not_found
  paginate.go    # streamPages for page-numbered lists, parseCursor
  candidate.go   # candidate list (HTML table pages, has_more from links); jobNotFoundOr maps 404 on job-scoped endpoints
  review.go      # review list: pipeline_tasks reviewableStages -> reviewPath -> ApplicationReview.Wrapper props
  application.go # application get|scorecards|stages|interviews|activity; resolveApplication reads the 302 Location
  scorecard.go   # scorecard submit: local input, interview lookup, guide page checks, re-read, one POST (PostJSONOnce), outcome read with GETs
  application_documents.go # application documents: list, --type filter, --out download (temp file, rename, virus gate, inline error rows)
internal/
  output/        # Printer (JSONL, --fields, epoch enrichment), Meta, Error (copied from lattice-cli)
  api/           # Client (Get/GetJSON/GetHTML, ModeJSON|ModeHTML, PostJSON with a retry hook, PostForm, PostJSONOnce for creates), typed errors + ClassifyError, tracer; download.go (cookie-less second http.Client, no redirects, its own retry set, query-free trace)
  auth/          # credentials.json, GREENHOUSE_COOKIE override, ChromeSessions (every profile, caller validates)
  greenhouse/    # metadata.go (JSMetadata, UserID, ParseError), status_ids.go, endpoints.go, types.go, rows.go, testdata/
                 # react_props.go (ReactProps), candidate_table.go (ParseCandidateTable, HasPageAfter)
                 # application.go (resolver parser, detail types, application rows), text.go (BodyText, StripPaths, HumanDateISO)
                 # scorecard_submit.go (InterviewKitPage: the four decoded keys, refusal checks, request body, row)
skills/greenhouse-cli/SKILL.md
```

`api.Client.Get` returns a 2xx or a non-sign-in 3xx (the application resolver reads `Location` from one) and turns everything else into a typed error. Commands map `api.NotFoundError` to their own `*_not_found` code; `cmd.CLI.ClassifyError` is the fallback and also maps `greenhouse.ParseError`.

Tests: `cmd/testhelpers_test.go` holds `fakeGreenhouse`, an httptest server dispatching on path. `isolate(t)` clears `GREENHOUSE_*` and redirects `HOME`/`XDG_CONFIG_HOME` to a temp dir so the real credentials file is never touched; `run(t, f, stdin, argv...)` parses argv with Kong and sets instant retries. The fake's `/dashboard` handler answers the js-metadata page for a session in `f.sessions` and the Devise redirect otherwise. Add a handler per endpoint with `f.handle(path, h)`.
