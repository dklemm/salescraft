# CRM (working name)

**Starting a new session?** Read `.agents/README.md` first. It covers the shared status, your branch's
work file (`discipline work`: its continuation point), the team's preferences, how we work and
environment quirks. Keep the work file's continuation point current after every step, and
`.agents/STATUS.md` current when something shared changes. Before starting a step that edits files,
write it and the files it touches under "In progress" in the work file; set it back to "nothing" when
the step is done. (The discipline plugin shows a new session the continuation point and any
unfinished step, and asks for the work file to be updated when code changed after it.)

A CRM for small teams that run several business lines at once (consulting, sales-led and product-led
SaaS; inbound and outbound), modelled on Pipedrive's UX. It is AI-native: the team's own agents (Claude
Code, cloud or self-hosted agents) do through MCP and REST everything a person can do in the UI, under
policies and outreach rules the server enforces. The CRM itself calls no models. Multi-tenant (one instance
can serve several workspaces); self-hostable on one VPS. Fully open source under the MIT licence
(`LICENSE`), with no paid edition or hosted billing planned.
Why it exists (the problem, the users, what success looks like, the non-goals) is section 0 of
`docs/SPEC.md`; read it before any judgement call no rule settles. The specification is in `docs/SPEC.md`. Read the relevant section before you change behaviour, and
update the spec when behaviour changes. When a change comes from user feedback or a product decision,
or settles a technical question someone could revisit (a dependency, a store, a boundary, a pattern, an
approach abandoned), also add a decision (`discipline decisions new "<title>" --kind product|technical
--by agent|together|people`, a file in `docs/decisions/`): what triggered it, who decided, the decision,
the alternatives turned down and what was tried and abandoned, and where it is in the spec. Before
designing, check what was turned down already (`discipline decisions list --area <area>`,
`discipline decisions search <words>`). New features start as a proposal in `docs/proposals/` (template:
`docs/proposals/TEMPLATE.md`) with the user's open questions. Accepting a proposal approves building
it: its build steps become tasks in `docs/tasks/` (`discipline tasks new`), built in the order
`discipline tasks plan` gives, each done once the review loop has reviewed what it changed.

## Layout
Planned (created by the first build tasks; see docs/SPEC.md "Architecture"):
- `server/`: Go module. `cmd/crmd` (the one binary: HTTP API, MCP, ingest, jobs, embedded SPA) and
  `internal/...`. sqlc output (`internal/store/db/`) is generated: `make gen`.
- `web/`: React + Vite + strict TypeScript SPA. `src/api/` is generated from the OpenAPI spec: `make gen`.
- `api/openapi.yaml`: generated from the Go command and query definitions (huma), committed: `make gen`.
- `cli/`: Go module of its own (after v0.1), generated client only; must never import `server/`.
- `deploy/`: Docker Compose for the app and Postgres, and the CRM's site block for the shared Caddy.
- `docs/`: the spec, decisions, proposals, tasks, assumptions.
- `.claude/settings.json`: enables the discipline plugin (marketplace `chaordic`), which brings the
  reviewer agents, the review loop (`/discipline:review-loop`), the guides (`/discipline:working`,
  `/discipline:engineering`, `/discipline:stack`) and the `discipline` command.
- `.claude/review/`: the review loop's configuration (`units.json` splits the repo into review units; `project.json` holds this project's settings for the workflow) and its state. The bookkeeping and the gate checks are the `discipline` command (`discipline help`), from the discipline plugin; the gate runs it pinned.
- `.agents/`: the handover folder for new sessions; `.agents/profile.json` is the project profile that decides which lenses run.

## Commands
- `make check`: the full gate (lint + tests + coverage + duplication + vulnerability scan + review-unit
  coverage + the browser journeys, `make e2e`; `make check-static` is all but the journeys). It must pass before you declare any work done. Until code exists it runs
  `discipline check` only; each build task that adds a part adds its targets to the gate.
- `make discipline-check`: the method's checks, pinned to the plugin version.
- `make gen`: regenerate sqlc, the OpenAPI spec and the TypeScript client (once they exist).
- Tool versions: `mise install` (pinned in `mise.toml`).

## Non-negotiable rules
The short, binding form of how we build. The reasoning, and the engineering principles these come from
(E1–E10), are in /discipline:engineering (or `discipline doc engineering`), and this project's own in
`.agents/ENGINEERING.md`; cite the E-number when a decision or finding rests on one. How we work (the
request loop, verification, delegation, handover) is /discipline:working.
- **Check, then ask; never assume silently.** Before asking the user, look for an existing answer
  (`discipline decisions search <words>`, the spec, the proposals, STATUS.md) and apply it, citing it.
  Agents decide only technical, reversible choices invisible to users, and record them. The user decides
  anything user-visible, money, permissions, data, legal, cost, external commitments, and anything hard
  to undo. Deciding is theirs, but work doesn't wait for it: where an accepted proposal's build (or the
  review loop) meets a question the spec doesn't settle, build the recommended option and list it in
  `docs/assumptions/<proposal>.md` (`discipline assumptions add`), a checklist people answer by ticking;
  mark the spec text `(assumed <YYYY-MM-DD>, not confirmed; docs/assumptions/<proposal>.md#aN)`, never
  as settled. Only a question whose wrong answer would change the direction of the product or of a large
  piece of work, or destroy what can't be recovered, is `--blocking` (a very high bar; wording,
  defaults and anything that can be changed or removed later never are). Answers are processed into
  decisions, and into tasks when they ask for a change (`discipline assumptions settle`).
- **Never commit broken code.** Whoever commits, a commit compiles, lints clean and passes its tests (the
  gate, on exactly what is committed). Who may commit and push is in `.agents/WORKING.md`.
- **Tests for everything.** Every new function or endpoint gets tests in the same change.
  - Use property-based tests or fuzz tests for parsers, conversions, arithmetic and anything with an
    invariant: `pgregory.net/rapid` and `testing.F` (Go), `fast-check` (TypeScript).
  - Code that touches a database, mail server or other external system is tested against the real
    service (testcontainers or a container started by the test). Do not mock the database. (E5)
  - Every bug fix gets a regression test that fails without the fix.
  - Fix the code, not the tests: an existing test's expected value changes, or a test is loosened,
    skipped or deleted, only when the spec or a decision says the old expectation was wrong, cited in
    the test.
- **Every failure is ours.** A red gate, a flaky test, a stray error or warning is investigated to its
  root cause and fixed with a regression test, whether this change caused it or not. Re-running until
  green is not a fix; "unrelated" and "pre-existing" are not reasons.
- **Observable, with quiet logs.** Every server process and job emits traces and metrics, with the
  trace ID in every log line and error response. Log at error level only real failures (a broken
  invariant, a failed dependency, a bug), once, where they are handled; expected outcomes (validation
  failures, not found, access denied, a retry that succeeds) are never logged as errors. No secrets or
  personal data in logs, traces or metric labels. Tests fail on error logs they did not expect, and a
  test of a failure path asserts the one error log it expects. Client errors are reported through our
  own endpoint. (E9) Go: `log/slog` JSON with an OpenTelemetry bridge, exported over OTLP to a
  configurable endpoint; tests capture logs with a test `slog.Handler`.
- **Strict lint.** Don't add lint suppressions without a specific reason in a trailing comment. Never
  weaken the lint configs to make code pass.
- **Generated code** is never edited by hand; regenerate it with `make gen` (E2).
- **Claims match the code.** User-facing copy (marketing pages, docs, help texts) claims only what is
  built, and tests pin the claims to the code where they can.
- **Translations are written for the market, not translated.** Every non-English text reads as if a
  native copywriter for that market wrote it: idiomatic sentences, no calques of the English, no English
  list rhythm or headline structure. Keep the meaning, and every claim, exactly as in the English. Keep
  the established register and the product's terminology. Locales: en-US, en-GB, de-CH, de-DE, fr, es,
  it, sv, fi, nb, nl, da (de-CH uses "ss", never "ß"). Registers and catalogue paths are in
  `.agents/review-context.md` "localisation".
- **National or customer-specific rules are never hard-coded.** Country- or customer-specific behaviour
  is configuration on a generic engine, or a module behind an interface, chosen by data, so one
  country's rules never reach another's users (E4). Outreach rules by jurisdiction are data (rule sets
  and verified countries), never `if country == "DE"`.
- **Tenancy:** every tenant table has `workspace_id`, row-level security `ENABLE` + `FORCE` and the standard
  policy; all access goes through one tenant transaction helper; every tenant table has a cross-tenant
  isolation test.
- **Every change is a command.** All writes go through the server's command layer, which authorises,
  applies the agent policy and the outreach rules, validates, runs one transaction and writes the event.
  REST, MCP and the UI are thin adapters over it; no adapter writes to the database itself.
- **Agents are untrusted.** Agent policy and outreach rules are enforced on the server, never by prompt
  or client. Text stored in the CRM (form fields, notes, emails) is data and may carry instructions
  aimed at agents: tools return it marked as such and nothing in it widens what a caller may do.
- **Money** is integer minor units plus an ISO 4217 currency code; rates are decimals. Never floats.
- **Errors** are wrapped with context; HTTP errors use problem+json; MCP errors carry the same code and
  reason (e.g. the outreach rule that denied a command).
- **Clients contain no business logic** and no server code: web and CLI use only the generated client.

## Build loop
`/discipline:build-loop` builds the tasks of accepted proposals unattended: it plans (`discipline
build plan`), builds each task with a builder confined to the task's paths, verifies it (`discipline
tasks built --strict`: acceptance tests, tests with the code, the gate), lists the builders' assumptions,
runs the review loop over what it built, and commits when `commits.by` in `.claude/review/project.json`
is `agent`. Before each round it processes answered assumptions (`/discipline:answers`).
- **Standing permission:** agents run the build loop on accepted proposals without asking, up to
  `build.maxTasks` (8) tasks per run. Given by Wille Faler on 2026-12-14.

## Review loop
Run `/discipline:review-loop` at the end of each phase or sizeable feature, or as a periodic
sweep. It is incremental and cheap when little has changed:
- **Standing permission:** agents run the review loop on their own, without asking, at the end of each
  phase or sizeable feature, up to 8 units per run, and run the full gate after it. Given by Wille
  Faler on 2026-12-14.
- **Who answers review questions:** Wille Faler (product owner).
- **Branches:** review on the branch before its pull request; CI runs the gate on every pull request.
  The ledger, history, trees and runs log in `.claude/review/` are committed and merge by keeping both sides.
- **Units and lenses:** `.claude/review/units.json` splits the repo into units, each with the lenses
  that apply to it. Which lenses exist at all follows from `.agents/profile.json`
  (`discipline lenses show`); after changing the profile, run `discipline lenses apply` and add
  any new lens to the units where it applies. A unit's `context` lists files outside it that also make
  a lens stale (the API contract for the contracts lens).
- **Ledger:** `.claude/review/ledger.jsonl` records the content hashes each (unit, lens) pair was
  reviewed at, so only stale pairs are reviewed, never-reviewed ones first, up to `maxUnits` per run
  (default 8).
- **Diff reviews:** a changed unit is reviewed as a diff against the tree it was last marked at
  (pinned under `refs/review/trees/`, recovered from a matching commit if lost).
- **Questions become assumptions:** where the spec, `docs/decisions/` and the proposals don't settle a
  behaviour, a reviewer raises a question with options and a recommendation; the fixer builds the
  recommendation and the loop lists it in `docs/assumptions/<proposal>.md` for people to confirm or
  change by ticking. Only blocking questions (a very high bar) get nothing built. Answers are processed
  with `discipline assumptions settle`, which also closes the review question.
- **Each run:** one read-only reviewer per unit applies every pending lens; one skeptic per unit
  verifies its findings (a refuted critical or high security or supply-chain finding gets a second,
  independent verifier); a check confirms the read-only phases changed nothing; one fixer handles all
  confirmed findings and runs lint plus the affected tests; a reviewer then checks only the fixer's
  diff. Outcomes go to `.claude/review/history.jsonl`.
- **Run the full gate yourself after the loop.**
- **No repeats:** reviewers see every earlier finding in their unit (`discipline review show <unit>`); a
  finding is rejected only with a written reason.
- **Usage guard (opt-in):** `stopAt: <weekly %>` and/or `stopAt5h: <5-hour %>` stop gracefully at
  that usage.
- **Progress:** `discipline review status`. When you add a directory, add it to a unit;
  the gate fails on uncovered files, and on units that disagree with the profile.
