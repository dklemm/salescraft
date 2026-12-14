---
title: 'Embedded web app: build copied into server/internal/webui, app fallback outside /v1, strict CSP with non-modal menus'
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture, security] # one or two of the spec's areas, e.g. invoicing
spec: ['4.2']                # the docs/SPEC.md section(s)
tests: [server/internal/webui/webui_test.go, server/internal/app/app_test.go, server/cmd/crmd/main_test.go]
superseded-by:               # set later: the file of the decision that replaced it
from: foundation/06          # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task foundation/06: "`server/internal/webui`: embeds `web/dist` (built by `make build-web`) and serves
it with SPA fallback, cache headers and a strict CSP."

## Decision

- **Where the build lives:** `go:embed` cannot reach outside its package, so `make build-web` builds
  `web/` (Vite writes `web/dist`) and copies it into `server/internal/webui/dist`. Only
  `dist/.gitkeep` is committed (a `.gitignore` in the package keeps the build out), so the server
  compiles, lints and tests without Node; such a crmd answers the app's paths with `503` and warns
  once at start (R-4.2.1).
- **Read once at start**, every file into memory with a SHA-256 `ETag`; `http.ServeContent` answers
  `304`, `HEAD` and ranges.
- **Fallback:** the router's not-found handler hands every path outside `/v1` to the web app; a `GET`
  or `HEAD` gets a file of the build or `index.html`; a missing `/assets/…` file and other methods get
  the server's own `404` problem. `/v1` keeps its problem answers (R-4.2.1).
- **Cache:** `/assets/` (Vite's hashed names) a year, `immutable`; everything else `no-cache` (R-4.2.2).
- **CSP without `'unsafe-inline'`, also for styles** (R-4.2.3): Vite emits no inline script or style,
  React and Radix position menus through the CSSOM (which `style-src` does not govern). Radix's modal
  menus inject a `<style>` element to lock scrolling (react-remove-scroll), so the menus are
  non-modal (`modal={false}`) and no Radix dialog is used yet; forms are inline instead of in dialogs.
- Also on every answer: `nosniff`, `Referrer-Policy: no-referrer` (the email links carry their token
  in the fragment, which is never sent, but the policy costs nothing), `X-Frame-Options: DENY`,
  `Cross-Origin-Opener-Policy: same-origin`.

## Alternatives turned down

- Vite writing straight into `server/internal/webui/dist`: its `emptyOutDir` deletes the committed
  placeholder, and the brief names `web/dist` as the build.
- Committing the built app: generated output in review diffs and merge conflicts on every change.
- `http.FileServerFS`: redirects `/index.html` and directories, and answers a missing asset with the
  index only after custom wrapping anyway.
- `style-src 'self' 'unsafe-inline'` to allow Radix's modal scroll lock: weakens the policy for a
  behaviour the app does not need yet; revisit with a nonce when dialogs come.

## Conventions taken during the build

- Hashed files of earlier local builds stay in `server/internal/webui/dist` until it is cleaned; CI and
  the image build from a fresh checkout.
