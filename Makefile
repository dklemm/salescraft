# The gate: `make check` must pass before any work is declared done.
# Each build task that adds a part (server, web, cli) adds its lint/test/gen targets here.
# Tool versions (Go, golangci-lint, govulncheck) are pinned in mise.toml: `mise install`.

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

# The generated sqlc package has no tests of its own (the store's tests exercise it), so it stays out
# of the coverage gate.
GENERATED_PKG := /internal/store/db$$

.PHONY: check lint test vuln gen discipline-check lint-server lint-api test-server vuln-server gen-server

check: lint test vuln discipline-check

lint: lint-server lint-api

test: test-server

vuln: vuln-server

gen: gen-server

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
