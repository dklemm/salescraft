---
title: 'Deployment: Dockerfile, Compose, Caddy site block, CI with Docker, make smoke'
proposal: docs/proposals/foundation.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [Dockerfile, deploy/, scripts/, .github/, Makefile, .dockerignore] # the paths this task changes; nobody else edits them meanwhile
depends-on: [foundation/06]  # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: [4.6]                  # the docs/SPEC.md section(s)
acceptance: [scripts/smoke.sh] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-14T19:06:36.573Z'
base: 7a9017143c13188c466f8f76909a25751d5a9de0
built: '2026-12-14T19:27:14.725Z'
built-tree: 5ac71030e3ae2de908f4d810c02ebb35221f1eea
units: [dependencies, infra]
blocked-by:
---

## Brief

Step 7 of the foundation proposal: deployment (spec §4.6;
docs/decisions/2026-12-14-shared-caddy-for-several-apps-on-one-vps.md).

- `Dockerfile` (multi-stage: Node build of web → Go build with the embedded SPA → distroless static,
  non-root); base images pinned by digest; `.dockerignore`.
- `deploy/compose.yml`: `crmd` and `postgres` (pinned digest, volume, healthcheck); crmd joins the
  external network `edge` and publishes no ports; env names in `deploy/.env.example`.
- `deploy/caddy/crm.caddy`: the site block for the shared Caddy (wildcard `*.<CRM_BASE_DOMAIN>` with TLS
  by DNS challenge, documenting the Caddy build with a DNS module), reverse proxy to `crmd:8080`,
  security headers.
- `deploy/README.md`: the shared Caddy (its own Compose project, the `edge` network, `import
  sites/*.caddy`), first start, `crmd admin create-workspace`, backups (`scripts/backup.sh` nightly
  `pg_dump`) and restore.
- `scripts/smoke.sh` + `make smoke`: build the image, start Compose with Mailpit (smoke profile), create a
  workspace, set the owner password via the printed link, log in, invite a member restricted to one line,
  accept through Mailpit's API, check the member can't see another line's data and that workspace B's
  session is rejected on A. A slow suite run by the main session, not part of `check`.
- CI: add a job building the image (publishing to GHCR comes with the first release *(convention)*).
- Update .agents/ENVIRONMENT.md "Deployment" and CLAUDE.md "Commands" with the real commands.

Read first: CLAUDE.md (rules), docs/SPEC.md §4 (architecture), docs/proposals/foundation.md (§3 design,
§5 tests), .agents/review-context.md ("architecture", "tests"). Tool versions from mise.toml. Docker is the
host's rootless daemon (see .agents/ENVIRONMENT.md): if test containers' ports are unreachable from the
sandbox, record it in ENVIRONMENT.md "Gotchas" and add a `make test-server-docker` runner as described
in /discipline:stack's go-react-postgres example. Check every new dependency (maintained, licence not
AGPL/SSPL/BUSL) and pin it. Keep `make check` green; never weaken lint.

## Tests

- `scripts/smoke.sh` passes end to end (`make smoke`); exits non-zero on the first failed step and
  prints which.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Built: `Dockerfile`, `.dockerignore`, `deploy/` (compose.yml with db-init, compose.smoke.yml,
  .env.example, .gitignore, caddy/crm.caddy, README.md), `scripts/` (smoke.sh, backup.sh, restore.sh,
  compose.sh), Makefile targets `image`, `smoke`, `lint-scripts` (in `lint`), CI job `image`.
  `make smoke` passes end to end (15 steps, ~35 s with a cached build).
- Tests: `scripts/smoke.sh` (slow, `make smoke`) and `scripts/deploy_test.sh` (fast, no Docker,
  `make test-deploy`, part of `make test`): base images pinned by digest, runtime non-root, Node/Go
  images following mise.toml, crmd with no published ports and on the external `edge` network,
  `deploy/.env.example` listing exactly the variables compose.yml reads, the smoke overlay bound to
  loopback, the Caddy block's wildcard, proxy and headers, scripts strict and executable; a self-test
  shows each rule fails on a mutated copy that breaks it.
- Decisions (technical, by agent): database-roles-created-by-a-one-shot-db-init-compose-service,
  deployment-tooling-pinned-compose-fallback-shellcheck-in-a-c, restore-into-a-separate-database-then-swap.
- Assumptions (for the workflow to list): backup retention 14 days by default (`CRM_BACKUP_KEEP_DAYS`);
  `CRM_IMAGE` required with no default until the GHCR name is settled; HSTS one year with
  includeSubDomains; DNS provider set globally in the shared Caddyfile (`acme_dns`), so the CRM's block
  names none; the smoke test also runs backup and restore.
- Not done (outside this task's paths): `.agents/ENVIRONMENT.md` "Deployment"/"Gotchas" and `CLAUDE.md`
  "Commands" still need the real commands (`make image`, `make smoke`, `make lint-scripts`,
  `scripts/backup.sh`, `scripts/restore.sh`; no Compose plugin in the sandbox: scripts/compose.sh
  fetches the pinned binary).
