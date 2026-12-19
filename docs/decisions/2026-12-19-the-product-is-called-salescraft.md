---
title: The product is called SalesCraft
date: 2026-12-19
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [product]              # one or two of the spec's areas, e.g. invoicing
spec: ["5.2"]                # the docs/SPEC.md section(s)
tests: [web/src/features/auth/Login.test.tsx, web/src/features/timeline/Timeline.test.tsx, web/src/i18n/catalogues.test.ts, web/e2e/visual.spec.ts]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The product's name was an open question (`.agents/STATUS.md`); the app said "CRM" as a working name.
Wille Faler proposed "SalesCraft" on 2026-12-18. After the alternatives below were checked and found
taken or too contrived ("These names are far too overthought and complicated."), he chose it on
2026-12-19: "salescraft, i liked it." He checked the Swiss trademark register: "Salescraft has no hits in
the SwissReg trademark database."

## Decision

- The product is called **SalesCraft** (that spelling and capitalisation), the same in every language:
  the app's name (`common:appName`), the page title, and the name the timeline and audit trail give the
  changes the system makes itself ("SalesCraft", "By SalesCraft"; `common:timeline.actor.system`,
  `common:timeline.audit.who.system`; "By SalesCraft" is `common:timeline.audit.by` with that name, so
  the name is written once per catalogue for the audit trail). A brand name takes no article.
  `web/src/i18n/catalogues.test.ts` pins these keys to the en-US value in every locale, and the page
  title in `web/index.html` to `common:appName`.
- Text that uses "CRM" as a common noun ("Already in the CRM", "The CRM runs no AI of its own") stays.
- Technical names keep "crm": the binary `crmd`, the settings `CRM_*`, the Go module path, the Compose
  project and service names, the MCP server name in the connect command, headers such as `X-CRM-Key-Id`
  and the image path. Renaming them would break every existing deployment and integration for no
  visible gain.

## Alternatives turned down

Checked on 2026-12-18 (web search, domains, GitHub) and turned down:

- PlainCRM: a live, paid UK CRM for multi-brand operators (plaincrm.co.uk).
- Furrow, Halyard, Dealwright, Pipewright, Linewright, Tillwright; Kontor, Hanse and other non-CRM names:
  turned down as not simple enough.
- LaneCRM (a Swiss CRM consultancy, LANE Digital), KlarCRM (close to KLARA, Swiss SME software),
  AgentCRM, CairnCRM, KeelCRM, Fern CRM, Trellis CRM, PolyCRM, QuillCRM, Tide CRM, Wren, Twine, RidgeCRM:
  taken by existing products or too close to them.
- LinnetCRM, UmberCRM, LarchCRM: apparently free, but "far too overthought and complicated".

Known risk, accepted: salescraft Ventures GmbH, a German consultancy (sales, procurement and change
consulting for startups and corporates), uses the name and owns salescraft.com; Sales Craft, LLC is a US
sales-development consultancy. Neither was found selling software, and no SalesCraft trademark was found
(Swissreg, checked by Wille; web searches for US, DE and EU registers). salescraft.com, .io and .org are
taken; .dev and .app were not resolving on 2026-12-18.
