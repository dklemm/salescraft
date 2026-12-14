---
title: Initial product decisions
date: 2026-12-14
kind: product                # product | technical
decided-by: together         # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [product, agents]      # one or two of the spec's areas, e.g. invoicing
spec: ["0", "2", "3", "7"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The spec discussion on 2026-12-14: "I want to build a CRM for my small business. I run a small
consultancy, that also does some software on the side", with pipelines per business line, consulting
and SaaS, inbound and outbound, "AI native, so an Agent should be able to do via MCP or tools the same
things that a human can do", Pipedrive-like UX. Later: "I think we need a small team. And I might sell
it." "SaaS: both, different products." Agents: "bring your own agent". Outreach: "DACH has strict rules
against cold emailing, so we should never cold email clients in these countries, but it's ok for other
locales (as we verify them)."

## Decision

The spec cites these by number.

- **D1** Multi-tenant from day one; small teams; may be sold as a hosted SaaS.
- **D2** People and organisations are global per workspace; the status per business line lives on the
  Relationship.
- **D3** The pipeline's motion type decides deal fields and value (consulting, SaaS sales-led, generic);
  product-led SaaS arrives through ingest.
- **D4** No LLM in the CRM; bring your own agent via MCP/REST; policy enforced by the server
  (auto/propose/deny).
- **D5** All changes go through a server-side command layer that writes an append-only event log.
- **D6** Clients (web, CLI) are thin and generated from the API spec; server code is never distributed in
  clients ("we don't want the SaaS server to be in the cli tool we distribute to clients").
- **D7** Go server, TypeScript/React SPA, Postgres; one binary on a VPS with Docker Compose.
- **D8** Email/calendar sync after v0.1; outbound in v0.1 is lists, logged touches and agent drafts.
- **D9** Custom fields are in v0.1: typed, per entity type, for the workspace or one business line.
- **D10** Billing for the hosted product waits until there is a customer.
- **D11** The CLI comes after v0.1, as a separate module generated from the API spec.
- **D12** The `query` tool (read-only SQL over curated views, a restricted role, row-level security, a
  timeout and a row limit) is in v0.1.
- **D13** Erasure redacts personal data in event payloads; events reference entities by id.
- **D14** Won deals stay plain won deals in v0.1; Engagements and Subscriptions come in v0.2.
- **D15** v0.1 reports group by currency, with no FX conversion.
- **D16** Lead scoring: simple built-in PQL rules, plus scores set by agents.
- **D17** Outreach rules by jurisdiction, enforced on the server for people and agents: agents are
  hard-blocked, people can override with a recorded reason; cold outreach is denied until a country is
  verified; DE/AT/CH cold email always denied; the stricter of person and organisation country wins; the
  default rules cover email only.
- Inbound from other apps goes through an API (`capture`, scoped tokens), not a public form endpoint:
  "API is fine so far, as long as we can do it from other apps, and target a pipeline".

## Alternatives turned down

- **Contacts per business line:** the same person is often a consulting customer and a SaaS prospect.
- **An LLM inside the CRM:** cost, data privacy for hosted customers, and lock-in; the user's own agent
  does the reasoning.
- **Prompt- or client-side agent rules:** we don't control the agents that call us.
- **A public form endpoint with publishable keys:** not needed yet; apps call `capture` from their backend.
- **Sending sequences in v0.1:** needs email sync and deliverability work first.
- **Encrypt personal data per subject and destroy the key on erasure:** more moving parts than redaction.
- **Contact basis for the whole workspace:** per business line is the safer reading of consent law.
