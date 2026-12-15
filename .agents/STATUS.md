# Status (last updated 2026-12-14)

<!-- What everyone shares: the roadmap and the shared open questions. A snapshot of
now, not a log: rewrite sections in place, never append history. Each branch's own continuation point
is in .agents/work/<branch>.md (`discipline work`), with who works on it and what it owns. Done roadmap items move to HISTORY.md the day
they are merged; answered questions become decisions in docs/decisions/; a follow-up not taken up
within a phase goes onto the roadmap or is dropped with a one-line reason. Budget: 150 lines
(`discipline handover`). -->

## Roadmap (in the user's order)

1. **Working method set up** (discipline 0.6.0): done 2026-12-14.
2. **v0.1.0** (docs/SPEC.md "Phases"): in progress on `main`; foundation built and verified 2026-12-14 (10 tasks); proposals design-system, crm-core, inbound, agents, reports accepted 2026-12-14 (55 tasks, building). First proposal: the foundation (repo layout, gate targets,
   tenancy and auth, command layer and event log), then the pipeline board, then agents and MCP.
   Suggested by the agent, ordered by Wille on 2026-12-14 ("agree").

## Branches in flight

Not kept here: each branch's work file says who works on it, its roadmap item and what it owns, and
`discipline work --list` gathers them from git. (A table here would conflict on every merge.)

## State of the default branch

- **Built and verified:** foundation (tasks 01–10): crmd (config, logs/traces, health), store with RLS and
  isolation tests, command layer + event log + REST/OpenAPI, workspaces/members/roles/line access, auth
  (passwords, sessions, invites, reset, stdout mailer), web SPA (12 locales), deployment (Compose, Caddy
  block, backup/restore). `make check` green; `make smoke` 15/15 on 2026-12-14.
- **Review:** `discipline review status` / `open`.

## Open questions for the user

- Licence: open source, open core or closed (Wille; undecided, the layout keeps all three open).
- Product name (Wille).
- 55 assumptions in docs/assumptions/ (A17/A18: secrets in the event log and idempotency store, first).

## Follow-ups and known issues

<!-- Things found along the way that are not on the roadmap yet. -->
- Client error reporting endpoint (E9) not built; the web app only shows the trace ID.
- CI image job and `make check` on GitHub not yet run; Caddy TLS with the DNS challenge untested.
- `make smoke` backup step printed `read unixpacket ... connection reset by peer` from `compose exec -T postgres pg_restore --list < dump` (exit 0) since demo data made the dump larger; investigate (scripts/backup.sh, rootless Docker stdin attach).
- `web/src/features/contacts/People.test.tsx` "creates a person and opens their page" failed once under load (vitest --coverage beside `make e2e`, during design-system/13); not reproduced in 7 runs. Find the cause (likely a findBy timeout).
- All 12 locales' message chunks load at startup (split, not lazy); loading only the active locale needs web/src/i18n/ (design-system/13's decision notes it).
- GO-2026-6094 (cel-go, via sqlc/oasdiff in server/tools): unreachable; upgrade the tools module.

- discipline v0.6.0 review loop: a run over `web` whose only change is its context (api/openapi.yaml,
  web/src/api/generated/) covers every lens with no findings but reports the unit partial and marks 0, so
  the build loop's commit is refused ("not reviewed since built") after every server task that changes
  the contract (inbound/04, 07, 08). Workaround: requeue the 9 web lenses, run the review loop on `web`,
  check the reviewer covered all lenses, then `discipline review mark web:<lens> ...`. Worth reporting
  upstream.

## How to resume

1. Read `.agents/README.md` and the files it lists.
2. Check out your branch; `discipline work` prints (or creates) its work file. Continue from its
   continuation point.
3. Install the tools (see `ENVIRONMENT.md`), run the gate to confirm the tree is green, and check the
   review state.
