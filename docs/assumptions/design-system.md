# Assumptions: Design system (tokens, components, shell, light and dark) and the browser end-to-end suite

Proposal: [docs/proposals/design-system.md](../proposals/design-system.md) · its tasks: `discipline tasks list --proposal design-system`

<!-- Questions the spec didn't settle while the proposal was built. Each was built on the recommended option
(ticked), unless it is marked blocking. To answer, tick the question: with the ticked option unchanged it
confirms what was built; tick another option instead (and untick the built one), or "Other:" with a few
words, to have it changed. Agents process answered questions into decisions and move them to Settled.
Reference: /discipline:working, "Deciding, assuming, asking". -->

## Open

- [ ] **A1. Where does the navigation go?** — built (docs/proposals/design-system.md §Q1)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] a left sidebar (workspace and business-line switcher at its top, search ⌘K, pages with icons, your menu at the bottom), a drawer on a phone, as in Linear and Attio _(recommended, built)_
  - [ ] keep the top bar, restyled
  - [ ] Other:

- [ ] **A2. Which accent colour?** — built (docs/proposals/design-system.md §Q2)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] indigo, calm and distinct from the red/amber/green status colours _(recommended, built)_
  - [ ] blue
  - [ ] teal/green. One token, cheap to change later
  - [ ] Other:

- [ ] **A3. Where is the theme choice kept?** — built (docs/proposals/design-system.md §Q3)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] it follows your system until you choose; the choice is kept on this browser (a dark laptop and a light office screen can differ) _(recommended, built)_
  - [ ] on your account, the same on every device (a small server change: `users.theme`, `user.set_theme`)
  - [ ] always follow the system, no switch
  - [ ] Other:

- [ ] **A4. Which typeface?** — built (docs/proposals/design-system.md §Q4)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] Inter, served by the CRM itself (no font CDN), about 100 kB once _(recommended, built)_
  - [ ] each device's system font (nothing to download, a different look per platform)
  - [ ] Other:

- [ ] **A5. Which keyboard shortcuts?** — built (docs/proposals/design-system.md §Q5)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] ⌘K / Ctrl+K for the command palette, `g` then a letter to go to a page (`g h` Home, `g m` Members; later `g d` Deals and so on), `?` for the list _(recommended, built)_
  - [ ] the command palette only
  - [ ] Other:

- [ ] **A6. Does the browser suite run on every push and pull request?** — built (docs/proposals/design-system.md §Q6)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] yes, as a CI job beside the gate (about 5–10 minutes of runner time per push) _(recommended, built)_
  - [ ] on demand and before a release, like `make smoke`
  - [ ] Other:

- [ ] **A7. What does Home show until the CRM's own views arrive?** — built (docs/proposals/design-system.md §Q7)
  Answered with the recommendation when the proposal was accepted (build all of v0.1.0, accept with recommendations).
  - [x] a short getting-started list (invite your team now; create a business line and add your first deal once `crm-core` lands), then Today _(recommended, built)_
  - [ ] leave it empty until Today exists
  - [ ] Other:

- [ ] **A8. How does /theme.js get into the build, given the proposal's hand-written web/public/theme.js fails the gate's lint (ESLint's type-checked rules cannot parse a .js file outside the TypeScript project), and eslint.config.js and the tsconfigs are outside this task's paths?** — built (task design-system/01 · web/vite.config.ts (themeBoot plugin), web/src/ui/theme/boot.ts; decision docs/decisions/2026-12-14-the-theme-s-boot-script-is-built-from-typescript-into-theme-.md)
  This is technical and reversible, and users cannot see it: the built file is still /theme.js, a classic script ahead of the stylesheet.
  - [x] Write the source in TypeScript (web/src/ui/theme/boot.ts) and have a small Vite plugin in vite.config.ts build it into an unhashed dist/theme.js. In development the plugin serves it, and it injects the script first in <head>. A property test pins it to theme.ts. _(recommended, built)_
  - [ ] Keep a hand-written web/public/theme.js and change eslint.config.js so it is linted without type information. That change is outside this task.
  - [ ] Other:

- [ ] **A9. Which licences does the allow-list accept beyond MIT, Apache-2.0 and BSD-3-Clause (the earlier web tooling decision)?** — built (task design-system/01 · web/src/test/licences.ts; docs/decisions/2026-12-14-licence-allow-list-for-the-web-app-s-dependencies-checked-in.md; docs/SPEC.md §4.2)
  The proposal (§4) asks step 01 to start from what the lockfile holds today and give each non-permissive entry a reason.
  - [x] Accept the permissive family for any dependency: MIT, ISC, Apache-2.0, BSD-2-Clause, BSD-3-Clause, 0BSD, BlueOak-1.0.0, CC0-1.0. Name every other licence as an exception for one package, with a reason. Inter is OFL-1.1 and ships. axe-core, @axe-core/playwright and lightningcss* are MPL-2.0, argparse is Python-2.0 and caniuse-lite is CC-BY-4.0; these are allowed for development only. _(recommended, built)_
  - [ ] Keep only the three original licences and add an exception for every other package.
  - [ ] Other:

- [ ] **A10. Should step 01 already add the semantic tokens the later component steps will need? Only steps 01 and 10 own web/src/ui/theme/.** — built (task design-system/01 · web/src/ui/theme/tokens.css)
  Steps 03 to 09 build buttons, badges and dialogs but cannot edit the tokens file.
  - [x] Yes. Add --bg-hover, --bg-active, --accent-hover/-subtle/-text, --danger/--warning/--success with -subtle/-solid/-fg, --scrim, --control-height, --row-height, --font-mono, leading and tracking. Each colour is pinned by the contrast test. _(recommended, built)_
  - [ ] No. Give only the aliases listed in §3.1, and let later steps ask for more.
  - [ ] Other:

- [ ] **A11. Should the colour-literal test cover every stylesheet now, or wait for step 10?** — built (task design-system/01 · web/src/ui/theme/tokens.test.ts, web/src/index.css)
  Step 01 owns index.css, so the old palette can go now. The screens' layout classes stay until step 10.
  - [x] Cover all CSS under web/src except tokens.css now. index.css moves onto the tokens: old variables renamed, shadow and z-index taken from the tokens, reset and typography moved to base.css. _(recommended, built)_
  - [ ] Exclude index.css until step 10 removes the old classes.
  - [ ] Other:

- [ ] **A12. What exact colour values should the light and dark scales use?** — built (task design-system/01 · web/src/ui/theme/tokens.css)
  §3.1 says the values are 'our own'. These can be changed later, cheaply.
  - [x] Use our own values for a cool neutral grey, indigo (#4f46e5 light, #5f5cf0 dark solid) and red/amber/green. Every pair meets WCAG AA in both themes; the closest is light --warning-solid at 3.06:1 on --bg-subtle. _(recommended, built)_
  - [ ] Use Radix Colors' published values. Their step 8 border fails the 3:1 input-border pair, so it would need adjusting anyway.
  - [ ] Other:

- [ ] **A13. What should crmd answer when the built index.html lacks the nonce placeholder, or has it twice?** — built (task design-system/02 · server/internal/webui/webui.go (ServeHTTP default case); nonce_test.go TestIndexWithoutOnePlaceholderIsNotServed)
  The proposal says such a build is not served and Built() is false, but not what the 503 says. The distinct message tells an operator the real cause.
  - [x] A 503 with its own message naming the placeholder and saying to fix web/index.html. crmd's start-up warning names the same cause (added by the review loop, server-core#1). _(recommended, built)_
  - [ ] The same 503 'run make build-web' message as for a missing build.
  - [ ] Other:

- [ ] **A14. How is a blocked URL reported when it has no origin or is not a URL?** — built (task design-system/02 · web/src/api/report.ts blockedOf / violationReport)
  The proposal's §3.5/§3.8 says origin, 'inline' or 'eval' and no personal data, but does not cover data:/blob:/empty values. Reporting less keeps personal data out.
  - [x] The scheme when the URL has no origin (data:, file:). A lowercase browser keyword as given (inline, eval, wasm-eval). 'unknown' for anything else. The directive falls back to 'unknown' when empty. _(recommended, built)_
  - [ ] Report the raw blockedURI, truncated.
  - [ ] Other:

- [ ] **A15. Should csp.ts accept any meta value as the nonce?** — built (task design-system/02 · web/src/app/csp.ts readNonce)
  Vite's dev server sends no CSP and does not fill the placeholder. Setting a nonce of '{{CSP_NONCE}}' would be harmless but meaningless.
  - [x] Only a value matching the CSP base64-value grammar, so the literal {{CSP_NONCE}} served by Vite's dev server sets nothing. _(recommended, built)_
  - [ ] Any non-empty value.
  - [ ] Other:

- [ ] **A16. How does the index-page answer treat conditional and range requests?** — built (task design-system/02 · server/internal/webui/webui.go serveIndex)
  Each answer carries a fresh nonce, so a partial or conditional answer of an earlier page makes no sense. The proposal only says no-store and no ETag.
  - [x] It ignores If-None-Match and Range, always answers 200 with Content-Length, and sends no body to HEAD. _(recommended, built)_
  - [ ] It still honours ranges through http.ServeContent.
  - [ ] Other:

- [ ] **A17. E9: every CSP violation a browser reports, including ones caused by browser extensions, is logged at error level** — built (server/internal/httpapi/clienterrors.go:28)
  Review (behaviour): Every accepted client report, kind csp now included, is logged at error level (SPEC §5.3: 'logs each report once at error level'). Browser extensions (dark-mode tools, Grammarly, password managers) commonly inject <style> elements or inline styles into the page. Under the strict style-src these fire securitypolicyviolation events, which web/src/app/csp.ts forwards with no filtering. The result is an error log line per affected user per page load for something that is not a failure of ours. CLAUDE.md 'Observable, with quiet logs' says error level is only for real failures. With that noise in the log, a real violation (our own <style> blocked because the nonce broke) gets lost. The spec settles the level for client errors in general, but it was written before csp joined the kinds and does not say whether a CSP violation, which may come from outside our code, is an error-level failure.
  - [x] Keep error level for csp. In web/src/api/report.ts or csp.ts, filter out violations whose SecurityPolicyViolationEvent.sourceFile or blockedURI uses a browser-extension scheme, add a test for that filter, and note it in SPEC §5.3. Violations from our own origin stay error-level failures. _(recommended, built)_
  - [ ] Current: log every csp report at error level, like render/unhandled/network
  - [ ] Log kind csp at warn level on the server, keeping error level for the other kinds
  - [ ] Keep error level, but have the client drop violations whose sourceFile or blocked URL is a browser-extension scheme (chrome-extension:, moz-extension:, safari-web-extension:) before reporting
  - [ ] Other:
  <!-- review: {"file": "server/internal/httpapi/clienterrors.go", "lens": "behaviour", "title": "E9: every CSP violation a browser reports, including ones caused by browser extensions, is logged at error level", "unit": "server-core"} -->

- [ ] **A18. E9: CSP violations caused by browser extensions are reported and logged at error level like the app's own** — built (web/src/app/csp.ts:33)
  Review (behaviour): listenForViolations forwards every `securitypolicyviolation` event to POST /v1/client-errors, and the server logs each one at error level (SPEC §5.3). Extensions that inject `<style>` or inline script into pages (Dark Reader, Grammarly, password managers) are blocked by the page's strict CSP. That fires violations such as `style-src-elem` / `inline` whose `sourceFile` is a `chrome-extension://` or `moz-extension://` URL. Each page load by each user who has such an extension then writes an error log for something that is not a failure of ours. CLAUDE.md says error level is for real failures only. The app's own `error` listener already drops this kind of foreign noise (a cross-origin "Script error.", the ResizeObserver warning). Neither SPEC §5.3 nor docs/decisions/2026-12-14-a-per-response-csp-nonce-for-style-elements.md says whether violations from outside the app's own code count. A report that only says `inline` cannot be told apart from the app's own regression, so the log loses its signal.
  - [x] Drop violations whose `sourceFile` has a non-http(s) scheme (chrome-extension:, moz-extension:, safari-web-extension:). Add `sourceFile` to the `Violation` pick, pin the rule with a test in csp.test.ts, and add a sentence to SPEC §5.3 marked as assumed. _(recommended, built)_
  - [ ] Report every violation, including those whose sourceFile is an extension (current behaviour)
  - [ ] Drop violations whose sourceFile has a non-http(s) scheme (browser extensions) and report the rest
  - [ ] Report them all, but add the sourceFile's scheme or origin to the report so the log can tell them apart
  - [ ] Other:
  <!-- review: {"file": "web/src/app/csp.ts", "lens": "behaviour", "title": "E9: CSP violations caused by browser extensions are reported and logged at error level like the app's own", "unit": "web"} -->

- [ ] **A19. Where do the base components' own texts go, given that a new `ui` namespace needs `web/src/i18n/index.ts` (NAMESPACES and the catalogue test), which no task owns?** — built (task design-system/03 · web/src/i18n/locales/*/common.json (key ui.showPassword); web/src/ui/base/TextInput.tsx (PasswordInput))
  Proposal §3.2/§3.7 names a `ui` namespace. The catalogue test requires the locale files to match NAMESPACES exactly. Later steps (04–07) will need the same choice or an owner for i18n/index.ts.
  - [x] Under a `ui` key in the existing `common` namespace (`common:ui.showPassword`), in all 12 locales. The parity tests cover it, and it can move to its own namespace later. _(recommended, built)_
  - [ ] Add `ui` to NAMESPACES in web/src/i18n/index.ts and use `ui.json` per locale. That edits a file outside this task's paths.
  - [ ] Load a `ui` bundle at runtime from web/src/ui/base/. The catalogue parity tests would not cover it.
  - [ ] Other:

- [ ] **A20. How does a loading Button behave?** — built (task design-system/03 · web/src/ui/base/Button.tsx)
  §3.2 says only 'loading keeps its width and sets aria-busy'.
  - [x] It stays focusable, with aria-busy and aria-disabled. Clicks do not run and do not submit the form. The label stays in place but hidden, so the width holds, and it still names the button. _(recommended, built)_
  - [ ] It is natively disabled while loading. Focus is lost, and screen readers may skip it.
  - [ ] Other:

- [ ] **A21. How is PasswordInput's show/hide button named?** — built (task design-system/03 · web/src/ui/base/TextInput.tsx; common:ui.showPassword)
  The proposal says 'show/hide' without saying how it is exposed to assistive technology.
  - [x] Always 'Show password', with aria-pressed showing its state (the APG toggle-button pattern). There is one catalogue key. _(recommended, built)_
  - [ ] The name switches between 'Show password' and 'Hide password', without aria-pressed.
  - [ ] Other:

- [ ] **A22. How does Avatar read to screen readers, and what initials does it compute?** — built (task design-system/03 · web/src/ui/base/Avatar.tsx, web/src/ui/base/initials.ts)
  §3.2 says only 'initials from the display name by grapheme, via Intl.Segmenter'.
  - [x] It is role=img named by the person's name unless `decorative` (then aria-hidden). A blank name gives a person icon. Initials are the first letter or digit of the first and last words, by grapheme, uppercased unless uppercasing would make more than one grapheme (ß stays ß). _(recommended, built)_
  - [ ] It is always aria-hidden. Its initials are the first two graphemes of the name.
  - [ ] Other:

- [ ] **A23. Browser tags the spec doesn't settle: de-LI gets de-DE (with ß), nn/nn-NO gets en-US** — built (web/src/i18n/locales.ts:55)
  Review (behaviour): R-5.2.1 settles bare de → de-DE, en-AU/NZ/IE → en-GB and no → nb. It does not settle two cases match() handles today. First, a browser asking for de-LI (Liechtenstein, which like Switzerland writes "ss", never "ß") falls through to de-DE, so those users see ß. Second, a browser asking only for nn or nn-NO (Norwegian Nynorsk) matches nothing and gets en-US, though every Nynorsk reader reads Bokmål. Both affect only the pages before sign-in and can be changed later, but they decide which language some users see first.
  - [x] Map de-LI to de-CH and nn/nn-NO to nb, add both to the negotiate table test, and note the mapping in R-5.2.1 as assumed. _(recommended, built)_
  - [ ] Keep the current behaviour: de-LI → de-DE, nn/nn-NO → next preference or en-US
  - [ ] Map de-LI to de-CH and nn/nn-NO to nb (extend the aliases/regional rules, and add cases to the negotiate test table)
  - [ ] Map only de-LI to de-CH
  - [ ] Other:
  <!-- review: {"file": "web/src/i18n/locales.ts", "lens": "behaviour", "title": "Browser tags the spec doesn't settle: de-LI gets de-DE (with \u00df), nn/nn-NO gets en-US", "unit": "web-i18n"} -->

- [ ] **A24. What does Confirm do when its action is a promise?** — built (task design-system/04 · web/src/ui/overlay/Confirm.tsx (confirm); docs/SPEC.md §4.2)
  Proposal §3.2 says only 'destructive actions, the action named on the button' and 'errors stay inline beside what failed'.
  - [x] It stays open with the confirm button busy (Cancel and Esc disabled) until the promise settles. It closes when it fulfils, and stays open when it rejects so the caller's inline error shows and the person can retry or cancel. _(recommended, built)_
  - [ ] It closes at once and the outcome is reported elsewhere (a toast, or the page).
  - [ ] It closes at once, and the caller reopens it on failure.
  - [ ] Other:

- [ ] **A25. How long does a toast stay, and how many show at once?** — built (task design-system/04 · web/src/ui/overlay/Toast.tsx (TOAST_DURATION_MS, MAX_TOASTS); docs/SPEC.md §4.2)
  The proposal says only 'success and info only, aria-live polite'. Both numbers are constants and cheap to change.
  - [x] 5 seconds, paused while pointed at or focused; at most 3 at once, a newer one pushing out the oldest. _(recommended, built)_
  - [ ] Radix defaults: 5 seconds, no limit on how many.
  - [ ] Until dismissed by hand.
  - [ ] Other:

- [ ] **A26. Are menus and popovers modal by default?** — built (task design-system/04 · web/src/ui/overlay/Menu.tsx, web/src/ui/overlay/Popover.tsx)
  The proposal says 'modal menus become possible' but not which is the default. A popover such as a filter should leave the page usable.
  - [x] Menu modal by default (the page inert, its scroll locked under the nonce), with modal={false} to opt out; Popover non-modal by default, modal on request. _(recommended, built)_
  - [ ] Both non-modal by default, as the shell's menus are today.
  - [ ] Both modal by default.
  - [ ] Other:

- [ ] **A27. Where does the close cross of dialogs, drawers and toasts come from, given that ui/base/Icon.tsx (outside this task) does not export lucide's X?** — built (task design-system/04 · web/src/ui/overlay/CloseGlyph.tsx; web/src/ui/overlay/Floating.module.css (.subArrow))
  The rule that lucide is imported only through Icon.tsx is pinned by a test. Nothing users see depends on which option is taken.
  - [x] A local SVG in lucide's grid and stroke (web/src/ui/overlay/CloseGlyph.tsx), to be replaced by Icon's X when ui/base next changes. The submenu arrow is Icon's ChevronDown turned. _(recommended, built)_
  - [ ] Edit ui/base/Icon.tsx to export X and ChevronRight (outside this task's paths).
  - [ ] Import lucide-react directly in overlay (breaks the Icon.test.ts rule).
  - [ ] Other:

- [ ] **A28. What do screen readers hear for toasts: the region's name and the announcement prefix?** — built (task design-system/04 · web/src/ui/overlay/Toast.tsx; web/src/i18n/locales/*/common.json (ui.notification, ui.notifications))
  Radix requires a non-empty announcement label. The French label differs from the English one because it is written for French readers, which also keeps the catalogue's 'not left in English' check passing.
  - [x] The region is 'Notifications (F8)' (fr: 'Notifications (touche F8)'), and each toast is announced as 'Notification: <title> <description>', translated in all 12 locales under common:ui.*. _(recommended, built)_
  - [ ] Radix's English defaults ('Notifications ({hotkey})', 'Notification').
  - [ ] No prefix (an empty label is refused by Radix, so a space or a workaround would be needed).
  - [ ] Other:

- [ ] **A29. What does pressing a sortable column heading ask for?** — built (task design-system/05 · web/src/ui/data/Table.tsx (nextSort); docs/SPEC.md §4.2 data display)
  The proposal says the sort affordance is driven by the caller but does not say how presses cycle.
  - [x] The sorted column flips between ascending and descending; any other column starts ascending. There is no third, unsorted press. _(recommended, built)_
  - [ ] Cycle ascending, then descending, then unsorted (the caller's default order).
  - [ ] Start some columns (dates, numbers) descending.
  - [ ] Other:

- [ ] **A30. What does the header 'select all' checkbox do?** — built (task design-system/05 · web/src/ui/data/Table.tsx (headerState, toggleAll); docs/SPEC.md §4.2)
  Paging and bulk actions arrive with crm-core; the proposal only says 'optional selection with checkboxes'.
  - [x] It selects every row on the table, or clears them when all are already chosen. Chosen rows not on the table (another page) are kept either way. Partly chosen shows a dash. _(recommended, built)_
  - [ ] It always replaces the selection with exactly the table's rows, or none.
  - [ ] It selects every record matching the list, beyond the rows shown (needs a server query).
  - [ ] Other:

- [ ] **A31. How are the stacked cards labelled at phone width, and which column becomes the card's title?** — built (task design-system/05 · web/src/ui/data/Table.tsx, Table.module.css (@media max-width: 40rem))
  The proposal says 'each row stacks into a labelled card, as the members list does now', without settling the mechanism.
  - [x] Each cell but the first carries its column name as real text, hidden on wide screens (the headers do the job there). The first column is the card's title. The header row is hidden on screen but kept for screen readers. _(recommended, built)_
  - [ ] CSS generated content (data-label with ::before), which screen readers read unreliably.
  - [ ] A per-column 'primary' flag to choose the title column.
  - [ ] Other:

- [ ] **A32. How is the actions column's hidden header worded?** — built (task design-system/05 · web/src/i18n/locales/*/common.json (ui.rowActions))
  The catalogue test refuses a French text identical to the English one, and its exception list is in web/src/i18n/catalogues.test.ts, which this task does not own.
  - [x] English 'Row actions' (en-US, en-GB). The other locales keep their short word: Aktionen, Actions, Acciones, Azioni, Åtgärder, Toiminnot, Handlinger, Acties. _(recommended, built)_
  - [ ] English 'Actions', with French added to the catalogue test's same-as-English exceptions (that test file is outside this task's paths).
  - [ ] Other:

- [ ] **A33. Where do the table's own texts go?** — built (task design-system/05 · web/src/i18n/locales/*/common.json)
  This follows the earlier steps' assumption A19 (docs/assumptions/design-system.md#a19).
  - [x] common:ui.* (selectAllRows, selectRow, rowActions), as the earlier steps did under A19. _(recommended, built)_
  - [ ] A new 'ui' namespace (needs web/src/i18n/index.ts, outside this task's paths).
  - [ ] Other:

- [ ] **A34. Where does "Move to <column>" in a card's menu put the card, and does the menu also reorder within a column?** — built (task design-system/06 · web/src/ui/kanban/Card.tsx (the menu); docs/SPEC.md §4.2 kanban paragraph)
  The proposal says every card has a "Move to…" menu but not where the card lands or whether reordering is offered without dragging.
  - [x] At the top of the chosen column (as deal.move does with no neighbour named, R-3.6.3), plus Move up and Move down items so the single-pointer alternative covers reordering too (WCAG 2.5.7) _(recommended, built)_
  - [ ] At the end of the chosen column
  - [ ] Only column moves, with no reordering in the menu
  - [ ] Other:

- [ ] **A35. What puts a card that was picked up by keyboard back where it was?** — built (task design-system/06 · web/src/ui/kanban/Board.tsx (onCardKeyDown, onCardBlur, the pointerdown effect))
  The proposal names only Esc as the cancel key; leaving the card with Tab or the pointer is not settled.
  - [x] Escape, Tab, focus moving to another element, or a pointer press anywhere; a card mounted again in another column during the move does not count as leaving _(recommended, built)_
  - [ ] Escape only (the card stays lifted until it is dropped or Escape is pressed)
  - [ ] Other:

- [ ] **A36. Should the board primitives offer the hooks the deal board needs (opening a card, extra menu items, Won/Lost drop zones), given that crm-core/11 owns only web/src/features/deals/ and cannot edit ui/kanban/?** — built (task design-system/06 · web/src/ui/kanban/Board.tsx (BoardProps), web/src/ui/kanban/Card.tsx)
  crm-core's design (§3) needs Won/Lost drop zones and a way to open a deal, and its task cannot change this folder.
  - [x] Yes: onOpen (a click that is not the end of a drag, and the menu's first item), cardActions (the caller's MenuItems at the end of the card's menu), and zones with onDropInZone (shown while a card is dragged with the pointer) _(recommended, built)_
  - [ ] No: build only what §3.2 lists, and let crm-core/11 ask for a change to ui/kanban later
  - [ ] Other:

- [ ] **A37. Where do the menu button's three dots come from, given that ui/base/Icon.tsx (outside this task) does not export lucide's Ellipsis?** — built (task design-system/06 · web/src/ui/kanban/MoreGlyph.tsx)
  lucide may be imported only through Icon.tsx, and a test enforces that.
  Since design-system/10's review the local glyph is gone: Icon.tsx exports Ellipsis (web/src/ui/base/Icon.tsx) and the card uses `Icon.Ellipsis`.
  - [x] A local SVG drawn in lucide's grid (web/src/ui/kanban/MoreGlyph.tsx), as A27 did for the close cross, to be replaced when Icon.tsx exports Ellipsis _(recommended, built)_
  - [ ] Use Icon's ChevronDown as the menu button's icon
  - [ ] Edit ui/base/Icon.tsx (outside this task's paths)
  - [ ] Other:

- [ ] **A38. Where do the kanban texts go?** — built (task design-system/06 · web/src/i18n/locales/*/common.json)
  Follows docs/assumptions/design-system.md#a19 and #a33.
  - [x] common:ui.kanban.* in all 12 locales, following A19 _(recommended, built)_
  - [ ] A new 'ui' namespace (needs web/src/i18n/index.ts, outside this task's paths)
  - [ ] Other:

- [ ] **A39. Does the palette keep the Dialog's visible title and close button above the search field?** — built (task design-system/07 · web/src/ui/command/CommandPalette.tsx)
  The proposal says cmdk inside our Dialog. The Dialog always shows its title and a close button.
  - [x] Yes: our Dialog as is, titled "Search or jump to", with the close button; the field gets the focus first _(recommended, built)_
  - [ ] Only the search field, with the title hidden from sight (needs a hidden-title option on Dialog in web/src/ui/overlay/, outside this task)
  - [ ] Other:

- [ ] **A40. When do ⌘K / Ctrl+K and the shortcuts act?** — built (task design-system/07 · web/src/ui/command/CommandProvider.tsx, web/src/ui/command/shortcuts.ts (isInOverlay), web/src/ui/command/useShortcuts.ts; docs/SPEC.md §4.2)
  The proposal says "⌘K / Ctrl+K anywhere" and shortcuts "never while typing". It does not cover open overlays or toggling.
  - [x] ⌘K / Ctrl+K works anywhere, text fields included, and pressed again closes the palette; neither it nor the shortcuts act while another dialog, alert dialog, menu or listbox has the focus _(recommended, built)_
  - [ ] ⌘K / Ctrl+K also opens the palette over another open dialog
  - [ ] ⌘K / Ctrl+K is blocked in text fields like the shortcuts
  - [ ] Other:

- [ ] **A41. What exactly counts as a key sequence?** — built (task design-system/07 · web/src/ui/command/shortcuts.ts (createSequenceMatcher, plainKey))
  The proposal gives only "g then a letter within 1 s" and "single keys like ?".
  - [x] Each key within 1 s of the previous one (inclusive); a key that breaks a sequence may start a new one; where one sequence is the start of another, the shorter fires; Caps Lock is ignored, but Shift with a letter is a different key; modifier-only presses are skipped _(recommended, built)_
  - [ ] Stop at the first wrong key and wait for a fresh start; with overlapping sequences, wait for the longer one
  - [ ] Other:

- [ ] **A42. How does the `?` list look, and what does it say?** — built (task design-system/07 · web/src/ui/command/ShortcutsDialog.tsx, web/src/ui/command/ShortcutKeys.tsx, web/src/i18n/locales/*/common.json (ui.command.*))
  The proposal says only "? opens a dialog listing every registered shortcut". Spanish "General" became "Comandos generales" because the catalogue test refuses the English word.
  - [x] A Dialog titled "Keyboard shortcuts" with the hint "They work anywhere on the page, except while you're typing in a field."; groups as h3 headings over description lists; keycaps with capital letters and a translated word between keys ("G then M"); ⌘ or Ctrl the same in every language _(recommended, built)_
  - [ ] Localised modifier names (Strg in Germany): turned down because the proposal says ⌘K / Ctrl+K is universal (§3.7), and the catalogue test refuses messages left the same as English
  - [ ] Other:

- [ ] **A43. Where do the palette's texts go?** — built (task design-system/07 · web/src/i18n/locales/*/common.json)
  Same question as A19, A33 and A38.
  - [x] common:ui.command.* in all 12 locales, as the earlier steps did (A19) _(recommended, built)_
  - [ ] A new 'ui' namespace (needs web/src/i18n/index.ts, outside this task)
  - [ ] Other:

- [ ] **A44. Do shortcuts stop while the focus is on a widget that takes typed text or typeahead (ARIA combobox, such as the Select's button, textbox, searchbox, spinbutton)?** — built (task design-system/07 · web/src/ui/command/shortcuts.ts (isTyping); docs/SPEC.md §4.2)
  The proposal says shortcuts never act 'while typing'. It names no widgets; our Select's trigger is a button with role=combobox that takes typeahead letters, so 'g m' there would both jump in the list and navigate.
  - [x] Yes: input, textarea, select, editable content and ARIA combobox, textbox, searchbox and spinbutton widgets all count as typing _(recommended, built)_
  - [ ] Only native input, textarea, select and editable content count; a focused Select button lets shortcuts through
  - [ ] Other:

- [ ] **A45. Where do the shell's icons (house, users, search, menu) come from, given that ui/base/Icon.tsx, the one place lucide is imported, does not export them and is outside this task?** — built (task design-system/08 · web/src/features/shell/glyphs.tsx)
  The proposal's §3.3 asks for nav with icons; the lint test lets only Icon.tsx import lucide-react.
  - [x] Drawn in web/src/features/shell/glyphs.tsx in lucide's grid and stroke, to move to Icon when it exports them (as ui/overlay/CloseGlyph.tsx did) _(recommended, built)_
  - [ ] Use only the icons Icon already exports (User, Check, ...)
  - [ ] Stop and ask for Icon.tsx to be added to the task's paths
  - [ ] Other:

- [ ] **A46. Where does Home's "Invite your team" step lead, and who sees it?** — built (task design-system/08 · web/src/features/shell/Home.tsx (InviteStep); docs/SPEC.md R-5.1.2)
  §3.3 says it 'links to the invite dialog', which step 10 builds; members may not invite (R-5.1.3).
  - [x] To the members page (/members); shown to owners and admins only, done once someone besides the reader is a member or invited _(recommended, built)_
  - [ ] Straight into the invite dialog (needs the dialog from step 10, not built yet)
  - [ ] Shown to everyone, with a 'ask an owner or admin' note for members
  - [ ] Other:

- [ ] **A47. What else is on Home's getting-started list for now?** — built (task design-system/08 · web/src/features/shell/Home.tsx (PaletteStep))
  §3.3 says 'plus a hint at ⌘K'; the proposal does not say how it looks.
  - [x] A step pointing at the palette with its keys (⌘K / Ctrl+K), with buttons that open the palette and the shortcut list, for everyone _(recommended, built)_
  - [ ] Only the invite step (an empty list for members)
  - [ ] Other:

- [ ] **A48. How do theme, language and business-line choices appear in the palette?** — built (task design-system/08 · web/src/features/shell/ShellCommands.tsx)
  The command palette from step 07 has no nested lists; the proposal lists the commands without saying how.
  - [x] One entry per choice ("Use the dark theme", "Change the language to français", "Switch to Consulting", "Show all business lines"), grouped under Theme, Language, Business line _(recommended, built)_
  - [ ] One entry per setting that opens a sub-list
  - [ ] Other:

- [ ] **A49. Where is a failed language change or sign-out shown, now that both the user menu and the palette can start one?** — built (task design-system/08 · web/src/features/shell/account.tsx (AccountFailure); docs/SPEC.md R-5.1.2)
  Errors stay inline (no error toasts); the palette closes before its command runs.
  - [x] One alert above the page, in the main area, whichever started it _(recommended, built)_
  - [ ] Beside the user menu in the sidebar (hidden at phone width when the drawer is closed)
  - [ ] Other:

- [ ] **A50. What does the Not found page show?** — built (task design-system/08 · web/src/features/shell/NotFound.tsx)
  §3.3 says 'an EmptyState with a way home'; EmptyState offers only h2 or h3 headings.
  - [x] An EmptyState (alert icon, 'Page not found' as its h2, one sentence, a link home), with no h1 _(recommended, built)_
  - [ ] A PageHeader h1 plus the EmptyState
  - [ ] Other:

- [ ] **A51. Wording of the theme choices in languages where 'System' would be the English word** — built (task design-system/08 · web/src/i18n/locales/*/shell.json (theme.system))
  The catalogue test refuses messages left the same as English.
  - [x] sv/nb/da say 'Följ systemet' / 'Følg systemet', de 'Systemeinstellung'; the others their word for 'system' _(recommended, built)_
  - [ ] Allow-list 'System' as the same as English
  - [ ] Other:

- [ ] **A52. An expired, never-accepted invitation marks 'Invite your team' done** — built (web/src/features/shell/Home.tsx:69)
  Review (behaviour): InviteStep counts `invites.data.length > 0` as done. GET /v1/invites returns invitations that are neither accepted nor revoked, expired ones included (SPEC §2, line ~124). Take an owner whose only invitation expired a week ago and was never accepted. Home tells them 'Someone besides you has joined or been invited.', ticks the step, and turns the primary 'Invite people' action into 'See members', although nobody else can get in. R-5.1.2 says the step is 'done once someone besides the reader is a member or invited' (assumed, design-system A46). It does not say whether an expired invitation still counts as 'invited'.
  - [x] Count only invitations that have not expired yet (`expiresAt > now`), so the step goes back to 'to do' when the last invitation lapses. Add a Home test with an expired invitation, and note the rule in R-5.1.2 next to A46. _(recommended, built)_
  - [ ] Count every open invitation, expired ones included (current)
  - [ ] Count only invitations whose expiresAt is still in the future
  - [ ] Count only accepted members (ignore invitations)
  - [ ] Other:
  <!-- review: {"file": "web/src/features/shell/Home.tsx", "lens": "behaviour", "title": "An expired, never-accepted invitation marks 'Invite your team' done", "unit": "web"} -->

- [ ] **A53. What does the sign-in button say while the request runs, now that it is a loading Button?** — built (task design-system/09 · web/src/features/auth/Login.tsx, web/src/features/auth/AuthLayout.tsx (AuthForm), web/src/i18n/locales/*/auth.json)
  §3.3 says only 'a full-width primary button with a loading state'. The old page swapped the label to 'Signing in…'.
  - [x] It keeps its label "Sign in", hidden under the spinner, with aria-busy (as A20's loading Button does). The now unused auth:login.submitting key is removed from all 12 catalogues. _(recommended, built)_
  - [ ] It switches its label to "Signing in…" as before. The width then changes, which is what the loading Button is meant to avoid.
  - [ ] Other:

- [ ] **A54. Where do the links to the other pages before sign-in go, and does a link without a token offer one?** — built (task design-system/09 · web/src/features/auth/AuthLayout.tsx (links prop), AcceptInvite.tsx)
  The design names the card, the wordmark, the fields and the button, but not where the secondary links go.
  - [x] At the foot of the card, centred and small. The accept-invite page with no token still has no link, as before. _(recommended, built)_
  - [ ] Below the card, outside it.
  - [ ] Other:

- [ ] **A55. How are inline errors and the 'link sent' confirmation shown in the card?** — built (task design-system/09 · web/src/features/auth/AuthLayout.tsx (AuthError, AuthAlert, AuthNotice), AuthLayout.module.css)
  §3.3 says only 'errors announced inline as now'.
  - [x] The existing ErrorMessage (role=alert) and Notice (role=status) go inside a tinted box: --danger on --danger-subtle, --success on --success-subtle. Both pairs are already in the contrast test. _(recommended, built)_
  - [ ] Plain coloured text, as before.
  - [ ] Other:

- [ ] **A56. Are the open invitations a second table or a tab beside the members?** — built (task design-system/10 · web/src/features/members/Members.tsx (OpenInvites); docs/SPEC.md R-5.1.3)
  Proposal §3.3 allows either. A separate table keeps both lists in view, and a workspace has only a few invitations.
  - [x] A second table under the members, in its own section headed 'Open invitations' _(recommended, built)_
  - [ ] A tab 'Invitations' beside 'Team'
  - [ ] Other:

- [ ] **A57. When is the 'invite the team' empty state shown?** — built (task design-system/10 · web/src/features/members/Members.tsx; members:list.alone.*; docs/SPEC.md R-5.1.3)
  §3.3 says 'a member who is alone sees an EmptyState inviting the team'. Members can't invite (R-5.1.3), so the state is shown only to those who can act on it.
  - [x] To an owner or admin who is the only member, below the one-row table, with the same 'Invite member' button _(recommended, built)_
  - [ ] To anyone who is the only member, members included (who cannot invite)
  - [ ] Only when there are also no open invitations
  - [ ] Other:

- [ ] **A58. Which global classes stay in index.css after the clean-up?** — built (task design-system/10 · web/src/index.css; web/src/ui/theme/tokens.test.ts; docs/SPEC.md R-5.1.6)
  §3.3 says the old classes leave index.css, but the code that still uses these four is outside this task's paths.
  - [x] Keep .auth, .loading, .error and .notice, which app/App.tsx, ui/ErrorBoundary.tsx and ui/messages.tsx still use (all outside this task); everything else removed _(recommended, built)_
  - [ ] Remove everything and leave those screens unstyled until a later task moves them onto components
  - [ ] Other:

- [ ] **A59. Where does the row menu's three-dots icon come from?** — built (task design-system/10 · web/src/features/members/Members.tsx (MemberTable rowActions))
  Same gap as A37 and A45. Reusing the existing glyph avoids a duplicate.
  Since design-system/10's review the glyph is gone: Icon.tsx exports Ellipsis (web/src/ui/base/Icon.tsx) and the row menu uses `Icon.Ellipsis`.
  - [x] Reuse ui/kanban/MoreGlyph.tsx, imported directly (ui/base/Icon.tsx exports no Ellipsis and is outside this task) _(recommended, built)_
  - [ ] A copy of the glyph in features/members
  - [ ] A text button 'Actions' instead of an icon button
  - [ ] Other:

- [ ] **A60. Is a toast shown when 'Save' in the drawer changes nothing?** — built (task design-system/10 · web/src/features/members/MemberDrawer.tsx (MemberEditor onSubmit))
  A toast saying something was saved when nothing was sent would claim a change that didn't happen.
  - [x] No: nothing is sent and no toast is shown; the drawer just closes _(recommended, built)_
  - [ ] Yes: confirm the save anyway
  - [ ] Other:

- [ ] **A61. How does the invitations table show the expiry?** — built (task design-system/10 · web/src/features/members/Members.tsx (OpenInvites); members:invites.expiresColumn (invites.expires removed))
  The column heading already says 'Expires', and it labels the value when rows stack at phone width.
  - [x] An 'Expires' column with the date alone, or an 'Expired' warning badge _(recommended, built)_
  - [ ] The old sentence 'Expires {date}' in the cell
  - [ ] Other:

- [ ] **A62. What does the invite dialog's description promise?** — built (task design-system/10 · members:invite.description in all 12 locales)
  The 7 days matches R-4.5.10. The text has to change if the expiry period becomes configurable.
  - [x] 'They get an email with a link to join this workspace. The link works for 7 days.' _(recommended, built)_
  - [ ] No description
  - [ ] Other:

- [ ] **A63. Should the browser's own console line for a 4xx answer ("Failed to load resource: ... status of 4xx") fail an e2e test?** — built (task design-system/11 · web/e2e/guard.ts (CLIENT_ERROR_STATUS_LOG))
  The proposal says a test fails on any console error; Chromium and WebKit write such a line for every 4xx answer, including the app's normal signed-out check.
  - [x] No: 4xx answers are outcomes the app expects (signed out at start, a wrong password); 5xx answers still fail by their status _(recommended, built)_
  - [ ] Yes: every console error fails, and each test declares its 4xx lines
  - [ ] Other:

- [ ] **A64. Should requests the page itself aborted (navigation away, React Query cancelling a fetch) count as failed same-origin requests?** — built (task design-system/11 · web/e2e/guard.ts (ABORTED))
  The proposal lists failed same-origin requests without saying what counts as failed.
  - [x] No: ERR_ABORTED, NS_BINDING_ABORTED and "cancelled" are ignored _(recommended, built)_
  - [ ] Yes: every requestfailed event fails the test
  - [ ] Other:

- [ ] **A65. How do crmd error-log lines become test failures, given the runner has no access to the Docker daemon?** — built (task design-system/11 · web/e2e/fixtures.ts, scripts/stack.sh (stack_server_errors), scripts/e2e.sh)
  The proposal says expected crmd errors are declared by the test that causes it, but not how the check works.
  - [x] Tests declare the errors they cause (expectServerError writes markers to a results file); e2e.sh scans crmd's log after the run and fails on undeclared lines and on declared ones never logged _(recommended, built)_
  - [ ] Give the runner the Docker socket or a log-shipping sidecar to check per test
  - [ ] Other:

- [ ] **A66. How is the plain-HTTP test origin (http://crm.e2e.test:8080) handled, since browsers do not treat it as a secure context the way production HTTPS is?** — built (task design-system/11 · web/e2e/playwright.config.ts (chromiumSecure, firefoxSecure), web/e2e/guard.ts (PLAIN_HTTP_ISOLATION_WARNING))
  Without this, the first run failed: Chromium logged that it ignored crmd's Cross-Origin-Opener-Policy header.
  - [x] Chromium and Firefox treat the origin as secure via a launch flag/pref; WebKit's one warning about it is declared for http: origins only _(recommended, built)_
  - [ ] Put HTTPS in front of the stack (Caddy with tls internal), which departs from the proposal's plain HTTP
  - [ ] Ignore the related console messages in every browser
  - [ ] Other:

- [ ] **A67. Where does the owner's first password get set, given there is only one set-password link?** — built (task design-system/11 · web/e2e/owner.setup.ts, web/e2e/playwright.config.ts)
  The link can be used once, and the journey "set the first password from the link and land on Home" has to run before every test that signs the owner in.
  - [x] A setup project (owner.setup.ts) that every browser project depends on; E2E_GREP never filters it out _(recommended, built)_
  - [ ] e2e.sh sets the password through the API, skipping the browser journey
  - [ ] Other:

- [ ] **A68. Should each browser context send its own X-Forwarded-For address so the suite does not share crmd's per-address sign-in (50 per 15 minutes) and report limits?** — built (task design-system/11 · web/e2e/fixtures.ts (clientAddress))
  crmd's ClientIP reads the last X-Forwarded-For entry; without a proxy in the e2e stack, the header is taken as sent.
  - [x] Yes: a random 10.x address per context and per API client, as each person has their own address in production _(recommended, built)_
  - [ ] No: every test shares the runner's address
  - [ ] Other:

- [ ] **A69. Should WebKit tests take automatic failure screenshots?** — built (task design-system/11 · web/e2e/playwright.config.ts (webkit project), web/e2e/harness.spec.ts (test.use screenshot off))
  Found when the crmd log scan failed the run after a WebKit test.
  - [x] No: Playwright injects a <style> to take them, which the CSP blocks and the app reports to crmd; the trace still has screenshots _(recommended, built)_
  - [ ] Yes, and declare the resulting crmd error
  - [ ] Other:

- [ ] **A70. Should the harness spec run in Firefox and WebKit as well as Chromium?** — built (task design-system/11 · web/e2e/harness.spec.ts)
  The proposal lists the harness spec without naming browsers; it adds about 5 seconds.
  - [x] Yes, tagged @cross, so the guard is shown to work in every browser the @cross journeys use _(recommended, built)_
  - [ ] Chromium only
  - [ ] Other:

- [ ] **A71. Does "axe on every screen" also cover crm-core's pages that exist already (Deals, People, Organizations, Settings)?** — built (task design-system/12 · web/e2e/a11y.spec.ts (the Deals, People, Organizations and Settings entries))
  The proposal was written before crm-core built these pages. crm-core/12 adds journeys for them but doesn't mention axe.
  - [x] Yes: they are checked empty, in both themes, in this step's a11y.spec.ts; crm-core/12 checks them with data _(recommended, built)_
  - [ ] No: only the screens the design-system proposal built (pages before sign-in, shell, Home, Members, Not found, overlays)
  - [ ] Other:

- [ ] **A72. Which journeys run in Firefox and WebKit as well (@cross)?** — built (task design-system/12 · the @cross tags in web/e2e/auth.spec.ts, members.spec.ts, palette.spec.ts and shell.spec.ts)
  Proposal §3.9 names "sign-in, palette, a dialog, theme" and leaves the exact set open.
  - [x] Sign-in, the reset through the emailed link, the invite dialog with accepting in a second browser, the palette chord and the palette theme switch, and the theme held across a reload _(recommended, built)_
  - [ ] Only sign-in and the palette
  - [ ] Other:

- [ ] **A73. Are sign-in and Members at phone width pictured in both themes?** — built (task design-system/12 · web/e2e/visual.spec.ts (the 'at phone width' describe))
  §3.9 says "in light and dark ... plus sign-in and Members at phone width" without saying which theme the phone-width pictures use.
  - [x] Yes, light and dark (4 of the 16 baselines) _(recommended, built)_
  - [ ] Light only
  - [ ] Other:

- [ ] **A74. What happens when a page's chunk cannot be loaded (connection lost, or a deploy removed the old hashed file)?** — built (task design-system/13 · web/src/app/lazy.tsx (lazyPage), web/src/ui/ErrorBoundary.tsx; docs/SPEC.md R-5.1.7 (marker docs/assumptions/design-system.md#a74))
  The brief says "handled like a failed request". The spec doesn't say whether to report it or how to recover. A failed dynamic import doesn't tell a lost connection apart from a 404 after a deploy. The spec marker expects this to be added as design-system#a74.
  - [x] Show the network error a failed request shows ("We can't reach the server…"), send no client-error report (as for a request that got no answer, status 0), and try the download again on the next navigation _(recommended, built)_
  - [ ] Reload the whole page automatically once, assuming a new release replaced the chunk
  - [ ] Show the general error and report it to /v1/client-errors as a render failure
  - [ ] Other:

## Settled
