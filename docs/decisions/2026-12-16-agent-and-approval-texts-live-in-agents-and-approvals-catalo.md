---
title: Agent and approval texts live in agents and approvals catalogue namespaces; Approvals reuses shared feature pieces
date: 2026-12-16
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [web, web/agents]      # one or two of the spec's areas, e.g. invoicing
spec: [R-5.1.23, R-5.1.24]   # the docs/SPEC.md section(s)
tests: [web/src/i18n/catalogues.test.ts, web/src/features/agents/Agents.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: agents/11
---

## Trigger

Task agents/11 adds Settings › Agents, the Connect guide and the Approvals queue, with a few hundred
texts in 12 languages, and needs a copy field, a shown-once dialog, a revoke confirmation, the access
picker and the change list the timeline already has.

## Decision

- The texts are in two catalogue namespaces of their own, `agents` and `approvals`
  (`web/src/i18n/locales/<locale>/`), registered in `NAMESPACES`; the commands' words ("Move a deal to
  another stage") are in `approvals` under `commands.<command>`, and a command without words shows its
  name. Today's panels and the shell's nav entry keep their texts in `today` and `shell`.
- The screens import the shared pieces from their features rather than copying them:
  `integrations/CopyField` and `ShownOnce`/`RevokeConfirm`, `records/dialogs`, `members/AccessPicker`,
  `timeline/events` (`Changes`), `leads/triage` (`step`, `follow`). Today and Settings › Agents import
  Approvals' hooks and labels (`useProposals`, `RecordLink`, `useCommandWords`).
- A token's Claude Code command and REST example are built by `connectSnippets(origin, token?)` from the
  page's origin, with `/v1/deals` checked against the generated client's paths.

## Alternatives turned down

- One `agents` namespace for both screens: Approvals is open to members and is its own page; keeping
  its texts apart keeps each catalogue the size of one screen, as the other features do.
- Moving CopyField and ShownOnce into the design system first: outside this task's paths; the capture
  token decision (2026-12-15) left them in integrations until a third screen needs them, which this is.
  Worth doing as its own change.
- Command words generated from the command names on the server: the server keeps no user-facing words
  (R-5.2), and the words are written per market.
