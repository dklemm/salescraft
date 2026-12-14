# Environment

## Where the agent runs

- **The container or VM:** a rig sandbox (Docker container, see `.rig.yml`); the repo is `/workspace`,
  mounted from the host's `/home/wfaler/dev/crm` (`$RIG_HOST_WORKDIR`).
- **Docker:** the host's rootless Docker daemon (engine 29). Bind mounts resolve against host paths
  (`/home/wfaler/dev/crm`, not `/workspace`); whether published ports of test containers are reachable
  from the sandbox is not yet verified (check with the first testcontainers test).
- **Command sandbox:** outbound network to GitHub works (git ls-remote, uvx from git).
- **Tool versions:** pinned in `mise.toml` (Go 1.27.5, Node 26.15.0, Python 3.12, uv 0.13.15); `mise install`
  after a fresh container. CI uses the same file.
- **What survives a restart:** only the repo (including `.claude/` and `.agents/`). The agent's memory
  directory and temporary files may not.

## Long-lived containers

<!-- Shared test services (names, how to reset them), the user's development database (never modify it
without asking), per-run stacks for end-to-end and smoke tests (naming, keep/reuse flags). -->

## Test infrastructure

<!-- How the test suites reach real services; template databases; how to run one package; how to narrow
the browser suite; where failure traces land. -->

## Deployment

Planned: a VPS running Docker Compose. One **shared Caddy** (its own Compose project) serves every app on
the server over an external Docker network; each app's Compose project joins that network and ships its
own site block, which the shared Caddyfile imports. The CRM's Compose file has no Caddy and publishes no
ports. Workspace subdomains need a wildcard certificate (DNS challenge, so a Caddy build with the DNS
provider's module). Image from GHCR. Secrets (names only): `DATABASE_URL`, `SMTP_URL`, `SESSION_KEY`,
`OTEL_EXPORTER_OTLP_ENDPOINT`.

## Gotchas

<!-- One bullet per lesson: symptom, cause, fix. -->
