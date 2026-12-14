# The gate: `make check` must pass before any work is declared done.
# Each build task that adds a part (server, web, cli) adds its lint/test/gen targets here.
# Tool versions (Go, golangci-lint, govulncheck) are pinned in mise.toml: `mise install`.

SHELL := bash
.SHELLFLAGS := -o pipefail -ec

DISCIPLINE_VERSION := 0.6.0
DISCIPLINE := uvx --from "git+https://github.com/chaordic-io/discipline@v$(DISCIPLINE_VERSION)\#subdirectory=plugins/discipline" discipline

# Minimum statement coverage per Go package with code.
COVERAGE_MIN := 80

# sqlc is pinned in server/tools/go.mod, a module of its own, so its dependencies stay out of the
# server's. Run from server/.
SQLC := go tool -modfile=tools/go.mod sqlc

# The generated sqlc package has no tests of its own (the store's tests exercise it), so it stays out
# of the coverage gate.
GENERATED_PKG := /internal/store/db$$

.PHONY: check lint test vuln gen discipline-check lint-server test-server vuln-server gen-server

check: lint test vuln discipline-check

lint: lint-server

test: test-server

vuln: vuln-server

gen: gen-server

discipline-check:
	$(DISCIPLINE) check

lint-server:
	cd server && go mod verify && go mod verify -modfile=tools/go.mod
	cd server && golangci-lint run ./...
	cd server && $(SQLC) vet && $(SQLC) diff

test-server:
	cd server && go list ./... | grep -v '$(GENERATED_PKG)' > test-packages.txt
	cd server && go test -race -count=1 -coverprofile=coverage.out $$(< test-packages.txt) | tee test-output.txt
	server/scripts/coverage-gate.sh server/test-output.txt $(COVERAGE_MIN)

# The tools module is scanned too: the gate builds and runs sqlc, and ./... from server/ leaves it out.
vuln-server:
	cd server && govulncheck ./...
	cd server/tools && govulncheck github.com/sqlc-dev/sqlc/cmd/sqlc

gen-server:
	cd server && $(SQLC) generate
