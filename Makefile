# The gate: `make check` must pass before any work is declared done.
# Each build task that adds a part (server, web, cli) adds its lint/test/gen targets here.
# Tool versions (Go, golangci-lint, govulncheck, Node) are pinned in mise.toml: `mise install`; the web
# app's dependencies in web/package-lock.json.

SHELL := bash
.SHELLFLAGS := -o pipefail -ec

DISCIPLINE_VERSION := 0.6.0
DISCIPLINE := uvx --from "git+https://github.com/chaordic-io/discipline@v$(DISCIPLINE_VERSION)\#subdirectory=plugins/discipline" discipline

# Minimum statement coverage per Go package with code.
COVERAGE_MIN := 80

# sqlc and oasdiff are pinned in server/tools/go.mod, a module of its own, so their dependencies stay
# out of the server's. Run from server/.
SQLC := go tool -modfile=tools/go.mod sqlc
OASDIFF := go tool -modfile=tools/go.mod oasdiff

# The API contract, generated from the server's command registry (`make gen`). Breaking changes are
# checked against the commit before the change (server/scripts/openapi-base.sh): OPENAPI_BASE when set
# (CI passes the commit a push replaced), else where a branch left main, else on main the unpublished
# or last change.
OPENAPI := api/openapi.yaml

# The web app (web/): installed from its lockfile with install scripts off (web/.npmrc); the stamp
# reinstalls when the lockfile changes. Its API client is generated from the contract into WEB_SCHEMA.
WEB_DEPS := web/node_modules/.installed
WEB_SCHEMA := src/api/generated/schema.ts
# crmd embeds the built web app from here (server/internal/webui); only dist/.gitkeep is committed.
WEBUI_DIST := server/internal/webui/dist

# The generated sqlc package has no tests of its own (the store's tests exercise it), so it stays out
# of the coverage gate.
GENERATED_PKG := /internal/store/db$$

# The image and its checks (Dockerfile, deploy/, scripts/). IMAGE is the tag `make image` builds.
IMAGE ?= crm:dev
# ShellCheck, pinned by digest, runs in a container: it lints every shell script of the repository.
SHELLCHECK_IMAGE := koalaman/shellcheck-alpine:v0.12.0@sha256:6c27438a73fe4eefccc8ec6043f212f3fa13c29d7588abc24338ecd11c4245dd
SHELL_SCRIPTS := $(wildcard scripts/*.sh server/scripts/*.sh)

.PHONY: check check-static lint test vuln gen dup discipline-check lint-server lint-api lint-web lint-scripts test-server test-web test-deploy vuln-server vuln-web gen-server gen-web build-web image smoke e2e e2e-update demo

# build-web first: the production build is checked on every run, and the server's tests then see the
# real build embedded (the CSP check in server/internal/webui).
# The full gate, run before any work is declared done and by `discipline tasks built`: everything below
# plus the browser journeys, so a change can't break a journey and still pass (decision 2026-12-15).
check: check-static e2e

# The gate without the browser journeys: CI runs it beside its own e2e job.
check-static: build-web lint test vuln dup discipline-check

lint: lint-server lint-api lint-web lint-scripts

test: test-server test-web test-deploy

vuln: vuln-server vuln-web

gen: gen-server gen-web

discipline-check:
	$(DISCIPLINE) check

lint-server:
	cd server && go mod verify && go mod verify -modfile=tools/go.mod
	cd server && golangci-lint run ./...
	cd server && $(SQLC) vet && $(SQLC) diff
	cd server && go run ./cmd/openapi | diff -u ../$(OPENAPI) - || { echo "$(OPENAPI) is stale: run make gen" >&2; exit 1; }

# The breaking-change check: the API contract against the base commit's, skipped when there is no base
# or it has no contract yet. /v1 changes only compatibly (docs/SPEC.md §4.2).
lint-api:
	@base="$$(server/scripts/openapi-base.sh $(OPENAPI))"; \
	if [ -z "$$base" ] || ! git cat-file -e "$$base:$(OPENAPI)" 2>/dev/null; then \
		echo "oasdiff: no earlier $(OPENAPI) to compare with; skipped"; \
	else \
		echo "oasdiff: $(OPENAPI) against $$base"; \
		cd server && $(OASDIFF) breaking --fail-on ERR --err-ignore ../api/oasdiff-ignore.txt <(git show "$$base:$(OPENAPI)") ../$(OPENAPI); \
	fi

test-server:
	cd server && go list ./... | grep -v '$(GENERATED_PKG)' > test-packages.txt
	cd server && go test -race -count=1 -coverprofile=coverage.out $$(< test-packages.txt) | tee test-output.txt
	server/scripts/coverage-gate.sh server/test-output.txt $(COVERAGE_MIN)

# The tools module is scanned too: the gate builds and runs sqlc and oasdiff, and ./... from server/
# leaves them out.
vuln-server:
	cd server && govulncheck ./...
	cd server/tools && govulncheck github.com/sqlc-dev/sqlc/cmd/sqlc github.com/oasdiff/oasdiff

gen-server:
	cd server && $(SQLC) generate
	cd server && go run ./cmd/openapi ../$(OPENAPI)

$(WEB_DEPS): web/package.json web/package-lock.json web/.npmrc
	cd web && npm ci
	touch $@

# tsc (strict), ESLint (strict-type-checked, react-hooks, jsx-a11y), Prettier, and the generated client
# current with the API contract (generated again next to the dependencies and compared).
lint-web: $(WEB_DEPS)
	cd web && npm run lint
	cd web && npm exec --no -- openapi-typescript ../$(OPENAPI) -o node_modules/.tmp/schema.ts >/dev/null
	diff -u web/$(WEB_SCHEMA) web/node_modules/.tmp/schema.ts || { echo "web/$(WEB_SCHEMA) is stale: run make gen" >&2; exit 1; }

# Gate tools run from web/node_modules only (npm exec --no, npm run): a missing one fails instead of
# being fetched unpinned from the registry.

# Vitest with coverage thresholds (web/vite.config.ts).
test-web: $(WEB_DEPS)
	cd web && npm run test:coverage

vuln-web: $(WEB_DEPS)
	cd web && npm audit --omit=dev --audit-level=high

# After gen-server: the client follows the contract it writes.
gen-web: $(WEB_DEPS) gen-server
	cd web && npm run gen

# Builds the web app (Vite empties web/dist first) and copies it to where crmd embeds it from; build
# crmd after this. Hashed files of earlier local builds stay in WEBUI_DIST until it is cleaned; a
# fresh checkout, as in CI and the image, has none.
build-web: $(WEB_DEPS)
	cd web && npm run build
	cp -R web/dist/. $(WEBUI_DIST)/

# Copy-paste detection over the server and the web app (web/.jscpd.json: the threshold, what is left out).
dup: $(WEB_DEPS)
	cd web && npm run dup

# The scripts go in on stdin (tar), not as a bind mount: a rootless or remote Docker daemon resolves
# bind mounts against its own filesystem (.agents/ENVIRONMENT.md).
lint-scripts:
	tar -c $(SHELL_SCRIPTS) | docker run --rm -i --network none $(SHELLCHECK_IMAGE) \
		sh -ec 'mkdir /src && cd /src && tar -x && shellcheck --external-sources --severity=style $(SHELL_SCRIPTS)'

# The deployment files' rules (scripts/deploy_test.sh): pinned images, non-root, no published ports,
# .env.example matching compose.yml, the Caddy site block, and try.sh's handling of a database without
# its secrets (scripts/try_test.sh, with a fake docker). Fast and needs no Docker; `make smoke` runs
# the deployment itself.
test-deploy:
	scripts/deploy_test.sh
	scripts/try_test.sh

# The image crmd ships in (Dockerfile): the web app, crmd with it embedded, on distroless.
image:
	docker build --build-arg VERSION="$$(git describe --always --dirty)" -t $(IMAGE) .

# The deployment end to end (scripts/smoke.sh): builds the image, starts deploy/compose.yml with Mailpit
# and drives sign-in, invites, line access, workspace isolation, backup and restore over HTTP. Slow and
# needs Docker: run on demand and before a release, not part of `check`.
smoke:
	scripts/smoke.sh

# The browser end-to-end suite (scripts/e2e.sh; web/e2e/): builds the image and the Playwright runner
# (web/e2e/Dockerfile), starts deploy/compose.yml with the e2e overlay and Mailpit, runs Playwright on
# the stack's network (Chromium; Firefox and WebKit for the @cross journeys) and fails on any browser
# problem or crmd error log no test declared. Results land in web/e2e/results/. Slow and needs Docker:
# not part of `check`; CI runs it as the job `e2e` beside the gate. E2E_GREP=<regex> narrows it,
# E2E_IMAGE=<image> skips the build, E2E_KEEP=1 keeps the stack. e2e-update rewrites the screenshot
# baselines (web/e2e/__screenshots__/) in the runner.
e2e:
	scripts/e2e.sh

e2e-update:
	scripts/e2e.sh --update-snapshots

# The local preview's demo workspace (.agents/ENVIRONMENT.md "Local preview"; docs/SPEC.md §4.6 "Demo
# data"): in the running crmd container DEMO_CONTAINER, creates workspace DEMO_SLUG with its owner
# DEMO_OWNER (crmd prints the owner's set-password link; a workspace that exists already is kept), then
# fills it with the demo data of seed DEMO_SEED (crmd admin seed-demo, which refuses a workspace that
# has CRM data). Start the preview first; with CRM_SINGLE_WORKSPACE set, DEMO_SLUG must be its slug.
DEMO_CONTAINER ?= crm-local-crmd-1
DEMO_SLUG ?= demo
DEMO_OWNER ?= owner@demo.example
DEMO_SEED ?= 1
demo:
	@out=$$(docker exec $(DEMO_CONTAINER) /crmd admin create-workspace --slug "$(DEMO_SLUG)" --name "Demo" \
		--owner-email "$(DEMO_OWNER)" --owner-name "Demo Owner" 2>&1) || \
		{ grep -q workspace_slug_taken <<<"$$out" || { echo "$$out" >&2; exit 1; }; out="workspace $(DEMO_SLUG) exists: seeding it"; }; \
	echo "$$out"
	docker exec $(DEMO_CONTAINER) /crmd admin seed-demo --slug "$(DEMO_SLUG)" --seed "$(DEMO_SEED)"
