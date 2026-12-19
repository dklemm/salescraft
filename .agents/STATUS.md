# Status (last updated 2026-12-17)

<!-- What everyone shares: the roadmap and the shared open questions. A snapshot of
now, not a log: rewrite sections in place, never append history. Each branch's own continuation point
is in .agents/work/<branch>.md (`discipline work`), with who works on it and what it owns. Done roadmap items move to HISTORY.md the day
they are merged; answered questions become decisions in docs/decisions/; a follow-up not taken up
within a phase goes onto the roadmap or is dropped with a one-line reason. Budget: 150 lines
(`discipline handover`). -->

## Roadmap (in the user's order)

1. **Working method set up** (discipline 0.6.0): done 2026-12-14.
2. **v0.1.0** (docs/SPEC.md "Phases"): built on `main` 2026-12-17 (all 73 tasks; HISTORY.md); waits for
   Wille: the assumptions to tick, a look at the preview, then push and release.

## Branches in flight

Not kept here: each branch's work file says who works on it, its roadmap item and what it owns, and
`discipline work --list` gathers them from git. (A table here would conflict on every merge.)

## State of the default branch

- **Built and verified:** v0.1.0 (foundation, design system, CRM core, inbound, agents and MCP,
  reports). `make check` green, `make smoke` 21/21 on 2026-12-17. Preview on 8081 (`crm-local`,
  demo workspace) runs commit 1b41a1c.
- **Deploying:** existing deployments must rerun db-init before migration 28 (the crm_query role);
  `docker compose up -d` does it.
- **Review:** `discipline review status` / `open`.

## Open questions for the user

- Licence: settled 2026-12-18, MIT, fully open source, no paid hosted service (docs/decisions/2026-12-18-fully-open-source-under-the-mit-licence-no-hosted-paid-servi.md).
- Product name: settled 2026-12-19, SalesCraft (docs/decisions/2026-12-19-the-product-is-called-salescraft.md).
- ~590 assumptions in docs/assumptions/ (agents A74–A86, OAuth, first). Superseded, to tick as such:
  inbound#a43, #a44 (by inbound/13), reports#a9 (now 503 report_timeout).

## Follow-ups and known issues

<!-- Things found along the way that are not on the roadmap yet. -->
- Client error reporting endpoint (E9) not built; the web app only shows the trace ID.
- CI image job and `make check` on GitHub not yet run; Caddy TLS with the DNS challenge untested.
- reports/04's build-loop gate had one server test failure the loop did not capture; it passed on
  every rerun. Find it if it comes back.
- A 10k-row import takes ~43 s; worth profiling before larger customers.
- WebKit, in an ad-hoc Playwright run against a copy of the preview (not the e2e stack, whose guard
  would fail on it): dragging a card reported a CSP violation (style-src-elem, inline, "line 5 col 30",
  no source file). Not seen in the e2e journeys or in the preview's logs; find what WebKit inserts.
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
