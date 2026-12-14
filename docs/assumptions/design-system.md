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

## Settled
