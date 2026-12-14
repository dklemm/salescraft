---
title: 'Foundation answers: workspace creation, email, routing, MFA, line access'
date: 2026-12-14
kind: product                # product | technical
decided-by: people           # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [tenancy, auth]        # one or two of the spec's areas, e.g. invoicing
spec: ["2", "3.1", "4.5"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: docs/proposals/foundation.md # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

The foundation proposal's questions Q1–Q6 (docs/proposals/foundation.md). Wille Faler, 2026-12-14:
"accept with recommendations, just build it all and verify." Q5–Q6 came from: "we should probably allow
inviting users restrictively, such that they only have access to one product line etc, or multiple, or all."

## Decision

1. Workspaces are created by an admin command on the server (`crmd admin create-workspace`); no public
   self-serve signup in v0.1.
2. Invites and password resets are sent by email over SMTP.
3. Hosted: the workspace comes from the subdomain. Self-hosted: a single-workspace mode set by config.
4. No MFA in v0.1; TOTP comes later with OIDC/SSO.
5. Access is restricted by business line only; per-product access means a line per product.
6. "All lines" is a setting on the membership or invite and includes lines created later.

## Alternatives turned down

- **Public signup now:** not needed until the product is sold.
- **No email, links passed on by admins:** clumsy, and password reset needs email anyway.
- **Workspace in the path:** avoids a wildcard certificate but makes URLs worse; subdomains are the norm.
- **TOTP now:** more work in the foundation than its value for a small first team.
- **Access per product:** a second dimension of access for little gain; lines can be split finely.
- **"All" as an explicit list:** new lines would silently be hidden from people meant to see everything.
