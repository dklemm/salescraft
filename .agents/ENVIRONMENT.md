# Environment

## Where the agent runs

- **The container or VM:** a rig sandbox (Docker container, see `.rig.yml`); the repo is `/workspace`,
  mounted from the host's `/home/wfaler/dev/crm` (`$RIG_HOST_WORKDIR`).
- **Docker:** the host's rootless Docker daemon (engine 29). Bind mounts resolve against host paths
  (`/home/wfaler/dev/crm`, not `/workspace`). The sandbox itself is a Podman container: ports published
  by test containers are unreachable on localhost, but reachable on the container network and through the
  gateway 10.88.0.1 (see Gotchas).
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

## Local preview (port 8081)

The rig container publishes only port 8081 to the host, so a container publishing 8081 itself collides
with it. To show the app: `make image`; start `deploy/compose.yml` as Compose project `crm-local` (env file
with CRM_IMAGE=crm:dev, CRM_SINGLE_WORKSPACE=demo, CRM_PUBLIC_URL=http://localhost:8081, an external
network `crm-local-edge`, random passwords and session key) without publishing ports; forward with
`socat TCP-LISTEN:8081,fork,reuseaddr,bind=0.0.0.0 TCP:<crmd container IP>:8080`; then
`docker exec crm-local-crmd-1 /crmd admin create-workspace ...` prints the owner's link. Emails (invites,
resets) go to `docker logs crm-local-crmd-1` (no SMTP). Stop: kill socat, `compose -p crm-local down -v`.

To show the app with data in it, run `make demo` once the preview runs: it creates the workspace `demo`
(the one CRM_SINGLE_WORKSPACE names) with the owner `owner@demo.example` unless it exists, printing the
owner's set-password link (open it with the `http://localhost:8081` origin), then fills it with the
demo data (`crmd admin seed-demo`: three lines, 40 organisations, 90 people, 50 deals, dated over the
last 120 days). Variables: `DEMO_CONTAINER` (default `crm-local-crmd-1`), `DEMO_SLUG`, `DEMO_OWNER`,
`DEMO_SEED` (the same seed gives the same data). Seeding refuses a workspace that has CRM data already:
to start over, `compose -p crm-local down -v` and start the preview again.

## Gotchas

- **Test containers' published ports unreachable from the sandbox.** Cause: the sandbox is a Podman
  container (`/run/.containerenv`, no `/.dockerenv`); the environment sets
  `TESTCONTAINERS_RYUK_DISABLED=true` and `TESTCONTAINERS_HOST_OVERRIDE=host.docker.internal`. Fix (built
  into `server/internal/testutil`): the harness dials the container's own address when the published
  port is unreachable, and with Ryuk off reuses one container per image (`crm-test-postgres-<digest>`).
  No separate Docker test runner is needed. CI (GitHub runners) runs with Ryuk on.
