# greenhouse-cli

Read-only CLI for Greenhouse Recruiting, built for agents and automation. Pulls what your own Greenhouse login can see as JSONL: jobs, pipeline counts per stage, candidates per stage, the review queue, application detail, scorecards, interviews, activity.

Greenhouse's public API cannot scope a credential to one hiring manager. The CLI speaks the web app's internal endpoints using your browser session cookie instead. Private repository.

## Install

The module is private, so tell Go to skip the proxy once, then install:

```bash
go env -w GOPRIVATE=github.com/tammersaleh/greenhouse-cli
go install github.com/tammersaleh/greenhouse-cli/cmd/greenhouse@latest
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

The session is shared with Chrome and has no client-side expiry. When Greenhouse ends it server-side, commands exit 2 with `not_authed`; sign in again in Chrome and rerun `auth login --chrome`.

## Use

```bash
greenhouse job list
greenhouse job pipeline 4563558006
greenhouse job tasks 4563558006
greenhouse candidate list --job 4563558006 --stage "Hiring Manager Interview"
greenhouse review list --job 4563558006
greenhouse application get 54368141006
greenhouse application scorecards 54368141006
```

Every command prints JSONL rows and a `_meta` trailer. See `skills/greenhouse-cli/SKILL.md` for the row shapes and `SPEC.md` for the contract.

## Development

```bash
mise run setup-hooks   # once: pre-push runs mise run check
mise run check         # test + lint + build
```
