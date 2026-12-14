---
title: A per-response CSP nonce for style elements
date: 2026-12-14
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [architecture, security] # one or two of the spec's areas, e.g. invoicing
spec: ['4.2', '5.3']         # the docs/SPEC.md section(s)
tests: [server/internal/webui/nonce_test.go, server/internal/webui/webui_test.go, server/internal/httpapi/clienterrors_test.go, web/src/app/csp.test.ts, web/src/api/report.test.ts, scripts/smoke.sh]
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/02       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Task design-system/02, step 2 of docs/proposals/design-system.md (§3.4, §3.5): modal dialogs and menus
are coming (step 04), and Radix's modal scroll lock (react-remove-scroll → react-style-singleton)
injects a `<style>` element, which the strict CSP of R-4.2.3 blocks. The embedded web app decision
(docs/decisions/2026-12-14-embedded-web-app-build-copied-into-server-internal-webui-app.md) kept menus
non-modal and said "revisit with a nonce when dialogs come". This is that revisit; it refines that
decision's CSP and cache points for the index page only.

## Decision

- `web/index.html` carries `<meta name="csp-nonce" content="{{CSP_NONCE}}">`. `webui.New` splits the
  built index once at start around the placeholder; each answer of the index page gets
  `webui.NewNonce()` (16 bytes from `crypto/rand`, base64url without padding: 22 characters) written into
  the meta and into the CSP: `style-src 'self' 'nonce-<n>'`, everything else as R-4.2.3. Assets,
  `/theme.js` and the other files keep the CSP without a nonce (they are no documents).
- The index page is answered `Cache-Control: no-store`, without an `ETag`, `304` or ranges: a nonce
  must not be reused from a cache (R-4.2.2).
- A build whose index lacks the placeholder, or has it twice, is not served: `Built()` is false, the
  app's paths answer `503` naming the cause, and crmd warns at start as for a missing build. Better a
  clear failure at deploy than a page whose dialogs silently break.
- `web/src/app/csp.ts` reads the meta (only a value shaped as a CSP nonce, so the placeholder of Vite's
  development server is ignored) and calls `setNonce` from `get-nonce` before the first render.
  `get-nonce` 1.0.1 (MIT) becomes a direct, exactly pinned dependency, so the version
  react-style-singleton reads is the one we pin; it was already in the lockfile as react-style-
  singleton's dependency, so nothing new is downloaded. That holds only while npm dedupes the two into
  one module: web/src/app/csp.test.ts opens a Radix dropdown menu and checks that the <style> it
  injects carries the page's nonce, so a nested copy of get-nonce fails the tests.
- CSP violations are reported to `POST /v1/client-errors` as kind `csp` (an additive enum value):
  name = the effective directive, message = the blocked URL's origin (never its path or query), a URL's
  scheme when it has no origin (`data:`), or the browser's keyword (`inline`, `eval`); else `unknown`.
  Deduplication and the per-load cap are those of the other kinds (once per kind, name and message,
  at most 20 per page load), which gives "once per directive and blocked origin". The listener is on
  `document` and lives with the app's other error listeners in `App`.

## Alternatives turned down

- `style-src 'unsafe-inline'`: turned down again for the reason of the embedded web app decision (it
  allows every injected style, including an attacker's).
- A style hash: the scroll-lock style contains the measured scrollbar width, so its hash changes.
- Vite's own `html.cspNonce`: it puts a `nonce` attribute on the build's script and link tags and adds
  a `<meta property="csp-nonce">` of its own; we want the nonce for style elements only, and scripts stay `'self'` without a nonce. It would also need the
  web build's config, which this step does not own.
- Rewriting the index per request with a string replace or a template engine: splitting once at start
  is simpler, allocation-light, and lets a broken build be detected before the first request.
- Keeping `no-cache` with an `ETag` on the index: a `304` would make the browser reuse a page whose
  nonce was issued for an earlier answer.
- A separate CSP report endpoint (`report-uri` / `report-to`): another unauthenticated endpoint and
  report format; the app's own listener sends what we need through the endpoint that exists.

## Conventions taken during the build

- The index answer sets `Content-Length` and answers `HEAD` without a body; conditional and range
  headers are ignored for it.
- The meta is read once at start; the nonce is not re-read on client-side navigation (the page is not
  reloaded, so its CSP does not change).
