---
title: 'Command palette: cmdk inside our Dialog, one provider, own sequence matcher'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.2]    # the docs/SPEC.md section(s)
tests: [web/src/ui/command/CommandPalette.test.tsx, web/src/ui/command/shortcuts.test.ts]
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/07       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task design-system/07 builds `web/src/ui/command/` (docs/proposals/design-system.md §3.2): "`CommandPalette`
(`cmdk` inside our `Dialog`) ... A registry (`useRegisterCommands(group, commands)`) ... `useShortcuts`
binds key sequences ... `?` opens a dialog listing every registered shortcut." The proposal chose cmdk
(§4) but left open how the pieces fit together and how the palette lives inside a Dialog built for forms.

## Decision

- **cmdk 1.1.1**, pinned exactly (MIT; its Radix dependencies dedupe with ours: one package added). Only
  `ui/command/` imports it. We use cmdk's `Command` (input, list, groups, items, ranking, keyboard
  navigation), not its `Command.Dialog`: the palette is our `Dialog` (size lg), so the focus trap, Esc,
  the press outside and the nonce-carrying scroll lock are the same as every other dialog.
- **Search only what people read:** each item's cmdk value is an opaque unique key (group and id), and
  a custom filter scores only the label and the keywords with cmdk's own `defaultFilter`, so ids and
  other groups' headings never match.
- **One `CommandProvider`** (the shell mounts it, step 08) holds the registry, renders the palette and the
  `?` overview, binds ⌘K / Ctrl+K and every registered shortcut. Two contexts: a stable registry context
  (so a screen registering commands is not re-rendered by registrations) and a `useCommandCenter()`
  context to open the palette or the overview from a button. Registrations are keyed by `useId()` and
  replaced in place, so a screen's group keeps its position when its commands change.
- **Focus:** the palette takes over Radix's mount auto-focus event (`focusScope.autoFocusOnMount`, what
  Radix's `onOpenAutoFocus` is) to start in the search field rather than on the dialog's close button,
  remembers what had the focus, gives it back on close (Radix Dialog returns the focus only to its own
  trigger, and the palette has none), then runs the chosen command on the next tick. A StrictMode
  remount does neither (the dialog is still on the page).
- **Our own sequence matcher** (`shortcuts.ts`, pure, property-tested): keys of a sequence within 1 s of
  each other; fires once on the last key and starts over; a key that leads nowhere may start a sequence
  itself; the shorter of two sequences where one starts the other; nothing while typing (input,
  textarea, select, contenteditable), while an overlay (dialog, menu, listbox) has the focus, with a
  modifier other than Shift, or on key repeats.

## Alternatives turned down

- *cmdk's `Command.Dialog`:* its own Radix dialog, outside our Dialog's styles, nonce wiring and tests.
- *A library for shortcuts (tinykeys, react-hotkeys-hook, hotkeys-js):* another dependency for about 60
  lines; none of them knows our "not inside an overlay" rule, and the matcher needs property tests anyway.
- *Matching on `KeyboardEvent.code`:* layout-dependent (`?` is Shift+/ in the US and Shift+ß in Germany);
  `key` gives the character the person typed, so `?` and the letters work on every layout.
- *A `ui` namespace for the texts:* needs `web/src/i18n/index.ts`, outside the task; `common:ui.command.*`
  as the earlier steps (docs/assumptions/design-system.md#a19).
- *A localised Ctrl label (Strg in Germany):* the proposal settles ⌘K / Ctrl+K as universal (§3.7), and
  the catalogue test refuses messages left in English, which every other market's label would be.

## Conventions taken during the build

- Letters are shown as capitals on their keycaps (`G then M`), the word between them translated.
- Caps Lock is ignored (`G` without Shift counts as `g`); Shift with a letter is another key.
