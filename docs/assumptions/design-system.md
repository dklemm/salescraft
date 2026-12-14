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

## Settled
