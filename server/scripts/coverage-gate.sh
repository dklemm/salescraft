#!/usr/bin/env bash
# Per-package coverage gate over the output of `go test -cover ./...` (or -coverprofile).
#
#   coverage-gate.sh <test-output.txt> [minimum-percent]   (default 80)
#
# Fails when a package is below the minimum, when a package with code has no tests (go test reports it
# as "coverage: 0.0% of statements" without "ok"), when any package failed, or when the output holds
# no package at all. Packages without statements pass.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
	echo "usage: $0 <test-output.txt> [minimum-percent]" >&2
	exit 2
fi
output=$1
minimum=${2:-80}
if [[ ! -r $output ]]; then
	echo "coverage gate: cannot read $output" >&2
	exit 2
fi
if [[ ! $minimum =~ ^[0-9]+([.][0-9]+)?$ ]]; then
	echo "coverage gate: minimum must be a number, got '$minimum'" >&2
	exit 2
fi

awk -v min="$minimum" '
	function pkg_of(line,   f) {
		n = split(line, f, /[ \t]+/)
		for (i = 1; i <= n; i++) if (f[i] ~ /\//) return f[i]
		return "?"
	}
	/^(FAIL|---[ ]FAIL|panic:)/ { failed = 1; print "coverage gate: test failure: " $0; next }
	/coverage: \[no statements\]/ { packages++; next }
	/^\?[ \t]/ && /\[no test files\]/ { packages++; next }
	/coverage: [0-9.]+% of statements/ {
		packages++
		pkg = pkg_of($0)
		match($0, /coverage: [0-9.]+%/)
		pct = substr($0, RSTART + 10, RLENGTH - 11) + 0
		if ($0 !~ /^ok[ \t]/) {
			failed = 1
			printf "coverage gate: %s has code and no tests\n", pkg
		} else if (pct < min) {
			failed = 1
			printf "coverage gate: %s at %.1f%%, below %s%%\n", pkg, pct, min
		}
		next
	}
	END {
		if (packages == 0) { print "coverage gate: no packages in the test output"; exit 1 }
		if (failed) exit 1
		printf "coverage gate: %d packages, each at least %s%% or without statements\n", packages, min
	}
' "$output"
