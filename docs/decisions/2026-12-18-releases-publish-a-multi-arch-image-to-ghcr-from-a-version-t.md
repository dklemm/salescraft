---
title: Releases publish a multi-arch image to GHCR from a version tag after the gate; scripts/try.sh runs a local demo
date: 2026-12-18
kind: technical              # product | technical
decided-by: together         # agent | together | people
people: [Wille Faler]        # who decided (names or roles); empty when an agent decided alone
area: [operations]           # one or two of the spec's areas, e.g. invoicing
spec: ["4.6"]                # the docs/SPEC.md section(s)
tests: [".github/workflows/check.yml (image job: the try script)", "scripts/deploy_test.sh (try overlay on loopback only)"]
superseded-by:               # set later: the file of the decision that replaced it
from:                        # where it came from: docs/proposals/<name>.md, a task <proposal>/<NN>, an assumption <name>#aN; empty otherwise
---

## Trigger

With the licence settled (MIT, docs/decisions/2026-12-18-fully-open-source-under-the-mit-licence-no-hosted-paid-servi.md),
Wille Faler asked: "can we create a README (with a blurb to pitch it, some screenshots of features etc),
prepare the repo with license etc, and a setup guide, so the app is ready to go for anyone wanting it?"
and then "Yes, we should have GH Actions as well". The image was only built in CI, never published
(SPEC §4.6: "publishing to GHCR comes with the first release"), and trying the app meant following the
production guide with a shared Caddy.

## Decision

- **Release workflow** (`.github/workflows/release.yml`): a tag `v*` runs the whole gate
  (`check.yml`, made callable with `workflow_call`), then builds the image from the same `Dockerfile`
  for linux/amd64 and linux/arm64 (arm64 under QEMU) and pushes it to
  `ghcr.io/<owner>/<repository>` tagged `<version>` and `<major>.<minor>` (and `latest` for a release that
  is not a pre-release), with an SBOM, max-mode provenance and a signed build-provenance attestation.
  Every action is pinned to a commit. `check.yml` now runs on pushes to branches only, so a tag runs the
  gate once, through the release.
- **Local demo** (`scripts/try.sh`, overlay `deploy/compose.try.yml`): builds the image (or runs
  `CRM_IMAGE`), starts the production Compose file as the project `crm-try` with throwaway secrets in
  `deploy/try.env` (git-ignored, mode 600) and its own edge network, publishes crmd on
  `127.0.0.1:${CRM_TRY_PORT:-8080}` only, creates the workspace `demo`, runs `crmd admin seed-demo` and
  prints the owner's one-time link. A later run finds the workspace (by `workspace_slug_taken`) and leaves
  it; `scripts/try.sh down` removes the project, its volume, the secrets and the network. CI runs it in
  the image job, so README.md's quick start is tested on every push.
- **Public documents:** `README.md` (pitch, features, screenshots from the demo data in
  `docs/screenshots/`, quick start, setup summary, agents, releases), `CONTRIBUTING.md`, `SECURITY.md`
  (GitHub private vulnerability reporting), reviewed as the review unit `public-docs` (lenses behaviour and
  security) so their claims are checked against the code.

## Alternatives turned down

- Building the arm64 image by cross-compiling in the Dockerfile (`FROM --platform=$BUILDPLATFORM`):
  faster, but it breaks the Dockerfile's rule of plain syntax that the legacy builder and Podman build.
- Publishing on every push to main: an image per commit, and nothing marks which ones are releases.
- A separate `compose.try.yml` with its own services: a second deployment to keep in step with the real
  one. The overlay only publishes a loopback port on the production file.
- Committing the screenshot capture script: not done for now; the screenshots were taken once from the
  try stack with Playwright in the e2e runner image. Retake them that way when the UI changes.

## Conventions taken during the build

- The workspace slug is `demo`, its owner `owner@demo.example`, the same as `make demo` uses.
- The README keeps the working name "CRM" until the product name is chosen.
