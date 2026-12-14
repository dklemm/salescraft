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

.PHONY: check lint test vuln gen dup discipline-check lint-server lint-api lint-web test-server test-web vuln-server vuln-web gen-server gen-web build-web

# build-web first: the production build is checked on every run, and the server's tests then see the
# real build embedded (the CSP check in server/internal/webui).
check: build-web lint test vuln dup discipline-check

lint: lint-server lint-api lint-web

test: test-server test-web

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
		cd server && $(OASDIFF) breaking --fail-on ERR <(git show "$$base:$(OPENAPI)") ../$(OPENAPI); \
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
