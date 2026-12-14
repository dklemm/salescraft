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

## Settled
