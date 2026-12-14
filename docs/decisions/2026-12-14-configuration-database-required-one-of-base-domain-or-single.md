---
title: 'Configuration: database required, one of base domain or single workspace, email to stdout without SMTP'
date: 2026-12-14
kind: product                # product | technical
decided-by: together         # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]  # the docs/SPEC.md section(s)
tests: []                    # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: 'foundation#a1'        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Assumptions A1 and A2 of docs/assumptions/foundation.md. Wille Faler, 2026-12-14, on A1: "DB password at
least. We should also allow email to be piped to stdout/logs if we don't have it configured." On A2: "no"
(not always required). On the agent's follow-ups (a public URL for links in self-hosting mode; emails to
plain stdout because they carry tokens; the session key staying required): "ok on all".

## Decision

- Required: `CRM_DATABASE_URL` (and `CRM_DATABASE_OWNER_URL`, pending A8) and `CRM_SESSION_KEY`.
- Exactly one of `CRM_BASE_DOMAIN` (hosted) and `CRM_SINGLE_WORKSPACE` (self-hosting); with
  `CRM_SINGLE_WORKSPACE`, `CRM_PUBLIC_URL` is required and is the origin of links in emails.
- `CRM_SMTP_URL` is optional. Without it crmd warns once at start and writes each outgoing email to stdout
  as plain text, never through the structured logger or OTLP (the links are secrets).
- Read as: "DB password at least" means the database connection is the minimum that is required; the
  session key stays required because sessions can't be signed without it (agreed: "ok on all").

## Alternatives turned down

- **All of database, base domain, SMTP and session key required** (what was built): too strict for
  self-hosting and development.
- **SMTP optional with invites and resets disabled:** leaves no way to onboard without a mail server.
- **Base domain always required:** self-hosters on one workspace shouldn't need a wildcard domain.
- **Emails through the structured logger:** would export invite and reset tokens over OTLP.
