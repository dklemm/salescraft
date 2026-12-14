---
title: 'oasdiff pinned as a go tool next to sqlc; breaking-change check against the commit before the change'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture]         # one or two of the spec's areas, e.g. invoicing
spec: [4.2]                  # the docs/SPEC.md section(s)
tests: [server/internal/httpapi/openapi_test.go, server/scripts/openapi_base_test.go] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/03          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/03: "the gate runs `oasdiff breaking` against `main`'s `api/openapi.yaml` (skipped while
main has none)"; the public API is versioned and changes only compatibly (spec §4.2).

## Decision

- **oasdiff v1.44.0 (Apache-2.0) is a `tool` in `server/tools/go.mod`**, beside sqlc, run as
  `go tool -modfile=tools/go.mod oasdiff`. Adding it raised two dependencies sqlc shares (spf13/pflag
  v1.0.10 → v1.1.0, go.yaml.in/yaml/v3 v3.0.4 → v3.0.6); sqlc still runs and `sqlc diff` passes.
  `make vuln-server` scans it with sqlc.
- **`make lint-api`** (part of `make lint`) compares the base commit's `api/openapi.yaml` with the
  working tree's, by `oasdiff breaking --fail-on ERR`, reading the base's file through bash process
  substitution (no temporary file). It prints a skip line when there is no base or the base has no
  `api/openapi.yaml`.
- **The base is the commit before the change** (`server/scripts/openapi-base.sh`, tested in
  `server/scripts/openapi_base_test.go`), not main's tip: work is committed straight to `main` and CI
  runs on push, where main's tip is the pushed commit itself and the check would compare the file
  with itself (review finding infra#1). In order: `OPENAPI_BASE` when it names a commit (CI passes
  `github.event.before`, the commit a push replaced, on push events only: a pull request's
  `synchronize` event carries `before` too, the PR's previous head, which would compare the PR with
  itself rather than with main (review finding delta1#1); a new branch's all-zero id falls through); off
  main, `git merge-base HEAD main` (the local branch, else `origin/main`, which CI has with
  `fetch-depth: 0`); on main's commit, `origin/main` when HEAD is ahead of it, else HEAD while the
  contract has uncommitted changes, else `HEAD^`.
- Verified by hand on two generated 3.1 documents: a removed operation, a tightened `minLength` and an
  added `format` are each reported as errors and fail the check; an added operation passes.

## Alternatives turned down

- **oasdiff from mise:** `mise.toml` is outside this task's paths; fine to move later with sqlc.
- **The oasdiff Docker image:** the gate would need Docker for linting, and bind mounts resolve
  against host paths in the sandbox (`.agents/ENVIRONMENT.md`).
- **A third tools module for oasdiff alone:** avoids the two shared upgrades, at the cost of another
  go.mod to verify and scan; the upgrades were minor.
