# The gate: `make check` must pass before any work is declared done.
# Each build task that adds a part (server, web, cli) adds its lint/test/gen targets here.
# Tool versions (Go, golangci-lint, govulncheck) are pinned in mise.toml: `mise install`.

SHELL := bash
.SHELLFLAGS := -o pipefail -ec

DISCIPLINE_VERSION := 0.6.0
DISCIPLINE := uvx --from "git+https://github.com/chaordic-io/discipline@v$(DISCIPLINE_VERSION)\#subdirectory=plugins/discipline" discipline

# Minimum statement coverage per Go package with code.
COVERAGE_MIN := 80

.PHONY: check lint test vuln discipline-check lint-server test-server vuln-server

check: lint test vuln discipline-check

lint: lint-server

test: test-server

vuln: vuln-server

discipline-check:
	$(DISCIPLINE) check

lint-server:
	cd server && go mod verify
	cd server && golangci-lint run ./...

test-server:
	cd server && go test -race -count=1 -coverprofile=coverage.out ./... | tee test-output.txt
	server/scripts/coverage-gate.sh server/test-output.txt $(COVERAGE_MIN)

vuln-server:
	cd server && govulncheck ./...
