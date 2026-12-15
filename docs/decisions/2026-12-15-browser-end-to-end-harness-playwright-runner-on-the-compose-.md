---
title: 'Browser end-to-end harness: Playwright runner on the Compose network, guarded pages, declared server errors'
date: 2026-12-15
kind: technical              # product | technical
decided-by: agent            # agent | together | people
people: []                   # who decided (names or roles); empty when an agent decided alone
area: [quality, ux]          # one or two of the spec's areas, e.g. invoicing
spec: ['§4.6']               # the docs/SPEC.md section(s)
tests: [web/e2e/harness.spec.ts, web/e2e/signin.spec.ts, scripts/deploy_test.sh] # the tests that pin it
superseded-by:               # set later: the file of the decision that replaced it
from: design-system/11       # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

Step 11 of docs/proposals/design-system.md (§3.9): the browser end-to-end suite that `crm-core`,
`inbound`, `agents` and `reports` add their journeys to. The proposal chose Playwright in its pinned
container on the Compose network and left the harness's mechanics to the build.

## Decision

- **Where it runs.** `scripts/e2e.sh` (`make e2e`) starts `deploy/compose.yml` +
  `deploy/compose.e2e.yml` (crmd as the one self-hosted workspace at `http://crm.e2e.test:8080`, a
  network alias; Mailpit under profile `e2e`) as project `crm-e2e-<run>`, and runs the runner image
  `web/e2e/Dockerfile` (`mcr.microsoft.com/playwright:v<version>-noble@sha256:…`) with `docker run
  --network <project>_default`. The build context is a tar of web/'s package files, `e2e/` and `src/`
  on stdin; results come out with `docker cp`. Nothing is published or bind-mounted (the rootless
  daemon resolves bind mounts on the host; published ports are unreachable from the sandbox:
  .agents/ENVIRONMENT.md). Values reach the runner through the environment (`-e NAME`), never argv.
- **Shared helpers.** What `smoke.sh` had (run names, Compose, reaching crmd, waiting for it,
  creating a workspace, clean-up) is `scripts/stack.sh`, sourced by `smoke.sh` and `e2e.sh`.
- **Versions.** The image's Playwright equals `@playwright/test` in `web/package.json` and
  `playwright-core` and `@playwright/test` in the lockfile; the image's Node equals `mise.toml`'s
  (checked at build time with `NODE_VERSION` from `e2e.sh`); `scripts/deploy_test.sh` checks the pins
  and fails on a copy that breaks each. Playwright 1.66.0's image already has Node 26.15.0, so no
  second Node is installed.
- **Guarded pages** (`web/e2e/guard.ts`, `web/e2e/fixtures.ts`). Specs import `test` from
  `fixtures.ts`; every browser context a test uses (the default one and `newContext()`) has a guard,
  and the test fails at its end on any console error or warning, uncaught page error, CSP violation
  (a `securitypolicyviolation` listener installed by an init script and reported through a binding),
  failed same-origin request or 5xx answer. A test that causes a console message on purpose declares
  it (`guard.allowConsole`).
- **crmd's error log.** The runner cannot read crmd's log while it runs (no Docker socket in the
  runner, by design). Tests declare the crmd error lines they cause (`expectServerError(marker)`,
  one fixed string per line in `results/server-errors-expected.txt`); after the run `e2e.sh` fails on
  every error-level line no marker matches (any line that is not slog JSON counts as one: a panic or
  a Go fatal error) and on every marker no line holds (`stack_server_errors`), and on any restart of
  crmd's container (`stack_no_restarts`; both self-tested in `deploy_test.sh`). Tests make their markers unique (an
  error's message, or a page path set with `history.replaceState`).
- **The owner.** A setup project (`owner.setup.ts`) sets the owner's first password through the
  link `crmd admin create-workspace` printed, as a guarded journey; every browser project depends on
  it, and `E2E_GREP` narrows only the others, so it always runs. `owner`, `api` and `signedIn()` sign
  in with that password.
- **Projects.** Chromium runs every spec; Firefox and WebKit run titles tagged `@cross`.
  `retries: 0` (CLAUDE.md "Every failure is ours"), `forbidOnly`, en-US, UTC, 1280 × 800, reduced
  motion, traces and screenshots kept on failure.

## Alternatives turned down

- **Reading crmd's log in the runner per test** (a Docker socket in the runner, or a log-shipping
  sidecar): either hands the test container control of the daemon or adds a service for what one
  scan after the run gives. Per-test attribution is kept by the declared markers.
- **Failing on every console line the browser writes, including "Failed to load resource: … status
  of 4xx":** Chromium and WebKit write one for every 4xx answer, and the app meets 4xx answers as
  expected outcomes (signed out at start, a wrong password); 5xx answers still fail by their status.
- **Treating aborted requests as failures:** a navigation or React Query cancelling a stale fetch
  aborts requests the page itself gave up (`net::ERR_ABORTED`, `NS_BINDING_ABORTED`, `cancelled`).
- **`test.fail()` alone in the harness spec:** it passes whatever made the test fail; each condition
  is also checked on a guard of its own, which names it.
- **A real 5xx from crmd for the harness:** crmd has no endpoint that fails on purpose and should not
  get one; the harness answers 500 for a path of its own with `page.route`, which drives the same
  response listener.
- **The owner's password set through the API by e2e.sh:** it would skip the first-password journey
  the proposal lists; the setup project does it in the browser, guarded.
- **`--ipc=host` for Chromium:** shares the host's IPC namespace; `--shm-size=1g` gives Chromium the
  shared memory it needs.

## Tried and abandoned

- **Plain HTTP as an insecure context.** The first run failed the owner's setup on Chromium's
  console error that it ignored crmd's Cross-Origin-Opener-Policy header on an untrustworthy origin.
  The fix is not to ignore it: Chromium runs with `--unsafely-treat-insecure-origin-as-secure=<origin>`
  and Firefox with `dom.securecontext.allowlist`, so the app runs in a secure context as behind
  production's HTTPS. WebKit has no such switch; its one warning about it (not cross-origin isolated
  because not a secure context) is declared in `guard.ts` for `http:` origins only.
- **Automatic failure screenshots in WebKit and Firefox.** Playwright takes them by injecting a
  `<style>` (to hide the caret), which the app's CSP blocks and the app reports to crmd: an
  undeclared crmd error after every WebKit test, found by the log scan. WebKit takes no automatic
  screenshot (its traces have the page's screenshots); the harness spec, whose tests fail on purpose,
  takes none in any browser. Step 12's `toHaveScreenshot` baselines run in Chromium only.
- **Importing `THEME_KEY` from `src/ui/theme/theme.ts`:** the module reads `window` when it loads,
  which Node has not; the fixture keeps the key as a constant, which the theme journeys pin.

## Conventions taken during the build

- Each browser context and the API fixture send an `X-Forwarded-For` address of their own (crmd's
  `ClientIP` reads the last entry), as each person has an address of their own in production;
  otherwise every test shares the runner's address and its per-address sign-in and report limits.
- People the suite creates have addresses under `e2e.example.com` (RFC 2606) and random passwords.
- Screenshot baselines (step 12) go under `web/e2e/__screenshots__/{project}/{file}/`;
  `make e2e-update` copies them back from the runner.
- `make e2e` workers: 4 locally, 2 with `CI` set.
