---
title: 'Overlay components: modal menus, a provider per tooltip, a confirmation that awaits its action'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [ux]                   # one or two of the spec's areas, e.g. invoicing
spec: [docs/SPEC.md §4.2]    # the docs/SPEC.md section(s)
tests: [web/src/ui/overlay/Dialog.test.tsx, web/src/ui/overlay/Drawer.test.tsx, web/src/ui/overlay/Confirm.test.tsx, web/src/ui/overlay/Menu.test.tsx, web/src/ui/overlay/Toast.test.tsx, web/src/ui/overlay/Popover.test.tsx, web/src/ui/overlay/Tooltip.test.tsx]
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/04
---

## Trigger

Task design-system/04 builds `web/src/ui/overlay/` (docs/proposals/design-system.md §3.2): Dialog,
Confirm, Drawer, Popover, Menu, Tooltip, Toast with `useToast`, "all modal-capable under the nonce". The
proposal names the primitives (Radix) but not how the wrappers behave where Radix leaves a choice.

## Decision

- **Radix packages**, pinned exactly: `@radix-ui/react-dialog` 1.3.4, `react-alert-dialog` 1.2.4,
  `react-popover` 1.3.4, `react-tooltip` 1.4.4, `react-toast` 1.3.4 (MIT, published 2026-12-13, the same
  release family as the primitives already in the lockfile; five packages added, nothing else).
- **Dialog and Drawer share one implementation** (Radix Dialog), differing only in placement: Drawer
  slides from the right (or left, for the shell's phone-width navigation) and is full screen below 48 rem.
  Both mark the panel `aria-modal="true"` besides Radix's hiding of the rest of the page.
- **Menu is modal by default** (`modal` prop to opt out): the page behind is inert and its scroll locked,
  which the per-response CSP nonce (docs/decisions/2026-12-14-a-per-response-csp-nonce-for-style-elements.md)
  now allows. **Popover is non-modal by default** (a filter beside a list should leave the list usable),
  modal on request.
- **Tooltip carries its own `TooltipProvider`** (300 ms delay), so a tooltip works wherever it is placed
  without a provider the shell must remember to mount.
- **Confirm awaits its action:** `onConfirm` may return a promise; the confirmation stays open with a
  busy confirm button (and Cancel and Esc disabled) until it settles; fulfilled closes it, rejected leaves
  it open for the caller's inline error and another try. The focus starts on Cancel (Radix's default).
- **Toasts:** one `ToastProvider` around the app holds them; `useToast()` offers `success` and `info`
  only (errors stay inline), each announced politely (`type="background"`, `aria-live="polite"`), gone
  after 5 s unless hovered or focused, at most three at once; `useToast` outside a provider throws.

## Alternatives turned down

- A `TooltipProvider` mounted once by the shell: one shared delay across tooltips, but any tooltip
  outside it (a test, a later screen mounted elsewhere) throws at render.
- Menus non-modal as before (the shell's menus were `modal={false}` only because of the CSP): the APG
  menu button pattern expects the page to be inert while the menu is open, and the nonce removed the reason.
- Confirm closing at once and leaving the outcome to a toast or the page: a failed revoke would then be
  reported away from the action it belongs to (errors stay inline beside what failed, §3.2).
- An `error` toast tone: the proposal keeps errors inline (§3.2).
- sonner for toasts: turned down in the proposal (§4, injects its own `<style>`).

## Conventions taken during the build

- The close cross is drawn in `web/src/ui/overlay/CloseGlyph.tsx` in lucide's grid, because
  `web/src/ui/base/Icon.tsx` (outside this task) does not export lucide's `X`; the submenu arrow is
  Icon's `ChevronDown` turned. Replace both with Icon exports when `ui/base` next changes.
- Texts of the overlays (`Close`, `Dismiss notification`, the notifications region and the announcement
  prefix) are under `common:ui.*`, as docs/assumptions/design-system.md#a19 settled for `ui/base`.
