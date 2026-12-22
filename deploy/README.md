# Deploying the CRM

To try it on your own machine first, `scripts/try.sh` runs it with demo data on
<http://localhost:8080> (README.md, "Try it on your machine"). This guide is for running it for a team.

One server (a VPS) with Docker and the Compose plugin. The CRM is two containers, crmd and Postgres
(`deploy/compose.yml`); TLS and ports 80/443 belong to one **shared Caddy** that serves every app on the
server (docs/SPEC.md §4.6; docs/decisions/2026-12-14-shared-caddy-for-several-apps-on-one-vps.md).

```
            ┌─ Compose project "caddy" ─┐      ┌─ Compose project "crm" ──────────────────┐
 :80/:443 ──▶ caddy (sites/*.caddy)     │─edge─▶ crm-crmd:8080 ── default ── postgres     │
            └───────────────────────────┘      └──────────────────────────────────────────┘
```

## 1. The shared Caddy (once per server)

The network every app's site is reached over, created once:

```sh
docker network create edge
```

Caddy runs in a Compose project of its own, say `/srv/caddy`:

```
/srv/caddy/
  compose.yml
  Caddyfile
  sites/          one site block per app; the CRM's is deploy/caddy/crm.caddy
```

Workspaces are served at `<slug>.<CRM_BASE_DOMAIN>`, so the CRM needs a wildcard certificate, which only
the ACME DNS challenge can get. That needs a Caddy build with your DNS provider's module
(<https://github.com/caddy-dns>); a Dockerfile for it, with Cloudflare as the example:

```dockerfile
FROM caddy:2.11.9-builder-alpine AS build
RUN xcaddy build --with github.com/caddy-dns/cloudflare@v0.2.4
FROM caddy:2.11.9-alpine
COPY --from=build /usr/bin/caddy /usr/bin/caddy
```

(Pin both images by digest, as this repository does for its own, and the module to a version, as
above: the module runs inside the proxy that holds the DNS token and every site's TLS keys, so an
unpinned one would build whatever its repository holds at the next `--build`. A bump of the module, like
one of the images, is a reviewed change.) `Caddyfile`, setting the DNS provider
once for every site:

```caddyfile
{
	email ops@example.com
	acme_dns cloudflare {env.CLOUDFLARE_API_TOKEN}
}

import sites/*.caddy
```

`compose.yml`:

```yaml
services:
  caddy:
    build: .
    restart: unless-stopped
    ports: ["80:80", "443:443", "443:443/udp"]
    environment:
      CLOUDFLARE_API_TOKEN: ${CLOUDFLARE_API_TOKEN}
      CRM_BASE_DOMAIN: ${CRM_BASE_DOMAIN}   # the same value as in the CRM's deploy/.env
      CRM_EDGE_ALIAS: ${CRM_EDGE_ALIAS:-crm-crmd}   # likewise (crmd's name on edge; empty or unset gives crm-crmd)
    volumes:
      - ./Caddyfile:/etc/caddy/Caddyfile:ro
      - ./sites:/etc/caddy/sites:ro
      - caddy_data:/data
      - caddy_config:/config
    networks: [edge]
volumes:
  caddy_data:
  caddy_config:
networks:
  edge:
    external: true
```

Copy the CRM's site block in (`cp deploy/caddy/crm.caddy /srv/caddy/sites/`), then
`docker compose up -d --build` in `/srv/caddy`; after a change to a site block,
`docker compose exec caddy caddy reload --config /etc/caddy/Caddyfile`. DNS: an `A`/`AAAA` record for
`*.<CRM_BASE_DOMAIN>` pointing at the server.

**Self-hosting one workspace** (`CRM_SINGLE_WORKSPACE`): replace the site block's address with the
host of `CRM_PUBLIC_URL` (e.g. `crm.example.com`); one name needs no DNS challenge and no DNS module.

The site block sets HSTS and, where crmd has not set its own, `nosniff`, `Referrer-Policy` and
`X-Frame-Options`; crmd sets the web app's Content Security Policy itself (docs/SPEC.md R-4.2.3).
crmd publishes no ports, so only containers on the `edge` network reach it: run nothing untrusted there
(crmd's rate limits trust the last `X-Forwarded-For` entry, the one Caddy sets). Caddy reaches crmd by
its alias on edge, `CRM_EDGE_ALIAS` (default `crm-crmd`), never by the bare service name `crmd`, which
every Compose project with a `crmd` service answers to on edge. The alias must be unique on that
network: a second deployment of the CRM on the server (a staging one, say) gets an alias of its own,
and its own site block proxying to it.

## 2. First start of the CRM

From a checkout of this repository on the server (`deploy/` and `scripts/` are all it uses):

```sh
cp deploy/.env.example deploy/.env
chmod 600 deploy/.env
$EDITOR deploy/.env          # names and meanings in the file; docs/SPEC.md §4.6 "Configuration"
docker compose -f deploy/compose.yml up -d
```

- `CRM_IMAGE`: the image to run: a release from the GitHub Container Registry,
  `ghcr.io/<owner>/<repository>:<version>` (each version tag publishes one for amd64 and arm64 once the
  gate has passed, `.github/workflows/release.yml`), or one you build on the server with `make image`
  (`crm:dev`).
- Passwords: `openssl rand -hex 32` each (they go into connection URLs, so URL-safe characters only);
  `CRM_SESSION_KEY`: `openssl rand -base64 32`.
- `CRM_INGEST_KEY` (optional): for product ingest (`POST /ingest/v1/events`)
  (`openssl rand -base64 32`, a key of its own, never the session key). With it set, owners and
  admins can create ingest keys for products (`ingest_key.create`), whose secrets crmd derives from it;
  the database keeps none of them, so a database backup cannot sign events. Changing the key invalidates
  every ingest key already created (create new ones and deploy them to the products' backends).
  Without it, ingest is off: no ingest keys can be created and the endpoint answers 503.
- `CRM_QUERY_TOOL` (optional, `on` or `off`; `on` when unset): the agents' read-only SQL tool
  (`query`). Leave it on here. `off` is for a Postgres without a superuser: see "On a managed
  Postgres" below.
- `CRM_SMTP_URL`: the mail server for invitations and password resets. Without it crmd writes those
  emails, links included, to its stdout (`docker compose logs crmd`): for trying it out only.

What starts: `postgres` (data in the volume `crm_pgdata`); `db-init`, which creates the roles
`crm_owner` (owns the schema, migrates), `crm_app` (what crmd works as, held to row-level security) and
`crm_query` (no login: crmd switches to it for the agents' read-only SQL tool, which sees only the views
of the schema `analytics`) and the database `crm`, takes the functions that change a database session
(`set_config`, the advisory locks, `pg_notify`, `setseed`) from everyone but `crm_app` and `crm_owner`
there (only a superuser can; crmd refuses to migrate a database where this was not done), then exits; `crmd`, which applies pending migrations and serves on the `edge`
network. `docker compose -f deploy/compose.yml ps` shows them; `GET /readyz` through Caddy answers
`ok` once the database is reachable.

**Create a workspace** and its first owner:

```sh
docker compose -f deploy/compose.yml exec crmd /crmd admin create-workspace \
  --slug acme --name "Acme Ltd" --owner-email owner@acme.example --owner-name "Ada Owner"
```

It prints a one-time link (`https://acme.<CRM_BASE_DOMAIN>/set-password#token=…`): give it to the owner
only. They set their password there, sign in, and invite the rest of the team from the members page.

**Update**: set the new `CRM_IMAGE` in `deploy/.env`, then `docker compose -f deploy/compose.yml up -d`;
crmd migrates on start (forward only).

### On a managed Postgres

The CRM can use a Postgres you already have (Supabase, RDS, Cloud SQL, Neon) instead of the one in
`deploy/compose.yml`, in a database of its own. Such a service gives you an administrator that is not a
superuser, and only a superuser can make the query role safe (docs/SPEC.md §4.4). So the CRM runs
there without the agents' SQL tool: no `GET /v1/analysis/query` and no MCP tool `query`. Everything
else works, the other analysis tools included.

1. As your provider's administrator, create the roles and the database (what db-init does, without
   the parts only a superuser may run):

   ```sql
   CREATE ROLE crm_owner LOGIN PASSWORD '<owner password>';
   CREATE ROLE crm_app LOGIN PASSWORD '<app password>';
   CREATE ROLE crm_query NOLOGIN;
   GRANT crm_query TO crm_app WITH INHERIT FALSE, SET TRUE;
   GRANT crm_owner TO CURRENT_USER WITH SET TRUE;
   CREATE DATABASE crm OWNER crm_owner;
   ```

2. Run crmd with `CRM_QUERY_TOOL=off`, and with `CRM_DATABASE_URL` (as `crm_app`) and
   `CRM_DATABASE_OWNER_URL` (as `crm_owner`) pointing at that database, with `sslmode=verify-full`
   and the provider's CA: `sslrootcert=system` where its certificate chains to a public root, or else
   `sslrootcert=<path>` to the CA file, mounted into the container. `sslmode=require` encrypts but does
   not check who answers, so anyone on the way to the provider could read and change every workspace's
   data. `deploy/compose.yml` sets both URLs for its own Postgres, so start crmd from its image with
   your own environment, or from a copy of the file without the `postgres` and `db-init` services.
3. Connect directly or through a pooler in session mode: a migration holds a lock on its session,
   which a pooler in transaction mode breaks.

Keep `CRM_QUERY_TOOL=off` there. With it `on` (or unset), the first start refuses to migrate such a
database, naming the function a superuser has to revoke. But once the database is migrated with the
tool off, that check never runs again: crmd starts with the tool on, and every query answers 500
until a superuser revokes those functions. With the tool off, the first start still refuses a
`crm_query` role that is missing or set up otherwise than above, and says what to change. Large CSV imports take many locks: `deploy/compose.yml` raises
`max_locks_per_transaction` to 1024 for them, which a managed Postgres may not let you change.
Backups (below) are your provider's there.

## 3. Backups

`scripts/backup.sh <dir>` writes a `pg_dump` (custom format) of the database to
`<dir>/crm-<UTC time>.dump`, readable by its owner only, checks that `pg_restore` can read it, and deletes
dumps in `<dir>` older than `CRM_BACKUP_KEEP_DAYS` days (default 14). Nightly, from the checkout's
directory, in the crontab of a user who may run Docker:

```cron
15 3 * * * cd /srv/crm && scripts/backup.sh /var/backups/crm >>/var/log/crm-backup.log 2>&1
```

Copy the dumps off the server too (they hold every workspace's data, so encrypt them in transit and at
rest). The roles and their passwords are not in a dump: `deploy/.env` is, with the dumps, what a
restore needs.

## 4. Restore

```sh
scripts/restore.sh --yes /var/backups/crm/crm-20261214T031500Z.dump
```

It stops crmd, restores the dump into a new database `crm_restoring`, and only if that succeeds drops
`crm` and renames the restored one to `crm`; then it starts crmd again. A dump that fails to restore
leaves `crm` as it was. Sessions in the dump are restored with it, so people signed in at the time of
the backup stay signed in.

On a new server: set up the shared Caddy and `deploy/.env` (the same passwords and session key) as
above, `docker compose -f deploy/compose.yml up -d` (db-init creates the roles and an empty database,
crmd migrates it), then `scripts/restore.sh --yes <dump>`.

`make smoke` (scripts/smoke.sh) checks sections 2 to 4: it starts this Compose file with a fresh
image, creates workspaces, signs people in, invites a member, backs up and restores. Of section 1 it
only validates the site block with a stock Caddy; serving it with TLS is not tested.
