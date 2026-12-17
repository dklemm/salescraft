# History

The order in which things were built. The reasoning for each item is in `docs/decisions/`
(indexed in `docs/DECISIONS.md`); this file is the timeline that ties them together.

**Sessions read the last three entries;** the older ones are reference. Keep each to a few lines with
pointers, not a retelling. Past the budget (200 lines), move the oldest entries to `docs/history.md`
and leave one line here pointing to it.

<!-- One bullet per phase, feedback round or merged branch, added at the end (the file is merged with
git's union driver, so entries from different branches are both kept): the date range, what was built,
the decisions it produced (pointers into docs/decisions/), and the verification at its end (gate,
end-to-end and smoke numbers). Example:

- **<date>, kickoff.** What the product is; the stack and why; the quality gate and review loop set up.
- **<date>, first build (branch `feature/invoices`).** Features built; suites added.
- **<date>, feedback round.** The user's findings, grouped by area, each with its decision.
-->

- **2026-12-14, kickoff.** Spec agreed with Wille (docs/SPEC.md, restructured into discipline's sections);
  discipline 0.6.0 set up: profile, all 11 lenses, review units for the planned layout, gate `make check`
  (discipline check only until code exists), CI, mise.toml. Decisions: initial product decisions (D1–D17),
  working method and stack, shared Caddy. Gate: 0 problems.
- **2026-12-14, foundation built (branch `main`).** Tasks foundation/01–10 via the build loop: server
  skeleton, store + RLS, command layer, workspaces/members/line access, auth, web SPA, deployment, and change
  tasks 08–10 from Wille's answers A1–A7. Review unit server-tenancy-auth split into server-store and
  server-auth (too big to review fully). Decisions: config, session key, quiet logs, shutdown, sign-in
  design, workspace commands. Gate green; `make smoke` 15/15. 55 assumptions open for Wille.
- **2026-12-14 to 2026-12-17, v0.1.0 built (branch `main`).** All tasks of the five accepted proposals
  via the build loop (design-system, crm-core, inbound, agents, reports; with follow-up tasks 73 in all),
  each reviewed before its commit. Recurring loop stops and their fixes are in the work file; technical
  questions about paths settled by the agent (decision "tasks that add queries own the agent policy
  table", amended for A17, A18, A36, A57, A71). Last fixes: Label in Name for chart rows and "Show deals"
  (SPEC "Charts"); backups read the whole dump (decision restore-into-a-separate-database, amended).
  Gate green (1906 web unit tests, 202 e2e across Chromium, Firefox, WebKit); `make smoke` 21/21.
  ~590 assumptions open for Wille in docs/assumptions/.
