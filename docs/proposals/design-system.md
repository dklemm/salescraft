---
title: Design system (tokens, components, shell, light and dark) and the browser end-to-end suite
status: accepted             # proposal | accepted | building | built | dropped
date: 2026-12-14
area: [ux, quality]
decisions: [docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md, docs/decisions/2026-12-14-visual-direction-crisp-and-modern-design-system-light-and-da.md]                # the docs/decisions/ files this proposal led to
---

> Points marked *(convention)* are settled here without asking. The
> questions in §Q are the user's call. Statements about laws, standards or third-party behaviour cite a
> source; those marked **(verify)** must be checked against the primary source before the step that
> implements them. The spec and `docs/decisions/` are updated in the build steps, not here.

## Request

Wille Faler, 2026-12-14, after seeing the foundation running: "the look-and-feel is a bit uninspiring. Can
we make it more attractive?", and "build the entire scope of the app, using discipline". He chose the
"Crisp & modern" direction (docs/decisions/2026-12-14-visual-direction-crisp-and-modern-design-system-light-and-da.md:
neutral greys, one confident accent, a tight sans-serif type scale, subtle borders and shadows, dense but
airy tables, a polished kanban board, light and dark themes, built as tokens and shared components and
applied to the existing screens first). This is the first of the five v0.1.0 proposals, accepted with its
recommended answers, the open questions built on the recommendation and listed in
`docs/assumptions/design-system.md` (docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md).

It also brings the browser end-to-end suite (Playwright against the Compose stack, `make e2e`) that
`crm-core`, `inbound`, `agents` and `reports` add their journeys to. The client error endpoint the brief
mentions is already built (`server/internal/httpapi/clienterrors.go`,
docs/decisions/2026-12-14-client-error-reports-go-to-post-v1-client-errors-without-a-s.md); this proposal
only adds one report kind to it (CSP violations, §3.6).

## Summary

- **Tokens** as CSS custom properties (`web/src/ui/theme/tokens.css`): a 12-step neutral grey scale, one
  accent scale, red/amber/green for status, a type scale on Inter (self-hosted variable font), a 4 px
  spacing grid, radii, three shadows, motion, focus ring, z-index. Light and dark from one set of tokens
  through `color-scheme` and `light-dark()`; the theme follows the system, with a switch (System / Light
  / Dark) in the user menu and the command palette, applied before first paint.
- **Shared, accessible components** in `web/src/ui/` on Radix primitives and CSS Modules (no CSS-in-JS,
  no Tailwind): buttons, inputs, selects, checkboxes, radios, switches, form fields, badges, avatars,
  dialogs, confirmations, drawers, popovers, menus, tooltips, toasts, tables, tabs, page headers, empty
  states, skeletons, the command palette with keyboard shortcuts, and kanban primitives (dnd-kit for the
  pointer, a model-based keyboard mover, a "Move to…" menu) ready for `crm-core`'s board.
- **The shell** becomes a left sidebar (workspace, business-line switcher, search ⌘K, navigation with
  icons, user menu), a drawer at phone width; Home becomes a getting-started page instead of an empty one.
  Sign-in, invite, reset and members are rebuilt on the components (invite in a dialog, editing a member
  in a drawer, revoking behind a confirmation, toasts for what succeeded).
- **Dialogs under the strict CSP**: crmd serves `index.html` with a fresh nonce per answer, allowed for
  `<style>` elements only (`style-src 'self' 'nonce-…'`), which Radix's scroll lock uses; no
  `'unsafe-inline'`. This is the "revisit with a nonce when dialogs come" of
  docs/decisions/2026-12-14-embedded-web-app-build-copied-into-server-internal-webui-app.md. CSP
  violations are reported to `POST /v1/client-errors`.
- **Browser end-to-end suite**: `make e2e` builds the image, starts `deploy/compose.yml` with Mailpit
  and an e2e overlay, and runs Playwright in its pinned container on the Compose network (no published
  ports, no bind mounts). Every test fails on a console error or warning, an uncaught page error, a CSP
  violation, a 5xx answer, or an error line in crmd's log. Journeys for every existing screen, axe
  (WCAG 2.2 AA) on every screen in both themes, screenshot baselines of the key screens in light and
  dark, and a cross-browser subset in Firefox and WebKit.
- **Dependencies** (all pinned exactly, chosen in §4): Radix primitives (dialog, alert-dialog, popover,
  select, tabs, tooltip, toast, checkbox, radio-group, switch), `@fontsource-variable/inter`,
  `lucide-react`, `@dnd-kit/core` + `@dnd-kit/sortable` + `@dnd-kit/utilities`, `cmdk`, `get-nonce`;
  dev: `@playwright/test`, `@axe-core/playwright`. A licence allow-list check joins the gate.
- **No data model changes**: no migration, no tenant table, no new command. One additive API change
  (report kind `csp`).
- **Effort**: 12 steps, about 9 days of agent build time, in the order of §6; `crm-core` builds on
  steps 03 to 08 and 11.

## Assumptions

Each is also a question in §Q; the recommended option is what will be built unless answered otherwise.

- The navigation moves from the top bar to a left sidebar, the business-line switcher at its top (Q1).
- The one accent colour is indigo (Q2).
- The theme follows the system unless chosen, and the choice is kept on this browser, not the account (Q3).
- The typeface is Inter, self-hosted (Q4).
- Keyboard: ⌘K / Ctrl+K opens the command palette, `g` then a letter goes to a page, `?` lists the
  shortcuts (Q5).
- `make e2e` runs in CI on every push and pull request, as a job beside the gate (Q6).
- Until `crm-core` brings Today, Home is a getting-started page leading to the first actions (Q7).

## Purpose fit

Serves "the team uses it daily instead of Pipedrive or spreadsheets" (SPEC §0): the product owner found
the current screens uninspiring, and a CRM is a tool people sit in all day; Pipedrive's UX is the model
(§5.1). "Keyboard first: command palette, quick add, shortcuts" and "usable at phone width" (§5.1) are
built here as shared parts, so every later screen gets them for free. The e2e suite is what lets the
later proposals claim their screens work in a real browser. Touches no non-goal; "Mobile apps" stays a
non-goal (the sidebar becomes a drawer on a phone; no app).

## 1. Current state

- **Styles:** one global stylesheet, `web/src/index.css` (≈300 lines): seven colour variables, the system
  font stack, class names per screen (`.auth`, `.topbar`, `.card`, `.row`, `.menu`, …), light only, no
  tokens for type, spacing, radius or shadow.
- **Components:** `web/src/ui/` holds `Field.tsx` (labelled input), `messages.tsx` (`ErrorMessage` with
  `role="alert"`, `Notice` with `role="status"`, error texts by problem code), `ErrorBoundary.tsx`,
  `people.ts` (`displayName`). Screens use raw `<button>`, `<input>`, `<select>`, `<ul className="rows">`.
- **Shell:** `web/src/features/shell/Shell.tsx`: a top bar with workspace name, `LineSwitcher` (Radix
  dropdown, `modal={false}`), Home and Members links, `UserMenu` (email, language, sign out). Home says it
  is empty (`Shell.tsx:42`).
- **Screens:** `features/auth/` (Login, ForgotPassword, SetPassword in two modes, AcceptInvite,
  AuthLayout); `features/members/` (Members list with inline editor, InviteForm inline, AccessPicker,
  open invitations with revoke). Spec R-5.1.1 to R-5.1.3.
- **Router:** `web/src/app/router.tsx`, a small History-API router (decision
  docs/decisions/2026-12-14-web-app-tooling-typescript-5-9-eslint-10-with-a-jsx-a11y-pee.md);
  `crm-core` may replace it when detail routes come.
- **CSP:** `server/internal/webui/webui.go:42`: `style-src 'self'`, `font-src 'self'`, no
  `'unsafe-inline'` (R-4.2.3); `index.html` cached `no-cache` with an ETag (R-4.2.2). Menus are
  non-modal because Radix's modal scroll lock (react-remove-scroll → react-style-singleton) injects a
  `<style>` element; no dialog exists (docs/assumptions/foundation.md#a52: "revisit with a nonce when
  dialogs come"). `react-style-singleton` already sets `nonce` from `get-nonce` when one is set
  (`web/node_modules/react-style-singleton/dist/es2015/singleton.js:7`).
- **Client errors:** built: `POST /v1/client-errors` with kinds `render|unhandled|network`
  (`server/internal/httpapi/clienterrors.go:25`), `web/src/api/report.ts`, the error boundary, tests.
- **Tests:** Vitest + Testing Library in jsdom, fake fetch (`web/src/test/fakeApi.ts`), every console
  error or warning fails a test (`web/src/test/setup.ts`), coverage 80 %. No browser tests. `make smoke`
  (`scripts/smoke.sh`) drives the Compose stack over HTTP with curl; `scripts/compose.sh` pins Compose;
  `deploy/compose.smoke.yml` publishes ports for it; Mailpit runs under the `smoke` profile.
- **Dependencies:** policy "every dependency MIT, Apache-2.0 or BSD-3-Clause", pinned exactly,
  `ignore-scripts`, `engine-strict` (web tooling decision); no check enforces the licences.
- **Missing:** tokens, themes, a typeface, every component above, icons, the command palette,
  shortcuts, drag and drop, toasts, dialogs, a browser test suite.

## 2. Requirements and sources

- **WCAG 2.2 level AA** (W3C Recommendation, 2023-10-05) **(verify)**: 1.4.3 text contrast ≥ 4.5:1
  (≥ 3:1 for large text), 1.4.11 non-text contrast ≥ 3:1 (borders of inputs, focus ring, icons that
  carry meaning), 1.4.12 text spacing, 1.4.10 reflow at 320 CSS px, 2.1.1 keyboard, 2.4.7 focus
  visible, 2.4.11 focus not obscured (minimum), 2.5.7 dragging movements (a single-pointer alternative
  to drag: the "Move to…" menu), 2.5.8 target size ≥ 24 × 24 px, 4.1.3 status messages.
- **WAI-ARIA Authoring Practices** (W3C APG) **(verify)**: dialog (modal), alert dialog, menu button,
  listbox and combobox (palette), tabs, disclosure. Radix implements these; the palette follows the
  combobox-with-listbox pattern.
- **CSP Level 3** (W3C) **(verify)**: a nonce source allows `<style>` elements carrying that nonce;
  it does not cover `style="…"` attributes; styles set through the CSSOM (`element.style`, which React
  uses) are not governed by `style-src`. A nonce must be unguessable and fresh for every response
  (at least 128 bits of randomness).
- **CSS:** `color-scheme` and `light-dark()` (CSS Color 5; Baseline 2024) **(verify)**;
  `prefers-color-scheme`, `prefers-reduced-motion`, `pointer: coarse` (Media Queries 5).
- **Inter**, SIL Open Font License 1.1: bundling and redistributing with software is allowed; the
  copyright notice and licence must accompany the font (OFL text and FAQ) **(verify)** whether the
  font file's own metadata suffices or a notice file is needed.
- **Playwright in Docker:** the `@playwright/test` version must equal the image's Playwright version,
  whose browsers it drives (playwright.dev, "Docker") **(verify)** the image's Node version.
- **dnd-kit:** keyboard sensor, screen reader instructions and announcements (docs.dndkit.com,
  "Accessibility") **(verify)**.
- **User expectations:** Linear/Attio-class polish (the decision); every screen leads somewhere (no dead
  ends, empty states with the first action); keyboard first (§5.1); works at phone width (§5.1).

## 3. Design

### 3.1 Tokens and theme

`web/src/ui/theme/tokens.css` is the one source of visual values *(convention)*; components use only
`var(--…)`. A test fails on colour literals (`#…`, `rgb(`, `hsl(`, `oklch(`) in any `.css` file but
`tokens.css`.

- **Colour:** neutral `--gray-1 … --gray-12` (backgrounds 1–2, component backgrounds 3–5, borders 6–8,
  solid 9–10, text 11–12, the Radix Colors step semantics, our own values), accent `--accent-1 … 12`
  (indigo, Q2), and `--red-*`, `--amber-*`, `--green-*` (steps 3, 9, 11 only). Each is
  `light-dark(<light>, <dark>)`; `:root { color-scheme: light dark }`, and `[data-theme=light|dark]` on
  `<html>` pins `color-scheme` to one. Semantic aliases components use: `--bg`, `--bg-subtle`,
  `--bg-raised`, `--fg`, `--fg-muted`, `--border`, `--border-strong`, `--accent`, `--accent-fg`,
  `--danger`, `--warning`, `--success`, `--focus-ring`.
- **Type:** Inter variable (`@fontsource-variable/inter`, latin and latin-ext subsets only: all 12
  locales are Latin script), fallback the system stack. Scale 12 / 13 / 14 (body) / 16 / 20 / 24 / 30
  px, weights 400 / 500 / 600, line heights 1.25–1.5, slight negative tracking from 20 px up,
  `font-variant-numeric: tabular-nums` in tables, numbers and money.
- **Space** 4 px grid (`--space-1` = 4 px … `--space-12` = 48 px); **radius** 4 / 6 / 8 / 12 px;
  **shadow** `--shadow-1..3` (layered, low opacity; in dark, borders carry elevation and shadows
  deepen); **motion** 120 / 180 / 240 ms ease-out, all transitions off under `prefers-reduced-motion`;
  **z-index** base / sticky / overlay / modal / toast / tooltip.
- **Density:** controls 32 px tall, table rows 36 px; under `pointer: coarse`, 40 px controls and
  44 px rows (meets 2.5.8 with room).
- **Focus:** `:focus-visible` gets a 2 px `--focus-ring` with 2 px offset, ≥ 3:1 against both themes'
  backgrounds (pinned by the contrast test).

**Theme switch** (`web/src/ui/theme/theme.ts`): `system | light | dark`, kept in `localStorage`
(`crm.theme`, Q3), like the pre-sign-in locale (R-5.2.1). `system` sets no `data-theme`, so the CSS
follows the operating system live. To avoid a flash of the wrong theme, `web/public/theme.js` (a file
of its own, not inline: the CSP) runs from `<head>` before the stylesheet and sets `data-theme` from
storage; `theme.ts` and `theme.js` share the rule, pinned by a property test that runs both on arbitrary
stored values (anything unknown is `system`).

### 3.2 Components (`web/src/ui/`)

CSS Modules beside each component (`Button.tsx` + `Button.module.css`), Vite's own, no dependency
*(convention)*. Components take `children`, translated labels from the caller, and forward refs and
`aria-*`; they hold no business logic and call no API (CLAUDE.md "Clients contain no business logic").
Texts of their own (Close, Loading, Show password, keyboard instructions) come from a new `ui`
catalogue namespace in all 12 locales.

- **`ui/base/`** (step 03): `Button` (primary, secondary, ghost, danger; sm/md; `loading` keeps its
  width and sets `aria-busy`), `IconButton` (needs a label), `TextInput`, `PasswordInput` (show/hide),
  `Textarea`, `Select` (Radix Select), `Checkbox`, `RadioGroup`, `Switch`, `FormField` (label, hint,
  error wired with `aria-describedby` and `aria-invalid`; replaces `ui/Field.tsx`), `Badge` (neutral,
  accent, success, warning, danger), `Avatar` (initials from the display name by grapheme, via
  `Intl.Segmenter`), `Kbd`, `Spinner`, `Card`, `Icon` (re-exports the lucide icons the app uses, one
  place to swap the set).
- **`ui/overlay/`** (step 04): `Dialog` (title required, focus trapped and returned, Esc, scroll lock),
  `Confirm` (Radix AlertDialog: destructive actions, the action named on the button), `Drawer` (a
  dialog sliding from the right; full screen at phone width), `Popover`, `Menu` (the styled dropdown;
  modal menus become possible), `Tooltip` (for icon buttons; never the only carrier of information),
  `Toast` (Radix Toast, a `useToast()` hook, `aria-live` polite, success and info only; errors stay
  inline beside what failed, as now).
- **`ui/data/`** (step 05): `Table` (semantic `<table>`, sticky header, sort affordance driven by the
  caller, row actions, optional selection with checkboxes, a loading skeleton, and below 40 rem each
  row stacks into a labelled card, as the members list does now), `Tabs`, `PageHeader` (title,
  description, actions), `EmptyState` (icon, title, one sentence, the primary action), `Skeleton`,
  `DescriptionList`.
- **`ui/kanban/`** (step 06): `Board`, `Column` (header with a slot for totals and weighted totals,
  `crm-core` fills it), `Card`. Pointer drag through `@dnd-kit/core` + `@dnd-kit/sortable`. Keyboard
  moves do not use dnd-kit's geometry: with a card focused, Space or Enter picks it up, arrows move it
  between positions and columns computed from the board's model, Space drops, Esc cancels, each step
  announced in a live region (translated). Every card also has a "Move to…" menu (WCAG 2.5.7, touch
  screen readers). The board does not change data: `onMove({cardId, toColumn, index})` returns a
  promise; `useOptimisticMove` applies the move locally, rolls back and announces when the promise
  rejects (`crm-core`'s `deal.move` with its version, a conflict among the rejections). The placement
  logic is one pure function, `move(board, intent)`.
- **`ui/command/`** (step 07): `CommandPalette` (`cmdk` inside our `Dialog`): ⌘K / Ctrl+K anywhere,
  a search field, grouped results, Enter runs, Esc closes. A registry
  (`useRegisterCommands(group, commands)`) lets each screen add its commands while mounted; `crm-core`
  adds "New deal", record search results and so on. `useShortcuts` binds key sequences (`g` then a
  letter within 1 s, single keys like `?`), never while typing in an input, textarea, select or
  contenteditable; `?` opens a dialog listing every registered shortcut. Shortcut labels show ⌘ on
  Apple platforms, Ctrl elsewhere.

### 3.3 The shell and the existing screens

- **Shell** (step 08; R-5.1.2 rewritten, Q1): a 240 px left sidebar: the workspace name, the
  business-line switcher right below (as now, "All lines" plus the lines the reader may see), a
  "Search or jump to… ⌘K" button, navigation with icons (Home, Members; `crm-core` adds Today, Deals,
  Leads, People, Organisations; `agents` Approvals and Insights; `reports` Reports: the nav is a list
  in `features/shell/nav.ts` that later proposals extend), and the user menu at the bottom (avatar,
  email, Language ▸, Theme ▸ System/Light/Dark, Sign out). Below 48 rem a slim top bar with a menu
  button opens the sidebar as a drawer. Content: `PageHeader` plus the page, forms at most 40 rem wide,
  tables and boards full width. The toast viewport and the palette live in the shell. Palette commands
  here: go to each page, switch business line, switch theme, change language, sign out.
- **Home** (Q7): "Getting started": invite your team (done when there is another member or an open
  invitation; links to the invite dialog), plus a hint at ⌘K. `crm-core` adds "Create a business line"
  and "Add your first deal" and then puts Today on Home.
- **Not found:** an `EmptyState` with a way home.
- **Pages before sign-in** (step 09): a centred card on `--bg-subtle`, the product's name as a wordmark
  (`common:appName`; the name is still open), `FormField`s, `PasswordInput`, a full-width primary
  button with a loading state, errors announced inline as now. Behaviour as R-5.1.1, unchanged.
- **Members** (step 10): `PageHeader` with an "Invite member" button (owners and admins) opening the
  invite in a `Dialog`; members in a `Table` (avatar and name, email, role `Badge`, lines, an actions
  menu: "Change role and access" opens a `Drawer` with the editor, sent as one `membership.change` with
  the version read, as now); open invitations as a second table or tab with "Revoke" behind a
  `Confirm`; toasts for invitation sent, access changed, invitation revoked. A member who is alone sees
  an `EmptyState` inviting the team. Behaviour as R-5.1.3, unchanged.
- **Clean-up** (step 10): the old global classes leave `index.css` (left: reset and base typography in
  `ui/theme/base.css`); `ui/Field.tsx` is deleted; ESLint `no-restricted-syntax` forbids raw
  `<button>`, `<input>`, `<select>`, `<textarea>` and `<table>` in `web/src/features/**` (components
  only), each with a message naming the component to use.

### 3.4 The CSP nonce (step 02)

- `web/index.html` carries `<meta name="csp-nonce" content="{{CSP_NONCE}}">` *(convention)*. crmd splits
  the built index once at start around the placeholder; each answer of the index gets 16 bytes from
  `crypto/rand`, base64url, written into the meta and the header: `style-src 'self' 'nonce-<n>'`.
  Everything else in the CSP stays as R-4.2.3. Other files (assets, `theme.js`) keep the CSP without a
  nonce (they are no documents).
- The index is answered `Cache-Control: no-store` without an ETag (a nonce must not be reused from a
  cache); R-4.2.2 changes for the index only. A build whose index lacks the placeholder, or has it
  twice, fails crmd's webui tests and makes `Built()` false (the 503 page) rather than serve a page
  whose dialogs break.
- `web/src/app/csp.ts` reads the meta once at start and calls `setNonce` from `get-nonce` (a direct
  dependency, so the version react-style-singleton reads is the one we pin), before the first render.
- The server's inline-code test (`server/internal/webui/inline_test.go`) keeps refusing inline script,
  style elements and style attributes in the built HTML.

### 3.5 API

One additive change: `client_errors.report` gets kind `csp`. The app listens for
`securitypolicyviolation` and reports `{kind: "csp", name: <effective directive>, message: <blocked
URI's origin, or "inline" or "eval">, path}`, at most once per directive and blocked origin per page
load *(convention)*: a CSP violation in production means part of the UI silently does not work. No
other endpoint, command, query or MCP tool changes; this proposal has no writes, so nothing for the
command layer, E11 parity or the agent policy.

### 3.6 Data model

None: no migration, no tenant table, no isolation test to add. The theme choice is a per-browser
preference (Q3); if Q3 is answered "on the account", a later task adds `users.theme` with a
`user.set_theme` command, as `user.set_locale`.

### 3.7 Localisation

New namespace `ui` (component texts, keyboard instructions, kanban announcements, palette placeholders
and groups) and new keys in `shell` (sidebar, theme names, getting started, shortcuts), `members` (dialog
and drawer titles, toasts, empty state) and `auth` (show/hide password), written for each of the 12
markets per CLAUDE.md (formal Sie / vous; de-CH without ß), checked by the existing catalogue parity
tests. Shortcut letters stay the same in every locale (`g h`, `g m`), shown with their localised
labels; ⌘K / Ctrl+K is universal.

### 3.8 Observability

The web app already reports render errors, unhandled errors and non-API network failures; step 02 adds
CSP violations. The e2e suite turns any of these into a failed test: an expected console or crmd error
must be declared by the test that causes it. No personal data in reports (paths are cut before query
and fragment, as now; blocked URIs to their origin).

### 3.9 The browser end-to-end suite (steps 11 and 12)

- **Where:** `web/e2e/` inside the web package *(convention)*: one lockfile, the same strict
  `tsconfig`, ESLint and Prettier; `@playwright/test` and `@axe-core/playwright` as pinned dev
  dependencies; Vitest excludes `e2e/`; jscpd includes it. Tests are `web/e2e/<feature>.spec.ts`; later
  proposals add theirs (`deals.spec.ts`, `leads.spec.ts`, …) and their fixtures.
- **Runner image:** `web/e2e/Dockerfile`, `FROM mcr.microsoft.com/playwright:v<version>-noble@sha256:…`
  (pinned by digest, the version equal to `@playwright/test`'s; a check in `scripts/deploy_test.sh`
  fails when they differ), with Node of `mise.toml`'s version if the image's differs (`engine-strict`)
  **(verify)**, then `npm ci` from the lockfile. The source goes in through the build context and the
  results come out by `docker cp`: no bind mounts, which the rootless daemon resolves on the host
  (.agents/ENVIRONMENT.md).
- **The stack:** `scripts/e2e.sh` (`make e2e`): build the image (or `E2E_IMAGE`), start
  `deploy/compose.yml` + `deploy/compose.e2e.yml` as project `crm-e2e-<run>` with Mailpit (its profile
  list gains `e2e`), single-workspace mode with `CRM_PUBLIC_URL=http://crm.e2e.test:8080` (a network
  alias of crmd; plain HTTP, so cookies are not `Secure`, Origins.Secure), Mailpit as SMTP; create the
  workspace with `crmd admin create-workspace` and hand the set-password link to the runner; run the
  runner on the project's network (nothing published, so it works in the sandbox and in CI alike); copy
  `results/` (HTML report, traces and screenshots of failures, screenshot diffs) to
  `web/e2e/results/` (ignored by git); scan crmd's log for error-level lines; tear down unless
  `E2E_KEEP=1`. `E2E_GREP` narrows the run; `make e2e-update` rewrites the screenshot baselines. The
  helpers `smoke.sh` already has (Compose, project and network names, reaching a container, waiting for
  `/readyz`, creating a workspace, clean-up) move to `scripts/stack.sh`, sourced by both.
- **Fixtures** (`web/e2e/fixtures.ts`): `page` fails the test on any console error or warning, uncaught
  page error, `securitypolicyviolation`, failed same-origin request, or 5xx answer; `owner` (a signed-in
  owner's page), `signedIn(role, lines)` (a member invited through the API and accepted through the
  Mailpit link), `api` (REST commands with the session and CSRF token, for seeding: e.g.
  `business_line.create`), `mailpit` (latest message to an address, its link), `theme(light|dark)`,
  `axe()` (WCAG 2.2 AA tags, zero violations). A harness spec proves each failure condition fails
  (`test.fail()` against a page that logs an error, violates the CSP, gets a 500).
- **Browsers:** Chromium for every journey; Firefox and WebKit for the journeys tagged `@cross`
  (sign-in, palette, a dialog, theme), without screenshots *(convention)*.
- **Journeys** (step 12): set the first password from the link and land on Home; sign in, wrong
  password, sign out; forgot password → Mailpit → reset → sign in; invite a member restricted to one
  line (dialog) → accept in a second browser context → the member's switcher shows only that line;
  change a member's role and access in the drawer; revoke an invitation through the confirmation;
  language to de-CH and back, kept across reload; theme to dark, kept across reload, `data-theme` set
  before first paint; palette: ⌘K, type, Enter navigates, all by keyboard; `g m` goes to Members, `?`
  lists shortcuts; phone width (390 × 844): open the sidebar drawer, navigate, invite; axe on every
  screen in both themes.
- **Visual smoke:** `toHaveScreenshot` baselines (committed under `web/e2e/__screenshots__/`, made in
  the pinned image so fonts and rendering are stable) for sign-in, Home, Members, the invite dialog, the
  member drawer and the palette, in light and dark, at 1280 × 800, plus sign-in and Members at phone
  width; reduced motion, a fixed clock, a small pixel tolerance *(convention)*.
- **CI** (Q6): an `e2e` job in `.github/workflows/check.yml` beside the gate, uploading
  `web/e2e/results/` on failure (the upload action pinned by SHA).

## 4. Options considered

Checked first: `discipline decisions search` for css, theme, dialog, CSP, drag, icons, playwright,
e2e. Relevant: the visual direction (crisp and modern; warm-and-friendly and bold-and-branded turned
down), the embedded web app decision (no `'unsafe-inline'`; nonce when dialogs come), the web tooling
decision (licences, pinning, small router, fake fetch), the client error decision.

**Styling**
- *CSS Modules + custom properties (chosen):* built into Vite, no dependency, plain CSS that reviewers
  read, scoped class names, tokens as the one source; theming by `light-dark()` without JS.
- *Tailwind v4 (+ shadcn/ui):* fast to compose and popular, but a build plugin and a second styling
  language, long class strings in JSX that hide design decisions in markup, and shadcn copies code we
  then own anyway. Turned down (E1 few moving parts, E6).
- *Runtime CSS-in-JS (Emotion, styled-components):* injects `<style>` elements at runtime (each needs
  the nonce), costs render time, and is in decline for React 19. Turned down.
- *vanilla-extract:* typed and zero-runtime, but a build plugin for what custom properties already give.

**Component primitives**
- *Radix primitives (chosen):* already the stack (§4.2) and in use; MIT; one package per primitive,
  released together (all current versions published 2026-12-13); WAI-ARIA patterns, focus management.
  Pinned individually as now, so the lockfile holds only what we use; the `radix-ui` umbrella package
  turned down for the same reason.
- *React Aria Components (Adobe, Apache-2.0):* excellent accessibility, including drag and drop, but a
  second primitive family beside Radix, larger. Turned down.
- *Base UI, Ark UI:* younger, would replace the Radix menus already built. Turned down.

**Dialogs under the CSP**
- *A per-response nonce for `<style>` elements (chosen):* keeps `'unsafe-inline'` out; Radix's scroll
  lock reads it through `get-nonce`; costs a cache-less index (a few hundred bytes).
- *`style-src 'unsafe-inline'`:* turned down in the embedded web app decision; the reason (weakens the
  policy for every injected style) still holds.
- *Native `<dialog>` and no Radix Dialog:* no injected style, but Radix Select's scroll lock remains,
  and we would own focus handling and nested-layer logic. Turned down.
- *A style hash:* the injected scroll-lock style contains the measured scrollbar width, so its hash
  changes. Not possible.

**Drag and drop**
- *`@dnd-kit/core` 6.3.1 + `@dnd-kit/sortable` 10.0.0 + `@dnd-kit/utilities` 3.2.2 (chosen):* named in
  the spec (§4.2), MIT, React 19 compatible (peer `>=16.8`), pointer and touch sensors, sortable lists,
  screen reader announcements. Risk: the stable line's last release is 2024-12 (the author works on
  the successor). Mitigation: only `ui/kanban/` imports it, keyboard moves are our own model-based code,
  so a swap touches one folder.
- *`@dnd-kit/react` 0.5.4 (the successor, released 2026-12-12):* active but pre-1.0, its API still
  changing; revisit at 1.0.
- *Pragmatic drag and drop (Atlassian, Apache-2.0):* active and small, but no keyboard dragging (it
  recommends a menu alternative); we would build the keyboard part anyway, and lose sortable helpers.
- *React Aria drag and drop:* accessible, but pulls in the second primitive family.

**Typeface**
- *Inter variable via `@fontsource-variable/inter` 5.3.2 (chosen, Q4):* the archetypal Linear/Attio
  face, tabular figures, covers every character of the 12 locales; OFL-1.1 (font), packaged and
  updated by Fontsource (published 2026-12-12); served by crmd from `/assets/` (`font-src 'self'`); about
  50–70 kB per subset as woff2 **(verify)**, only the latin and latin-ext subsets.
- *System font stack:* zero bytes, but a different look on every platform, weaker on Linux and Windows
  in dense tables.
- *Geist (OFL):* similar, less tested at small sizes in data-dense UIs.
- *Inter from Google Fonts or rsms.me:* a CDN: forbidden by the CSP and the "no CDNs" rule; also sends
  users' addresses to a third party.

**Icons**
- *`lucide-react` 1.91.0 (chosen):* ISC (permissive, MIT-equivalent), about 1,600 consistent 24 px
  outline icons that suit the crisp direction, one component per icon (tree-shaken), released weekly.
  Only re-exported through `ui/base/Icon.tsx`.
- *`@radix-ui/react-icons`:* MIT, 15 px grid, about 300 icons, rarely updated: too few for a CRM.
- *Heroicons (MIT):* about 300, fewer domain icons. *Phosphor (MIT):* larger, six weights we would not
  use. *Tabler (MIT):* comparable to Lucide; Lucide has the larger React ecosystem.

**Command palette**
- *`cmdk` 1.1.1 (chosen):* MIT, the palette behind many Linear-like apps, combobox/listbox semantics,
  fuzzy ranking, keyboard navigation; depends on Radix dialog/primitive/id, which dedupe with ours. Last
  release 2025: small and done rather than abandoned; wrapped in `ui/command/` so it can be replaced.
- *kbar:* heavier, its own provider model, slower maintenance. *Our own:* about 200 lines plus the a11y
  details cmdk has already solved.

**Toasts**
- *Radix Toast (chosen):* same family, swipe and keyboard dismissal, `aria-live`, no injected style.
- *sonner:* nicer defaults, but injects a `<style>` element (a nonce per toast library) and is one more
  family.

**End-to-end**
- *Playwright in its pinned container on the Compose network (chosen):* the browsers pinned with the
  image, no published ports (works in the rootless sandbox), the real image and Compose file as shipped,
  Mailpit for email links; Apache-2.0.
- *Playwright on the host:* browsers downloaded per machine, and the sandbox cannot reach published
  ports. *Cypress:* heavier, weaker multi-tab and multi-browser support. *Vitest browser mode:*
  components only, no server.
- *Hosted visual testing (Chromatic, Percy):* a third party holding screenshots, and a cost. Turned
  down for committed baselines in the pinned image.
- *A top-level `e2e/` package:* a second lockfile and a second lint and TypeScript setup. Turned down.

**Licences.** The web tooling decision allows MIT, Apache-2.0 and BSD-3-Clause. New here: ISC
(lucide-react; permissive), OFL-1.1 (the font, an asset, not code), MPL-2.0 (`@axe-core/playwright`, dev
only and unmodified; `axe-core`, also MPL-2.0, is already in the lockfile through jsx-a11y). Step 01
records the extended allow-list as a decision and adds a check over `package-lock.json` to the gate,
starting from what the lockfile holds today, each non-permissive entry named with its reason.

## 5. Tests and verification

- **Vitest (jsdom), per component:** roles, names and states; keyboard (Tab order, Esc, arrows, Enter,
  Space); focus trapped in and returned from dialogs and drawers; `aria-describedby` / `aria-invalid`
  on fields; loading buttons `aria-busy`; toasts announced; tables stacking with labels; empty states
  rendering their action. Every console error or warning still fails a test.
- **Property tests (fast-check):** the WCAG contrast function (symmetric, in [1, 21], black on white is
  21, equal colours 1); every declared text/background pair of `tokens.css` ≥ 4.5:1 and every border,
  icon and focus-ring pair ≥ 3:1, in both themes (the token file parsed, `light-dark()` split);
  `theme.js` and `theme.ts` agree for any stored string; kanban `move()` conserves the set of cards,
  keeps every other card's relative order, puts the card at the requested index (clamped), and is the
  identity for a no-op; the shortcut sequence matcher (a sequence fires once, only within its window,
  never while typing); avatar initials (never more than two graphemes, never split a grapheme,
  stable for any Unicode name).
- **Go:** `server/internal/webui`: the index answer has a nonce of 22 base64url characters, the same in
  the header and the meta, different on every request (rapid: N requests, N distinct nonces), `no-store`
  and no ETag; assets and `theme.js` unchanged (immutable / ETag); a build without or with two
  placeholders is not served; the inline-code check still passes on the real build. `httpapi`: kind
  `csp` accepted and logged once like the others, unknown kinds 422.
- **No database tests:** no migration and no tenant table in this proposal.
- **End-to-end (`make e2e`):** the harness spec (each failure condition fails), the journeys of §3.9,
  axe on every screen in both themes, screenshot baselines, the `@cross` subset in Firefox and WebKit,
  no unexpected crmd error log.
- **Smoke (`make smoke`):** its "web app is served" step checks the nonce in the CSP header and the
  meta, `no-store` on the index, and that `/assets/` and `/theme.js` are served.
- **Gate:** lint (with the new ESLint restrictions), Vitest with coverage, the licence check, the
  colour-literal test, jscpd over `web/src` and `web/e2e`, the OpenAPI and client regenerated.
- **Review:** the localisation lens on the new catalogue texts; the supply-chain lens on each step that
  adds a dependency; the security lens on step 02.

## 6. Build steps

| # | Step | Owns (paths) | Depends on | Acceptance (test files) | Estimate |
|---|---|---|---|---|---|
| 1 | Tokens and theme: `tokens.css` (grey, accent, status, type, space, radius, shadow, motion, focus, z-index) with `light-dark()`, `base.css`, Inter variable (latin, latin-ext) self-hosted, `theme.ts` + `public/theme.js` (system/light/dark, before first paint), contrast and colour-literal tests; licence allow-list check in the gate and its decision; vendor chunk for the UI libraries | `web/src/ui/theme/`, `web/src/index.css`, `web/src/main.tsx`, `web/public/`, `web/index.html`, `web/package.json`, `web/package-lock.json`, `web/vite.config.ts`, `web/src/test/` | `foundation/10` | `web/src/ui/theme/contrast.test.ts`, `web/src/ui/theme/tokens.test.ts`, `web/src/ui/theme/theme.test.ts`, `web/src/test/licences.test.ts` | 0.5–1 day |
| 2 | CSP nonce for style elements: crmd fills a fresh nonce into the index's meta and the CSP header, index `no-store`; `app/csp.ts` sets it through `get-nonce`; report kind `csp` (server, OpenAPI, client, listener); smoke checks; spec R-4.2.2, R-4.2.3, §5.3 and a decision | `server/internal/webui/`, `server/internal/httpapi/`, `api/`, `web/src/api/`, `web/src/app/`, `web/src/main.tsx`, `web/index.html`, `web/package.json`, `web/package-lock.json`, `scripts/smoke.sh` | `design-system/01` | `server/internal/webui/webui_test.go`, `server/internal/webui/nonce_test.go`, `server/internal/httpapi/clienterrors_test.go`, `web/src/app/csp.test.ts`, `web/src/api/report.test.ts` | 0.5–1 day |
| 3 | Base components: Button, IconButton, TextInput, PasswordInput, Textarea, Select, Checkbox, RadioGroup, Switch, FormField, Badge, Avatar, Kbd, Spinner, Card, Icon (lucide-react); `ui` catalogue namespace in 12 locales | `web/src/ui/base/`, `web/package.json`, `web/package-lock.json`, `web/src/i18n/locales/` | `design-system/01` | `web/src/ui/base/Button.test.tsx`, `web/src/ui/base/FormField.test.tsx`, `web/src/ui/base/Select.test.tsx`, `web/src/ui/base/Avatar.test.tsx` | 1 day |
| 4 | Overlays and feedback: Dialog, Confirm (alert dialog), Drawer, Popover, Menu, Tooltip, Toast with `useToast`, all modal-capable under the nonce | `web/src/ui/overlay/`, `web/package.json`, `web/package-lock.json`, `web/src/i18n/locales/` | `design-system/02`, `design-system/03` | `web/src/ui/overlay/Dialog.test.tsx`, `web/src/ui/overlay/Drawer.test.tsx`, `web/src/ui/overlay/Confirm.test.tsx`, `web/src/ui/overlay/Toast.test.tsx`, `web/src/ui/overlay/Menu.test.tsx` | 1 day |
| 5 | Data display: Table (sticky header, sort affordance, row actions, selection, skeleton, stacking at phone width), Tabs, PageHeader, EmptyState, Skeleton, DescriptionList | `web/src/ui/data/`, `web/package.json`, `web/package-lock.json`, `web/src/i18n/locales/` | `design-system/03` | `web/src/ui/data/Table.test.tsx`, `web/src/ui/data/Tabs.test.tsx`, `web/src/ui/data/EmptyState.test.tsx` | 0.5–1 day |
| 6 | Kanban primitives: Board, Column (totals slot), Card; pointer drag with dnd-kit; model-based keyboard moves with announcements; "Move to…" menu; pure `move()`; `useOptimisticMove` with rollback | `web/src/ui/kanban/`, `web/package.json`, `web/package-lock.json`, `web/src/i18n/locales/` | `design-system/04` | `web/src/ui/kanban/move.test.ts`, `web/src/ui/kanban/Board.test.tsx`, `web/src/ui/kanban/useOptimisticMove.test.tsx` | 1 day |
| 7 | Command palette and shortcuts: `CommandPalette` (cmdk in Dialog), command registry, `useShortcuts` (sequences, not while typing), the `?` overview | `web/src/ui/command/`, `web/package.json`, `web/package-lock.json`, `web/src/i18n/locales/` | `design-system/04` | `web/src/ui/command/CommandPalette.test.tsx`, `web/src/ui/command/shortcuts.test.ts` | 0.5–1 day |
| 8 | Shell: left sidebar (workspace, line switcher, search ⌘K, nav list with icons, user menu with language and theme), drawer at phone width, toast viewport, palette commands, Home getting started, Not found; spec R-5.1.2, new R-5.1.4 (theme) and R-5.1.5 (palette, shortcuts) | `web/src/features/shell/`, `web/src/app/`, `web/src/i18n/locales/` | `design-system/05`, `design-system/07` | `web/src/features/shell/Shell.test.tsx`, `web/src/features/shell/Home.test.tsx`, `web/src/app/App.test.tsx` | 1 day |
| 9 | Pages before sign-in rebuilt on the components: AuthLayout card and wordmark, FormField, PasswordInput, loading buttons; behaviour as R-5.1.1 | `web/src/features/auth/`, `web/src/i18n/locales/` | `design-system/03` | `web/src/features/auth/Login.test.tsx`, `web/src/features/auth/AuthScreens.test.tsx` | 0.5 day |
| 10 | Members rebuilt: PageHeader, Table, invite Dialog, role-and-access Drawer, revoke Confirm, toasts, empty state; then the clean-up: old classes out of `index.css`, `ui/Field.tsx` deleted, ESLint forbids raw controls and tables in `features/`, colour-literal test over all CSS; spec R-5.1.3, R-5.1.6 (design system rules) | `web/src/features/members/`, `web/src/ui/Field.tsx`, `web/src/index.css`, `web/eslint.config.js`, `web/src/ui/theme/`, `web/src/i18n/locales/` | `design-system/04`, `design-system/08`, `design-system/09` | `web/src/features/members/Members.test.tsx`, `web/src/ui/theme/tokens.test.ts` | 1 day |
| 11 | E2E harness: `scripts/stack.sh` shared with `smoke.sh`, `scripts/e2e.sh`, `deploy/compose.e2e.yml`, Mailpit profile `e2e`, runner image (pinned Playwright, version check in `deploy_test.sh`), Playwright config (Chromium; Firefox and WebKit for `@cross`), fixtures (console, page errors, CSP, 5xx, crmd error log, Mailpit, API seeding, roles, axe), the harness spec and a first sign-in journey; `make e2e`, `make e2e-update`; Vitest and jscpd configs; a decision | `scripts/`, `deploy/`, `web/e2e/`, `web/package.json`, `web/package-lock.json`, `web/tsconfig.json`, `web/tsconfig.node.json`, `web/eslint.config.js`, `web/.jscpd.json`, `web/vite.config.ts`, `web/.gitignore`, `Makefile` | `design-system/02` | `web/e2e/harness.spec.ts`, `web/e2e/signin.spec.ts`, `scripts/deploy_test.sh` | 1 day |
| 12 | Journeys, accessibility and visual smoke: auth, invite and accept, member drawer, revoke, language, theme, palette and shortcuts, phone width; axe on every screen in light and dark; screenshot baselines; the CI `e2e` job; spec §6 names `make e2e` | `web/e2e/`, `.github/`, `Makefile` | `design-system/10`, `design-system/11` | `web/e2e/auth.spec.ts`, `web/e2e/members.spec.ts`, `web/e2e/shell.spec.ts`, `web/e2e/palette.spec.ts`, `web/e2e/a11y.spec.ts`, `web/e2e/visual.spec.ts` | 1 day |

Total about 9–10 days. Steps 03, 05, 09 and 11 can start as soon as their dependencies are done; the
shared paths (`web/package.json`, the lockfile, `web/src/i18n/locales/`) make the planner run them one
after another.

## Q. Questions for the user

1. **Where does the navigation go?** Options: (a) a left sidebar (workspace and business-line switcher
   at its top, search ⌘K, pages with icons, your menu at the bottom), a drawer on a phone, as in Linear
   and Attio *(recommended)*, (b) keep the top bar, restyled.
2. **Which accent colour?** Options: (a) indigo, calm and distinct from the red/amber/green status
   colours *(recommended)*, (b) blue, (c) teal/green. One token, cheap to change later.
3. **Where is the theme choice kept?** Options: (a) it follows your system until you choose; the choice
   is kept on this browser (a dark laptop and a light office screen can differ) *(recommended)*, (b) on
   your account, the same on every device (a small server change: `users.theme`, `user.set_theme`),
   (c) always follow the system, no switch.
4. **Which typeface?** Options: (a) Inter, served by the CRM itself (no font CDN), about 100 kB once
   *(recommended)*, (b) each device's system font (nothing to download, a different look per platform).
5. **Which keyboard shortcuts?** Options: (a) ⌘K / Ctrl+K for the command palette, `g` then a letter to
   go to a page (`g h` Home, `g m` Members; later `g d` Deals and so on), `?` for the list
   *(recommended)*, (b) the command palette only.
6. **Does the browser suite run on every push and pull request?** Options: (a) yes, as a CI job beside
   the gate (about 5–10 minutes of runner time per push) *(recommended)*, (b) on demand and before a
   release, like `make smoke`.
7. **What does Home show until the CRM's own views arrive?** Options: (a) a short getting-started list
   (invite your team now; create a business line and add your first deal once `crm-core` lands), then
   Today *(recommended)*, (b) leave it empty until Today exists.

## Q-a. Answers

Wille Faler, 2026-12-14: build all of v0.1.0, proposals "accept with recommendations" (decision
`docs/decisions/2026-12-14-build-all-of-v0-1-0-now-as-five-proposals-accepted-with-the-.md`). Each question is answered with its recommended option, built, and listed in
`docs/assumptions/design-system.md` for Wille to confirm or change by ticking.
1. (a) a left sidebar (workspace and business-line switcher at its top, search ⌘K, pages with icons, your menu at the bottom), a drawer on a phone, as in Linear and Attio
2. (a) indigo, calm and distinct from the red/amber/green status colours
3. (a) it follows your system until you choose; the choice is kept on this browser (a dark laptop and a light office screen can differ)
4. (a) Inter, served by the CRM itself (no font CDN), about 100 kB once
5. (a) ⌘K / Ctrl+K for the command palette, `g` then a letter to go to a page (`g h` Home, `g m` Members; later `g d` Deals and so on), `?` for the list
6. (a) yes, as a CI job beside the gate (about 5–10 minutes of runner time per push)
7. (a) a short getting-started list (invite your team now; create a business line and add your first deal once `crm-core` lands), then Today

## Built
