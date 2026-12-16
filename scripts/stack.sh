#!/usr/bin/env bash
# The Compose stack the slow suites run against, shared by scripts/smoke.sh (make smoke) and
# scripts/e2e.sh (make e2e): the image as it ships, started with deploy/compose.yml as on a server plus
# the suite's overlay, in a Compose project and an edge network of the run's own, torn down afterwards.
# Sourced, never run; it defines functions and variables only.
#
#   source scripts/stack.sh
#   stack_init <suite> <keep>        # names the run; <keep> 1 leaves the stack running at the end
#   trap stack_cleanup EXIT          # or a trap of the suite's that calls it
#   stack_up <env file> <profile> <compose file...>
#
# Afterwards: compose <args...> runs Compose on the run's project; stack_wait_ready reaches crmd from
# this host; stack_create_workspace creates a workspace and its owner's set-password link; stack_crmd_log
# writes crmd's log; stack_server_errors finds the error lines in it that no test declared.
set -euo pipefail

stack_scripts=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
stack_root=$(cd "$stack_scripts/.." && pwd)

stack_suite=""
stack_project=""
stack_edge=""
stack_work=""
stack_keep=""
stack_started=""
# Set by a suite once crmd's whole log was checked and found clean (stack_log_checked): a failure after
# that is not crmd's, and its own cause is what the suite's output must end with.
stack_log_clean=""

# fail <reason>: stops the suite with its reason; the suite's EXIT trap cleans up.
fail() {
	echo "${stack_suite:-stack}: $*" >&2
	exit 1
}

# stack_init <suite> <keep>: the run's names (project crm-<suite>-<run>, network crm-<suite>-edge-<run>)
# and its scratch directory $stack_work.
stack_init() {
	local run_id
	stack_suite=$1
	stack_keep=${2:-}
	run_id="$(date -u +%H%M%S)-$$"
	stack_project="crm-$stack_suite-$run_id"
	stack_edge="crm-$stack_suite-edge-$run_id"
	stack_work=$(mktemp -d "${TMPDIR:-/tmp}/crm-$stack_suite.XXXXXX")
}

compose() { "$stack_scripts/compose.sh" "$@"; }

# stack_build_image <image> <version label>: builds the image crmd ships in (the repository's Dockerfile).
stack_build_image() {
	docker build --quiet --build-arg "VERSION=$2-$(git -C "$stack_root" describe --always --dirty 2>/dev/null || echo unknown)" -t "$1" "$stack_root" >/dev/null ||
		fail "docker build failed"
}

# stack_up <env file> <profile> <compose file...>: creates the run's edge network and starts Compose
# with the env file, the profile and the Compose files (deploy/compose.yml first) as the run's project.
# The env file gets CRM_EDGE_NETWORK.
stack_up() {
	local env=$1 profile=$2 files=""
	shift 2
	for f in "$@"; do files="${files:+$files:}$f"; done
	docker network create "$stack_edge" >/dev/null
	echo "CRM_EDGE_NETWORK=$stack_edge" >>"$env"
	export COMPOSE_PROJECT_NAME=$stack_project
	export COMPOSE_FILE=$files
	export COMPOSE_ENV_FILES=$env
	export COMPOSE_PROFILES=$profile
	stack_started=1
	compose up --detach --quiet-pull >"$stack_work/up" 2>&1 || fail "compose up: $(tail -20 "$stack_work/up")"
}

# stack_secrets_env <file>: the passwords, the session key and the ingest key deploy/compose.yml needs,
# random per run (the ingest key turns product ingest on, which the browser journeys use).
stack_secrets_env() {
	cat >>"$1" <<EOF
POSTGRES_PASSWORD=$(openssl rand -hex 24)
CRM_OWNER_PASSWORD=$(openssl rand -hex 24)
CRM_APP_PASSWORD=$(openssl rand -hex 24)
CRM_SESSION_KEY=$(openssl rand -base64 32)
CRM_INGEST_KEY=$(openssl rand -base64 32)
EOF
}

# stack_network: the run's own Compose network, which every service joins.
stack_network() { echo "${stack_project}_default"; }

# stack_cleanup: on failure prints crmd's last log lines, unless the suite found crmd's log clean
# (stack_log_checked: the failure is elsewhere, and those lines would only bury its cause, e.g. the
# Playwright tests that failed, under crmd's declared error lines); then removes the stack, its edge
# network and the scratch directory, unless the run keeps the stack. Returns the status it was called with.
stack_cleanup() {
	local code=${1:-$?}
	if [[ $code -ne 0 && -n $stack_started && -z $stack_log_clean ]]; then
		echo "$stack_suite: crmd's last log lines:" >&2
		compose logs --no-color --tail 40 crmd >&2 || true
	fi
	if [[ $stack_keep == 1 && -n $stack_started ]]; then
		echo "$stack_suite: the stack runs on as project $stack_project (network $stack_edge); remove it with" \
			"scripts/compose.sh -p $stack_project down -v && docker network rm $stack_edge" >&2
	else
		if [[ -n $stack_started ]]; then
			compose down --volumes --remove-orphans --timeout 10 >/dev/null 2>&1 || true
		fi
		if [[ -n $stack_edge ]]; then
			docker network rm "$stack_edge" >/dev/null 2>&1 || true
		fi
	fi
	if [[ -n $stack_work ]]; then
		rm -rf "$stack_work"
	fi
	return "$code"
}

# stack_reachable <published host:port> <container> <port>: the address this host reaches a service
# at: the published loopback port, or else the container's own address (a Docker daemon whose
# published ports this host cannot reach, as in the rootless Podman sandbox: .agents/ENVIRONMENT.md
# "Gotchas").
stack_reachable() {
	local published=$1 container=$2 port=$3 ip
	if curl -s --max-time 2 -o /dev/null "http://$published/"; then
		echo "$published"
		return
	fi
	ip=$(docker inspect -f "{{(index .NetworkSettings.Networks \"$(stack_network)\").IPAddress}}" "$container")
	if [[ -n $ip ]] && curl -s --max-time 2 -o /dev/null "http://$ip:$port/"; then
		echo "$ip:$port"
		return
	fi
	return 1
}

# stack_find_crmd: sets $crmd to where this host reaches crmd now (a restarted container has a new port
# and address). Needs an overlay that publishes crmd's port 8080 (deploy/compose.smoke.yml).
crmd=""
stack_find_crmd() {
	local published
	crmd=""
	for _ in $(seq 1 30); do
		if published=$(compose port crmd 8080 2>/dev/null) && crmd=$(stack_reachable "$published" "${stack_project}-crmd-1" 8080); then
			return 0
		fi
		sleep 1
	done
	fail "crmd is not reachable, by its published port or its address"
}

# stack_wait_ready: waits until crmd answers /readyz from this host (stack_find_crmd).
stack_wait_ready() {
	stack_find_crmd
	for _ in $(seq 1 60); do
		if [[ $(curl -s --max-time 2 -o /dev/null -w '%{http_code}' "http://$crmd/readyz" || true) == 200 ]]; then
			return 0
		fi
		sleep 1
	done
	fail "crmd was not ready within 60 s"
}

# stack_migrated: waits until crmd's database is migrated, without reaching crmd over the network:
# `crmd admin migrate` in the crmd container waits for the migration lock crmd serve holds while it
# migrates, then finds nothing left to apply.
stack_migrated() {
	for _ in $(seq 1 30); do
		if compose exec -T crmd /crmd admin migrate >"$stack_work/migrate" 2>&1; then
			return 0
		fi
		sleep 1
	done
	fail "crmd admin migrate: $(tail -5 "$stack_work/migrate")"
}

# stack_create_workspace <slug> <name> <owner email>: runs the operator command in the crmd container
# and leaves its output in $stack_work/created and the owner's set-password link in $stack_link.
stack_link=""
stack_create_workspace() {
	compose exec -T crmd /crmd admin create-workspace --slug "$1" --name "$2" --owner-email "$3" --owner-name "Owner of $2" >"$stack_work/created" ||
		fail "crmd admin create-workspace failed: $(cat "$stack_work/created")"
	# shellcheck disable=SC2034 # stack_link is read by the scripts that source this one (smoke.sh, e2e.sh)
	stack_link=$(grep -Eo "https?://[^ ]+/set-password#token=[A-Za-z0-9_-]+" "$stack_work/created" | head -1) ||
		fail "no set-password link in: $(cat "$stack_work/created")"
}

# stack_crmd_log <file>: crmd's log so far, one JSON object per line.
stack_crmd_log() {
	compose logs --no-color --no-log-prefix crmd >"$1" || fail "compose logs crmd failed"
}

# stack_log_checked: records that crmd's log was checked (stack_server_errors, stack_no_restarts) and
# found clean, so a later failure's cleanup does not print crmd's last log lines.
stack_log_checked() { stack_log_clean=1; }

# stack_crmd_restarts: how often Docker restarted crmd's container (its RestartCount). crmd runs with
# restart: unless-stopped (deploy/compose.yml), so a crash mid-run would otherwise go unnoticed.
stack_crmd_restarts() {
	local id
	id=$(compose ps --all --quiet crmd) && [[ -n $id ]] || fail "no crmd container in $stack_project"
	docker inspect --format '{{.RestartCount}}' "$id" || fail "docker inspect of crmd failed"
}

# stack_no_restarts <count>: prints why and returns 1 unless crmd's container never restarted.
stack_no_restarts() {
	if [[ $1 != 0 ]]; then
		echo "crmd restarted $1 time(s) during the run: it crashed (its log above shows why)"
		return 1
	fi
}

# stack_server_errors <log> <expected>: the error lines of crmd's log that none of the expected markers
# (one fixed string per line of <expected>, which may be missing) appears in, and each expected marker
# no error line holds. Prints them and returns 1 when there are any. An error line is an error-level
# slog line ("level":"ERROR") or any non-empty line that is not a JSON object: crmd logs only slog
# JSON, so such a line is a panic, a Go fatal error, its stack trace or a startup failure (E9). Tests
# declare the server errors they cause (web/e2e/fixtures.ts, expectServerError).
stack_server_errors() {
	local log=$1 expected=$2 line marker bad=0 errors=() markers=()
	while IFS= read -r line; do
		errors+=("$line")
	done < <(grep -E -e '"level":"ERROR"' -e '^[[:space:]]*[^{[:space:]]' "$log" || true)
	if [[ -f $expected ]]; then
		while IFS= read -r marker; do
			[[ -n $marker ]] && markers+=("$marker")
		done <"$expected"
	fi
	for line in ${errors[@]+"${errors[@]}"}; do
		local declared=""
		for marker in ${markers[@]+"${markers[@]}"}; do
			if [[ $line == *"$marker"* ]]; then
				declared=1
				break
			fi
		done
		if [[ -z $declared ]]; then
			echo "an error no test declared: $line"
			bad=1
		fi
	done
	for marker in ${markers[@]+"${markers[@]}"}; do
		local seen=""
		for line in ${errors[@]+"${errors[@]}"}; do
			if [[ $line == *"$marker"* ]]; then
				seen=1
				break
			fi
		done
		if [[ -z $seen ]]; then
			echo "a declared error crmd never logged: $marker"
			bad=1
		fi
	done
	return "$bad"
}
