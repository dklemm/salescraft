---
title: 'Deployment tooling: pinned Compose fallback, ShellCheck in a container, smoke reaches services by loopback port or container address'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]                # the docs/SPEC.md section(s)
tests: [scripts/smoke.sh]    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/07          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Building `make smoke` (task foundation/07) in the agent sandbox: its Docker CLI talks to a rootless
Podman API without the Compose plugin or buildx, bind mounts resolve against the host's paths, and
published ports are unreachable on localhost (.agents/ENVIRONMENT.md "Gotchas").

## Decision

- `scripts/compose.sh` runs `docker compose` when the plugin is there, otherwise the standalone Docker
  Compose binary pinned by version (5.8.1, Apache-2.0) and SHA-256 per platform, downloaded once into
  the user's cache and verified before use. smoke, backup and restore go through it.
- The Dockerfile uses plain syntax (no BuildKit-only mounts), so the legacy builder and Podman build it.
- No bind mounts anywhere in `deploy/compose.yml`; scripts are handed to containers on stdin.
- ShellCheck (pinned image digest) lints every shell script in a container (`make lint-scripts`, part of
  `make lint`), so no host install is needed.
- The smoke test publishes crmd and Mailpit only through the overlay `deploy/compose.smoke.yml`
  (loopback, random ports) and falls back to the container's address on the project network when the
  published port is unreachable, re-resolving it after a restart.

## Alternatives turned down

- **Adding docker-compose to mise.toml:** the task does not own mise.toml, and a VPS uses the Docker
  Compose plugin anyway; can be revisited.
- **Running curl in a container on the project network for every request:** works everywhere but slow,
  and cookie handling across containers is awkward.
- **A separate Docker test runner (`make test-server-docker`):** not needed; the container address is
  reachable from the sandbox, as the Go test harness already relies on.
