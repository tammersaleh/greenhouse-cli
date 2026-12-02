# Changelog

## [2.4.1](https://github.com/tammersaleh/greenhouse-cli/compare/v2.4.0...v2.4.1) (2026-12-02)


### Bug Fixes

* **deps:** bump the gomod group with 2 updates ([#27](https://github.com/tammersaleh/greenhouse-cli/issues/27)) ([131c98d](https://github.com/tammersaleh/greenhouse-cli/commit/131c98d5370b08cbe76bb76dc7a92e3bd9a38f4b))

## [2.4.0](https://github.com/tammersaleh/greenhouse-cli/compare/v2.3.0...v2.4.0) (2026-12-01)


### Features

* add PostJSONOnce for writes that must not be replayed ([5a9120d](https://github.com/tammersaleh/greenhouse-cli/commit/5a9120dbc2682b3d7af75df616dcad0a9526a5ae))
* add scorecard submit ([235367a](https://github.com/tammersaleh/greenhouse-cli/commit/235367a97787c762053209c96fb009cd386cdc7b))


### Bug Fixes

* never hint a rerun after a sent scorecard POST ([c4835c3](https://github.com/tammersaleh/greenhouse-cli/commit/c4835c3842b650b0ad8f0959ab63a76c4c8622c9))
* report an ambiguous scorecard POST failure as write_outcome_unknown ([1b2b39c](https://github.com/tammersaleh/greenhouse-cli/commit/1b2b39c0b64f9f38df403077d8bbdebe470b9733))

## [2.3.0](https://github.com/tammersaleh/greenhouse-cli/compare/v2.2.3...v2.3.0) (2026-12-01)


### Features

* add scorecard_url and interview_kit_id to application interviews rows ([7999ca1](https://github.com/tammersaleh/greenhouse-cli/commit/7999ca1f0b53259cf98baf978073a7ac9e82931f))

## [2.2.3](https://github.com/tammersaleh/greenhouse-cli/compare/v2.2.2...v2.2.3) (2026-11-28)


### Bug Fixes

* **deps:** bump the gomod group with 2 updates ([#21](https://github.com/tammersaleh/greenhouse-cli/issues/21)) ([1a885b7](https://github.com/tammersaleh/greenhouse-cli/commit/1a885b7cb5fd9a9551b146f489d7b5344b665595))

## [2.2.2](https://github.com/tammersaleh/greenhouse-cli/compare/v2.2.1...v2.2.2) (2026-11-24)


### Bug Fixes

* build with Go 1.27 ([9eeab0e](https://github.com/tammersaleh/greenhouse-cli/commit/9eeab0e17df5c810617fab63f08abc52de3c9dfb))

## [2.2.1](https://github.com/tammersaleh/greenhouse-cli/compare/v2.2.0...v2.2.1) (2026-11-04)


### Bug Fixes

* unknown job post is job_post_not_found, the modal answers 500 ([49e128b](https://github.com/tammersaleh/greenhouse-cli/commit/49e128b1de71bbdc2f70c8f5f623098a5e4cb6f6))

## [2.2.0](https://github.com/tammersaleh/greenhouse-cli/compare/v2.1.0...v2.2.0) (2026-11-04)


### Features

* job posts lists a job's job posts with their ids ([fb67500](https://github.com/tammersaleh/greenhouse-cli/commit/fb675008ba4058b4447944fb4fbb8cd8ab5c1f6b))
* tracking-link create mints a job post's short tracking link ([0fd25a3](https://github.com/tammersaleh/greenhouse-cli/commit/0fd25a3b90dbc970663fed47b2aaf9d5833e2060))
* tracking-link sources lists a job post's tracking link sources ([4b48e68](https://github.com/tammersaleh/greenhouse-cli/commit/4b48e6851905dc26b4fbf3e796726338e8028226))


### Bug Fixes

* tracking-link create keeps server status text out of detail ([39bacbd](https://github.com/tammersaleh/greenhouse-cli/commit/39bacbd240f422560dc4617feba9859adf4df53e))
* tracking-link create never echoes a rejected server url ([34f72da](https://github.com/tammersaleh/greenhouse-cli/commit/34f72da741c02808d1fce00a0e72cb8704ad4457))

## [2.1.0](https://github.com/tammersaleh/greenhouse-cli/compare/v2.0.2...v2.1.0) (2026-10-16)


### Features

* application scorecards rows carry interviewer_id and is_mine ([b05d03a](https://github.com/tammersaleh/greenhouse-cli/commit/b05d03aa2369005f001c73bb9616d9dec90b9d44))
* auth status reports user_name and email ([3525dd9](https://github.com/tammersaleh/greenhouse-cli/commit/3525dd94abca63c64b2ab8c254c0d04d9f0b13b5))


### Bug Fixes

* parse video_conferencing_provider as an object ([d054549](https://github.com/tammersaleh/greenhouse-cli/commit/d0545498b12229a9d4efcbf8759de4b1293231b6))

## [2.0.2](https://github.com/tammersaleh/greenhouse-cli/compare/v2.0.1...v2.0.2) (2026-10-15)


### Bug Fixes

* retry a 2xx whose body is Retry later and exhaust to rate_limited ([20c744b](https://github.com/tammersaleh/greenhouse-cli/commit/20c744b6da2298bc66dbc7096ee574c79b35f3ce))

## [2.0.1](https://github.com/tammersaleh/greenhouse-cli/compare/v2.0.0...v2.0.1) (2026-10-15)


### Bug Fixes

* move the module path to /v2 so go install resolves 2.x ([026475f](https://github.com/tammersaleh/greenhouse-cli/commit/026475f99f1e3b3c86455ba3035d23f3646233f1))

## [2.0.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.6.0...v2.0.0) (2026-10-15)


### ⚠ BREAKING CHANGES

* `review feedback` emits `rating: "strong_no"` where 1.x emitted `rating: "definitely_not"`.

### Features

* emit strong_no from review feedback and accept definitely_not as alias ([695e7b6](https://github.com/tammersaleh/greenhouse-cli/commit/695e7b68e89136c0e00b984b586587b559aab959))

## [1.6.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.5.0...v1.6.0) (2026-10-15)


### Features

* emit questions on application get rows ([98ea4b3](https://github.com/tammersaleh/greenhouse-cli/commit/98ea4b34e9ebaa9c4f17456cebb8950e4a39506f))

## [1.5.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.4.1...v1.5.0) (2026-10-15)


### Features

* add candidate duplicates ([670da78](https://github.com/tammersaleh/greenhouse-cli/commit/670da78b6e0f11259f74e6c758f6afb91604ae34))
* inline forbidden and not_found rows in candidate duplicates --cross-person ([3c866d6](https://github.com/tammersaleh/greenhouse-cli/commit/3c866d6e3c53eda0ef901b63e7fe6e04a7b7a962))

## [1.4.1](https://github.com/tammersaleh/greenhouse-cli/compare/v1.4.0...v1.4.1) (2026-10-15)


### Bug Fixes

* parse candidate lists with prospects and linkless rows ([7530ce5](https://github.com/tammersaleh/greenhouse-cli/commit/7530ce555738470de910d65b3ee31f421164c3cc))
* pin candidate list prospect marker and linkless name ([6c85c0d](https://github.com/tammersaleh/greenhouse-cli/commit/6c85c0d16bab07d2f6c793e819b2cf53c471a345))

## [1.4.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.3.0...v1.4.0) (2026-10-14)


### Features

* emit url on job, candidate, review, and application rows ([566d10f](https://github.com/tammersaleh/greenhouse-cli/commit/566d10f39f313d8a824519fe9fa10ab92fdee575))

## [1.3.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.2.1...v1.3.0) (2026-10-14)


### Features

* application documents lists and downloads attachments ([6d92324](https://github.com/tammersaleh/greenhouse-cli/commit/6d923247c477acb1fa4a0c87b330fef8a0ac0833))

## [1.2.1](https://github.com/tammersaleh/greenhouse-cli/compare/v1.2.0...v1.2.1) (2026-10-14)


### Bug Fixes

* review feedback reads the live scorecard shape ([8719b06](https://github.com/tammersaleh/greenhouse-cli/commit/8719b06b59ab8da6c8722bf807f8905f42f8f1d1))

## [1.2.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.1.1...v1.2.0) (2026-10-14)


### Features

* **api:** PostJSON with CSRF token, idempotency hook, sanitized detail ([35434a1](https://github.com/tammersaleh/greenhouse-cli/commit/35434a1e1acb2ed4504e67d5096be83ca4b84d9e))
* **greenhouse:** quick-feedback shapes, rating table, FeedbackLanded ([064cd3b](https://github.com/tammersaleh/greenhouse-cli/commit/064cd3b04fd5d8f67cc03a91f5e6c5b0bbc94a13))
* review feedback leaves a quick rating on one application ([016d50a](https://github.com/tammersaleh/greenhouse-cli/commit/016d50a5501147218e8491073eb43f02aa712026))

## [1.1.1](https://github.com/tammersaleh/greenhouse-cli/compare/v1.1.0...v1.1.1) (2026-10-09)


### Bug Fixes

* resolver 500 is application_not_found ([10ec23f](https://github.com/tammersaleh/greenhouse-cli/commit/10ec23f90a82cc670051ed5b44f3451dd184abf2))

## [1.1.0](https://github.com/tammersaleh/greenhouse-cli/compare/v1.0.0...v1.1.0) (2026-10-09)


### Features

* application get, scorecards, stages, interviews, activity ([5175634](https://github.com/tammersaleh/greenhouse-cli/commit/51756343276de559e3be193cb47e21f691884345))
* decode application detail endpoints into rows ([58e4714](https://github.com/tammersaleh/greenhouse-cli/commit/58e47141a4711384ccac17797e4d073ea43bb44e))


### Bug Fixes

* body_text folds whitespace like a renderer, ServerPath keeps escaping ([85c7405](https://github.com/tammersaleh/greenhouse-cli/commit/85c740566e0e19218075cf4bc2495f549b05ccf0))
* body_text keeps line breaks in plain-text and pre bodies ([847b8c1](https://github.com/tammersaleh/greenhouse-cli/commit/847b8c1e335a626660409b73911a872d4f4c1184))

## [1.0.0](https://github.com/tammersaleh/greenhouse-cli/compare/v0.4.0...v1.0.0) (2026-10-09)


### ⚠ BREAKING CHANGES

* candidate list rows no longer carry interview_kit_pending.

### Bug Fixes

* drop interview_kit_pending from candidate list rows ([b8c8b6d](https://github.com/tammersaleh/greenhouse-cli/commit/b8c8b6df70cb5b0419d9b309b1f007e5f5244b8d))
* parse the live candidate list and review props shapes ([dcfaf54](https://github.com/tammersaleh/greenhouse-cli/commit/dcfaf542d3a50db074c935b72fb79fc08aabd575))

## [0.4.0](https://github.com/tammersaleh/greenhouse-cli/compare/v0.3.0...v0.4.0) (2026-10-09)


### Features

* candidate list and review list ([9830a3d](https://github.com/tammersaleh/greenhouse-cli/commit/9830a3d8d8a06281197d6ada593cd4817e1b4ba4))
* **greenhouse:** react props and candidate table parsers ([9475eab](https://github.com/tammersaleh/greenhouse-cli/commit/9475eaba65a296ef0ce0ab0f978acfd3b327f18d))


### Bug Fixes

* parse_error for missing review props and candidate row markup ([270bb3c](https://github.com/tammersaleh/greenhouse-cli/commit/270bb3c9a7b63a919c9e89ecb42c07fa42304963))

## [0.3.0](https://github.com/tammersaleh/greenhouse-cli/compare/v0.2.0...v0.3.0) (2026-10-09)


### Features

* job list, pipeline, and tasks ([cc9e564](https://github.com/tammersaleh/greenhouse-cli/commit/cc9e564fe6af493ab933bdd5b11924436f32484c))

## [0.2.0](https://github.com/tammersaleh/greenhouse-cli/compare/v0.1.0...v0.2.0) (2026-10-09)


### Features

* auth login, status, and logout ([4885142](https://github.com/tammersaleh/greenhouse-cli/commit/4885142ade6f3f0dbf76dcb00a3c2b0bb24603a8))
