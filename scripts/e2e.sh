#!/usr/bin/env bash
# The browser end-to-end suite (make e2e; docs/SPEC.md §4.6; docs/proposals/design-system.md §3.9): the
# image as it ships, started with deploy/compose.yml plus deploy/compose.e2e.yml as one self-hosted
# workspace with Mailpit (profile e2e), and Playwright in its pinned runner image (web/e2e/Dockerfile)
# on the stack's own network. Nothing is published and nothing is bind-mounted, so it runs alike in the
# rootless sandbox and in CI. A slow suite, not part of `make check`. Needs Docker and openssl.
#
#   scripts/e2e.sh [playwright arguments...]      # e.g. --update-snapshots (make e2e-update)
#
# Steps: build the image and the runner; start Compose; wait for the migrated database; create the
# workspace with `crmd admin create-workspace` and hand its owner's set-password link to the runner;
# run Playwright (web/e2e/playwright.config.ts); copy its results to web/e2e/results/ (HTML report,
# traces and screenshots of failures; ignored by git); fail on any error line in crmd's log that no
# test declared (web/e2e/fixtures.ts, expectServerError: slog error lines, and any line that is not
# slog JSON, such as a panic) and on any restart of crmd's container; tear down.
#
# Environment: E2E_IMAGE=<image> skips the build and tests that image; E2E_GREP=<regex> runs only the
# tests whose title matches (the owner's setup always runs); E2E_KEEP=1 leaves the stack running.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/.." && pwd)
# shellcheck source=scripts/stack.sh
source "$here/stack.sh"

# The workspace the suite runs in, and where the runner's browsers reach crmd (deploy/compose.e2e.yml).
slug=e2e
public_url=http://crm.e2e.test:8080
owner_email=owner@e2e.example.com
results=$root/web/e2e/results
runner_image=crm-e2e-runner:local

stack_init e2e "${E2E_KEEP:-}"
runner=""

cleanup() {
	local code=$?
	if [[ -n $runner ]]; then
		docker rm --force "$runner" >/dev/null 2>&1 || true
	fi
	stack_cleanup "$code" || true
	if [[ $code -ne 0 ]]; then
		echo "e2e: FAILED (results in web/e2e/results/: report/index.html, test-output/)" >&2
	fi
	exit "$code"
}
trap cleanup EXIT

for tool in docker openssl git tar; do
	command -v "$tool" >/dev/null || fail "$tool is not installed"
done

echo "e2e: building the image and the runner"
if [[ -n ${E2E_IMAGE:-} ]]; then
	image=$E2E_IMAGE
	docker image inspect "$image" >/dev/null 2>&1 || fail "E2E_IMAGE $image does not exist"
else
	image=crm:e2e
	stack_build_image "$image" e2e
fi
node_version=$(awk -F'"' '/^node *=/ { print $2 }' "$root/mise.toml")
# The context is a tar of what the runner needs, so web/node_modules and earlier results stay out.
# COPYFILE_DISABLE and --no-xattrs: macOS's tar otherwise adds a `._name` file beside every file with
# extended attributes, which Playwright reads as a spec, or (with the variable alone) starts the
# archive with a pax header, which docker build does not take for a tar. Other tars ignore the variable.
COPYFILE_DISABLE=1 tar -C "$root/web" --no-xattrs --exclude=e2e/results -c package.json package-lock.json .npmrc tsconfig.json e2e src |
	docker build --quiet --build-arg "NODE_VERSION=$node_version" -f e2e/Dockerfile -t "$runner_image" - >/dev/null ||
	fail "building the runner (web/e2e/Dockerfile) failed"

echo "e2e: starting Compose (crmd, Postgres, Mailpit) as $stack_project"
cat >"$stack_work/env" <<EOF
CRM_IMAGE=$image
CRM_SINGLE_WORKSPACE=$slug
CRM_PUBLIC_URL=$public_url
CRM_SMTP_URL=smtp://mailpit:1025?from=crm@e2e.example.com
EOF
stack_secrets_env "$stack_work/env"
stack_up "$stack_work/env" e2e "$root/deploy/compose.yml" "$root/deploy/compose.e2e.yml"
stack_migrated

echo "e2e: creating the workspace"
stack_create_workspace "$slug" "E2E Workspace" "$owner_email"
[[ $stack_link == "$public_url/set-password#token="* ]] || fail "the set-password link $stack_link does not point to $public_url"

echo "e2e: running Playwright"
runner="$stack_project-runner"
# Values go in through the environment (-e NAME), never on the command line, which the host's process
# list shows.
export E2E_BASE_URL=$public_url
export E2E_MAILPIT_URL=http://mailpit:8025
export E2E_OWNER_EMAIL=$owner_email
export E2E_OWNER_LINK=$stack_link
E2E_OWNER_PASSWORD="e2e-owner-$(openssl rand -hex 12)"
export E2E_OWNER_PASSWORD
export E2E_GREP=${E2E_GREP:-}
export CI=${CI:-}
status=0
# IPv6 off in the runner: the stack's network is IPv4 only, but a new container's eth0 still gets an IPv6
# link-local address that is tentative until duplicate address detection ends, a second or two after
# start. Its change then is a network change to Chromium, which fails every request in flight with
# net::ERR_NETWORK_CHANGED: the first page load (the owner's setup) failed so whenever it was loading
# at that moment. Without IPv6 the runner's addresses never change during the run.
docker run --name "$runner" --network "$(stack_network)" --sysctl net.ipv6.conf.all.disable_ipv6=1 --init --shm-size=1g \
	-e E2E_BASE_URL -e E2E_MAILPIT_URL -e E2E_OWNER_EMAIL -e E2E_OWNER_LINK -e E2E_OWNER_PASSWORD -e E2E_GREP -e CI \
	"$runner_image" "$@" || status=$?

rm -rf "$results"
mkdir -p "$results"
docker cp "$runner:/web/e2e/results/." "$results/" >/dev/null 2>&1 || echo "e2e: the runner left no results" >&2
# make e2e-update: the baselines the runner wrote come back to the repository, to be reviewed and committed.
for arg in "$@"; do
	if [[ $arg == --update-snapshots* || $arg == -u ]]; then
		mkdir -p "$root/web/e2e/__screenshots__"
		docker cp "$runner:/web/e2e/__screenshots__/." "$root/web/e2e/__screenshots__/" >/dev/null 2>&1 ||
			echo "e2e: the runner wrote no screenshot baselines" >&2
		break
	fi
done

echo "e2e: checking crmd's log for errors no test declared"
stack_crmd_log "$stack_work/crmd.log"
if ! stack_server_errors "$stack_work/crmd.log" "$results/server-errors-expected.txt" >"$stack_work/errors"; then
	cat "$stack_work/errors" >&2
	fail "crmd logged errors no test declared, or missed ones a test declared (above)"
fi
restarts=$(stack_crmd_restarts)
stack_no_restarts "$restarts" >&2 || fail "crmd crashed during the run"
# crmd's log is clean: a Playwright failure is the tests', so the run ends with their summary (the
# failed and flaky tests above), not with crmd's declared error lines.
stack_log_checked

[[ $status -eq 0 ]] || fail "Playwright failed (exit $status)"
echo "e2e: passed"
