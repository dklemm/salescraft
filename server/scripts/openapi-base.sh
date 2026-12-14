#!/usr/bin/env bash
# The commit the API contract is checked against for breaking changes (make lint-api): it prints the
# commit's id, or nothing when there is nothing to compare with. Run from the repository root.
#
#   openapi-base.sh <contract-file>
#
# The base is the commit before the change being checked, wherever the gate runs:
#   1. OPENAPI_BASE, when it names a commit of the repository (CI passes the commit a push replaced,
#      github.event.before, on push events only; a new branch's all-zero id names none and falls
#      through).
#   2. Off main: where the branch left main (git merge-base HEAD main).
#   3. On main's commit: the remote-tracking origin/main when HEAD is ahead of it (the unpublished
#      commits); otherwise HEAD while the contract has uncommitted changes, else HEAD's parent (what
#      the last commit changed).
# main is the local branch, else origin/main. Without main or HEAD it prints nothing.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	echo "usage: $0 <contract-file>" >&2
	exit 2
fi
file=$1

commit() { git rev-parse --verify --quiet "$1^{commit}" 2>/dev/null || true; }

if [[ -n ${OPENAPI_BASE:-} ]]; then
	base=$(commit "$OPENAPI_BASE")
	if [[ -n $base ]]; then
		echo "$base"
		exit 0
	fi
fi

head=$(commit HEAD)
main=$(commit refs/heads/main)
[[ -n $main ]] || main=$(commit refs/remotes/origin/main)
if [[ -z $head || -z $main ]]; then
	exit 0
fi

if [[ $head != "$main" ]]; then
	git merge-base HEAD "$main" || true
	exit 0
fi

upstream=$(commit refs/remotes/origin/main)
if [[ -n $upstream && $upstream != "$head" ]] && git merge-base --is-ancestor "$upstream" HEAD; then
	echo "$upstream"
elif ! git diff --quiet HEAD -- "$file"; then
	echo "$head"
else
	commit 'HEAD^'
fi
