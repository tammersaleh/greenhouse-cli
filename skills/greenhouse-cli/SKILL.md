---
name: greenhouse-cli
description: "Read the Greenhouse hiring pipeline: jobs, per-stage counts, candidates per stage, the HM review queue, and application detail (scorecards, interviews, activity). Load this BEFORE running any `greenhouse` command - the CLI has its own grammar (`greenhouse job pipeline <job>`, `greenhouse candidate list --job <id>`), not Greenhouse URL paths."
argument-hint: ""
allowed-tools:
  - Bash(greenhouse *)
---

# Greenhouse CLI

Read-only CLI over Greenhouse's internal web-app API, authenticated with
Tammer's Chrome session. JSONL output: one JSON object per line, then a
`_meta` trailer, always present: `{"_meta":{"has_more":false}}`. A trailer
carrying an `error` field means the rows above it are incomplete. Fatal
errors are one JSON object on stderr with `error`, `detail`, and `hint`.

Requires the `greenhouse` binary on PATH and a stored session. On
`error: not_authed` (exit 2), tell the user to sign in to Greenhouse in
Chrome and run `greenhouse auth login --chrome` in their own terminal; it
prompts for the macOS keychain and must not be run by an agent.

## Commands

Only `auth` and `version` are implemented so far. The target surface is in
`SPEC.md`; this file fills in as commands land.

### auth

```bash
greenhouse auth status    # validates the stored session over the network
greenhouse auth logout
```

`auth status` prints `{user_id, auth_method, saved_at, path, source}` and
exits 2 with `not_authed` when the session is dead or nothing is stored.
`auth login` is for the user to run themselves (see above); never run
`--chrome` from an agent.

Global flags: `--fields a,b,c` projects rows (a missing field comes back as
`null`); `--quiet`; `--timeout 2m`; `--trace` writes per-request diagnostics
to stderr.
