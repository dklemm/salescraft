---
title: Command palette and shortcuts
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/command/, web/package.json, web/package-lock.json, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/04] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/command/CommandPalette.test.tsx, web/src/ui/command/shortcuts.test.ts] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T02:00:13.776Z'
base: a2b38ddf4d672191223d023ca5c9ea0b91aad7f7
built: '2026-12-15T02:13:22.805Z'
built-tree: b10235693d183ce960e43c9bee57ca31936959f1
units: [dependencies, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 7 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 0.5–1 day:

Command palette and shortcuts: `CommandPalette` (cmdk in Dialog), command registry, `useShortcuts` (sequences, not while typing), the `?` overview

The design is in docs/proposals/design-system.md §3 (and §5 for its tests); its §Q-a answers are built as
listed in docs/assumptions/design-system.md. Build exactly this step's part of that design, inside the paths
this task owns; later steps build the rest. Update docs/SPEC.md where the step changes behaviour, with
assumption markers pointing at docs/assumptions/design-system.md#aN for the answers it builds on.

Read first: CLAUDE.md (rules), docs/SPEC.md (the sections this step touches), docs/proposals/design-system.md,
.agents/review-context.md, .agents/ENVIRONMENT.md (sandbox and Docker quirks), and the code of the steps
this depends on. The look follows decision "Visual direction: crisp and modern design system" and, once
built, the design system in web/src/ui/ (tokens and shared components only; no raw controls in
features). Every write is a command; every tenant table has RLS and an isolation test; money is minor
units + currency; national rules are data; 12 locales written for their market. Check every new
dependency (maintained, licence allowed, pinned). Keep `make check` green; never weaken lint or lower
coverage thresholds.

## Tests

- `web/src/ui/command/CommandPalette.test.tsx`
- `web/src/ui/command/shortcuts.test.ts`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- `web/src/ui/command/`: `shortcuts.ts` (the pure sequence matcher and the key helpers), `useShortcuts.ts`,
  `registry.ts` (`useRegisterCommands`, `CommandItem`, `CommandGroup`), `CommandPalette.tsx` (cmdk's
  `Command` inside our `Dialog`), `ShortcutsDialog.tsx` (the `?` overview), `ShortcutKeys.tsx`,
  `CommandProvider.tsx` (`CommandProvider`, `useCommandCenter`), `Command.module.css`, `index.ts`;
  `cmdk` 1.1.1 pinned; texts under `common:ui.command.*` in all 12 locales; docs/SPEC.md §4.2;
  decision docs/decisions/2026-12-15-command-palette-cmdk-inside-our-dialog-one-provider-own-sequ.md.
- Tests: `shortcuts.test.ts` (fast-check: never fires while typing; fires only for a sequence just pressed
  in full, each key in the window; fires once per press of a sequence; nothing after the window; plus the
  key helpers), `CommandPalette.test.tsx` (⌘K / Ctrl+K, focus in the field and back, groups, ranking by
  label and keywords only, Enter / click / arrows / Esc, unregistering, a command opening a dialog,
  StrictMode, the nonce on the scroll lock, `g m`, not while typing, the `?` overview in en-US and de-DE).
- Assumptions (reported to the workflow for docs/assumptions/design-system.md): the palette keeps the
  Dialog's visible title and close button; shortcuts and ⌘K wait while another overlay has the focus,
  ⌘K works from text fields and toggles; matcher rules (shorter sequence wins, a breaking key may start a
  new sequence, Caps Lock ignored); the overview's layout and wording.
