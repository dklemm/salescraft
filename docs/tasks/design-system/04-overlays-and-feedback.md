---
title: Overlays and feedback
proposal: docs/proposals/design-system.md
status: built                # draft | ready | building | built | blocked | dropped
owns: [web/src/ui/overlay/, web/package.json, web/package-lock.json, web/src/i18n/locales/, docs/SPEC.md] # the paths this task changes; nobody else edits them meanwhile
depends-on: [design-system/02, design-system/03] # task ids (<proposal>/<NN>) that must be done first
exclusive: no                # yes: runs alone (renames across the code, dependency upgrades)
spec: []                     # the docs/SPEC.md section(s)
acceptance: [web/src/ui/overlay/Dialog.test.tsx, web/src/ui/overlay/Drawer.test.tsx, web/src/ui/overlay/Confirm.test.tsx, web/src/ui/overlay/Toast.test.tsx, web/src/ui/overlay/Menu.test.tsx] # the tests or spec rules that show it works
tracker:                     # the issue in the team's tracker, if any (e.g. LIN-412)
started: '2026-12-15T00:47:53.969Z'
base: 763735f409623e02a85b8df8689e44a52acbb5c2
built: '2026-12-15T00:59:33.032Z'
built-tree: fde7d1e230c8c5bed04b2a7052b4d828bd74d6f3
units: [dependencies, web-i18n, web-ui]
blocked-by:
---

## Brief

Step 4 of the `design-system` proposal (docs/proposals/design-system.md §6), estimated 1 day:

Overlays and feedback: Dialog, Confirm (alert dialog), Drawer, Popover, Menu, Tooltip, Toast with `useToast`, all modal-capable under the nonce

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

- `web/src/ui/overlay/Dialog.test.tsx`
- `web/src/ui/overlay/Drawer.test.tsx`
- `web/src/ui/overlay/Confirm.test.tsx`
- `web/src/ui/overlay/Toast.test.tsx`
- `web/src/ui/overlay/Menu.test.tsx`

Plus the tests docs/proposals/design-system.md §5 assigns to this step.

## Built

<!-- Filled in while building: conventions taken without asking, and each assumption made where the
spec was silent (its item in docs/assumptions/), so they can be confirmed or changed. -->

- Built in `web/src/ui/overlay/` (barrel `index.ts`): Dialog, Drawer and DialogClose (one Radix Dialog
  implementation), Confirm (Radix AlertDialog), Popover, Menu (+ MenuItem, MenuLabel, MenuSeparator,
  MenuRadioGroup/MenuRadioItem, MenuCheckboxItem, MenuSub), Tooltip, ToastProvider + `useToast`.
  Dependencies pinned: @radix-ui/react-dialog 1.3.4, react-alert-dialog 1.2.4, react-popover 1.3.4,
  react-tooltip 1.4.4, react-toast 1.3.4 (MIT). Texts under `common:ui.*` (close, dismissNotification,
  notification, notifications) in the 12 locales, as A19.
- Decision: docs/decisions/2026-12-15-overlay-components-modal-menus-a-provider-per-tooltip-a-conf.md.
- Assumptions reported to the workflow: Confirm awaits a promise from its action (busy, open on failure);
  toasts last 5 s, at most 3 at once; Menu modal and Popover non-modal by default; the close cross drawn
  locally because ui/base/Icon.tsx does not export lucide's X; the toast announcement prefix
  ("Notification:") and the region label ("Notifications (F8)").
- Spec: §4.2 (Web) describes the overlays.
- Found outside this task: Radix Select's viewport (`web/src/ui/base/Select.tsx`) renders an inline
  `<style>` element without the nonce prop, which the strict `style-src` blocks in production. Fixed in the review loop: the viewport now takes the nonce from `get-nonce` (test in `Select.test.tsx`).
