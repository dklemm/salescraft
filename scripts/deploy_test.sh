#!/usr/bin/env bash
# The deployment files' rules, checked without Docker (docs/SPEC.md §4.6; make test-deploy, part of
# `make test`): the slow end-to-end run is scripts/smoke.sh (make smoke). Each rule is a function over
# the files it reads, so the self-test at the end can show that each one fails on a file that breaks
# it.
#
#   scripts/deploy_test.sh
#
# Rules:
#   - every base image in Dockerfile and every image in deploy/compose.yml is pinned by digest;
#   - the Dockerfile's runtime stage runs as a numeric non-root user;
#   - the Node and Go images follow the versions in mise.toml;
#   - in deploy/compose.yml crmd publishes no ports and joins the external network edge under an
#     alias of its own, the one the Caddy site block proxies to;
#   - db-init passes no password on psql's command line (the host's process list shows it);
#   - deploy/.env.example, and the env file scripts/try.sh writes, list exactly the variables
#     deploy/compose.yml reads;
#   - the smoke overlay and the try overlay (scripts/try.sh) publish on the loopback interface only;
#   - the Caddy site block proxies to crmd's edge alias on 8080, serves the wildcard and sets HSTS and
#     nosniff;
#   - the guide's shared-Caddy Compose file passes CRM_EDGE_ALIAS with crmd's default, so an empty or
#     unset value gives the same alias on both sides (Caddy's {$VAR:default} ignores the default
#     when the variable is set but empty);
#   - every Caddy module the guide and the site block build in (xcaddy --with) is pinned to a version;
#   - every script in scripts/ is executable and runs with `set -euo pipefail`;
#   - the release workflow (.github/workflows/release.yml) runs the QEMU emulator and BuildKit images
#     pinned by digest (both run privileged on the runner that pushes and attests the image), and
#     checks that the tagged commit is on main before it logs in to the registry;
#   - the browser suite (scripts/e2e.sh, make e2e): its overlay deploy/compose.e2e.yml publishes
#     nothing; its Keycloak is the server's tests' (testutil.KeycloakImage); Mailpit runs under the
#     smoke and e2e profiles; the runner image (web/e2e/Dockerfile) is
#     pinned by digest, runs as a numeric non-root user and checks its Node against mise.toml; its
#     Playwright version is @playwright/test's in web/package.json and web/package-lock.json (the
#     browsers in the image are the ones that version drives);
#   - stack_server_errors (scripts/stack.sh), which fails make e2e on crmd error lines, finds an error
#     no test declared, a declared one crmd never logged and a line that is not slog JSON (a panic,
#     a fatal error), and accepts declared ones; stack_no_restarts fails a crmd that restarted;
#     stack_cleanup prints crmd's last log lines on a failure unless its log was found clean;
#   - the e2e runner starts with IPv6 off, so no address change during the run fails Chromium's requests.
# Exits non-zero naming every rule that failed.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/.." && pwd)
# stack_server_errors, the e2e run's log check; sourcing defines functions only.
# shellcheck source=scripts/stack.sh
source "$here/stack.sh"

# --- the rules: each prints why it fails and returns non-zero ---------------------------------------

# Every FROM names an image by digest (stages built earlier in the file are referred to by name).
check_dockerfile_pinned() {
	local file=$1 stages="" bad=0 image name
	while read -r image name; do
		if [[ " $stages " == *" $image "* ]]; then
			continue
		fi
		if [[ $image != *@sha256:* ]]; then
			echo "$file: base image $image is not pinned by digest"
			bad=1
		fi
		[[ -n $name ]] && stages="$stages $name"
	done < <(awk 'toupper($1) == "FROM" { n = ""; for (i = 3; i <= NF; i++) if (toupper($i) == "AS") n = $(i + 1); print $2, n }' "$file")
	return "$bad"
}

# The last stage (the image that ships) sets a numeric user other than 0.
check_dockerfile_nonroot() {
	local file=$1 user
	user=$(awk 'toupper($1) == "FROM" { u = "" } toupper($1) == "USER" { u = $2 } END { print u }' "$file")
	if [[ -z $user ]]; then
		echo "$file: the runtime stage sets no USER (it would run as root)"
		return 1
	fi
	if [[ ! $user =~ ^[0-9]+(:[0-9]+)?$ ]] || [[ ${user%%:*} == 0 ]]; then
		echo "$file: the runtime stage's USER $user is not a numeric non-root user"
		return 1
	fi
}

# node:<v> and golang:<v> in the Dockerfile are the versions mise.toml pins.
check_dockerfile_versions() {
	local file=$1 mise=$2 bad=0 tool image want
	for tool in node:node go:golang; do
		image=${tool#*:}
		want=$(awk -F'"' -v t="${tool%%:*}" '$0 ~ "^" t " *=" { print $2 }' "$mise")
		if ! grep -Eq "^FROM ${image}:${want//./\\.}-" "$file"; then
			echo "$file: the $image image is not version $want (mise.toml)"
			bad=1
		fi
	done
	return "$bad"
}

# The images a Compose file names, one per line, each YAML alias (`image: *name`) replaced by the value
# its anchor (`&name value`, on one line) gives; an alias with no anchor stays as written.
compose_images() {
	awk '
		{ for (i = 1; i < NF; i++) if ($i ~ /^&/) anchor[substr($i, 2)] = $(i + 1) }
		$1 == "image:" { images[++n] = $2 }
		END {
			for (i = 1; i <= n; i++) {
				name = substr(images[i], 2)
				print (images[i] ~ /^\*/ && name in anchor) ? anchor[name] : images[i]
			}
		}
	' "$1"
}

# Every image: in a Compose file is pinned by digest; crmd's comes from deploy/.env (CRM_IMAGE).
check_compose_pinned() {
	local file=$1 bad=0 image
	while read -r image; do
		[[ $image == *@sha256:* || $image == \$\{* ]] && continue
		echo "$file: image $image is not pinned by digest"
		bad=1
	done < <(compose_images "$file")
	return "$bad"
}

# The lines of one top-level service's block in a Compose file.
compose_service() {
	awk -v s="$2" '
		/^[^ #]/ { in_services = ($0 ~ /^services:/) ; svc = 0; next }
		in_services && /^  [A-Za-z0-9_-]+:/ { svc = ($0 ~ "^  " s ":") ; next }
		svc { print }
	' "$1"
}

# crmd's alias on edge with its default (`${CRM_EDGE_ALIAS:-crm-crmd}` gives `crm-crmd`), empty if none.
crmd_edge_alias() {
	compose_service "$1" crmd |
		awk '/^      edge:/ { e = 1; next } /^      [^ ]/ { e = 0 } e && /aliases:/ { print; exit }' |
		sed -nE 's/.*\$\{CRM_EDGE_ALIAS:-([A-Za-z0-9_.-]+)\}.*/\1/p'
}

# crmd publishes no ports and joins edge under the alias CRM_EDGE_ALIAS; edge is external.
check_crmd_network() {
	local file=$1 bad=0 crmd
	crmd=$(compose_service "$file" crmd)
	if [[ -z $crmd ]]; then
		echo "$file: no crmd service"
		return 1
	fi
	if grep -Eq '^    (ports|expose):' <<<"$crmd"; then
		echo "$file: crmd publishes ports (the shared Caddy reaches it over edge)"
		bad=1
	fi
	if ! grep -Eq '^      edge:' <<<"$crmd"; then
		echo "$file: crmd does not join the edge network"
		bad=1
	elif [[ -z $(crmd_edge_alias "$file") ]]; then
		echo "$file: crmd has no alias \${CRM_EDGE_ALIAS:-<default>} on edge (the bare name crmd is shared by every project on edge)"
		bad=1
	fi
	if ! awk '/^networks:/ { n = 1; next } /^[^ #]/ { n = 0 } n && /^  edge:/ { e = 1; next } n && e && /^  [^ ]/ { e = 0 } n && e && /external: true/ { found = 1 } END { exit !found }' "$file"; then
		echo "$file: the edge network is not external"
		bad=1
	fi
	return "$bad"
}

# db-init hands psql no password on its command line: psql reads them with \getenv.
check_dbinit_no_argv_secrets() {
	local file=$1 dbinit
	dbinit=$(compose_service "$file" db-init)
	if [[ -z $dbinit ]]; then
		echo "$file: no db-init service"
		return 1
	fi
	if grep -Eq '^ *psql .*PASSWORD' <<<"$dbinit"; then
		echo "$file: db-init passes a password on psql's command line (read it with \\getenv)"
		return 1
	fi
}

# The ${NAME...} references of a Compose file ($$ is a literal $ there, not a reference).
compose_vars() {
	sed -e 's/\$\$//g' "$1" | grep -Eo '\$\{[A-Z_][A-Z0-9_]*' | cut -c3- | sort -u
}

# The NAME= lines of an env file.
env_names() {
	grep -Eo '^[A-Z_][A-Z0-9_]*=' "$1" | tr -d = | sort -u
}

# .env.example lists every variable the Compose file reads, and nothing else.
check_env_example() {
	local compose=$1 example=$2 bad=0 name
	while read -r name; do
		echo "$example: misses $name, which $compose reads"
		bad=1
	done < <(comm -23 <(compose_vars "$compose") <(env_names "$example"))
	while read -r name; do
		echo "$example: lists $name, which $compose does not read"
		bad=1
	done < <(comm -13 <(compose_vars "$compose") <(env_names "$example"))
	return "$bad"
}

# The env file scripts/try.sh writes (its <<ENV here-document) lists every variable the Compose file
# reads, and nothing else, as .env.example does: a variable compose.yml comes to require fails the gate
# here rather than the first run the README sends people to.
check_try_env() {
	local compose=$1 script=$2 env status=0
	env=$(mktemp)
	sed -n '/<<ENV$/,/^ENV$/p' "$script" >"$env"
	if [[ ! -s $env ]]; then
		echo "$script: no <<ENV here-document found"
		status=1
	else
		# pipefail: the pipeline fails when check_env_example does.
		check_env_example "$compose" "$env" | sed "s|$env|$script's env file|" || status=1
	fi
	rm -f "$env"
	return "$status"
}

# Every published port of the overlay is bound to 127.0.0.1.
check_loopback_ports() {
	local file=$1 bad=0 port
	while read -r port; do
		[[ $port == \"127.0.0.1:* ]] && continue
		echo "$file: port $port is not bound to 127.0.0.1"
		bad=1
	done < <(awk '/^    ports:/ { p = 1; next } /^    [^ -]/ || /^  [^ ]/ { p = 0 } p && $1 == "-" { print $2 }' "$file")
	return "$bad"
}

# The site block serves the wildcard, proxies to crmd's edge alias in the Compose file (the same
# variable and default) and sets HSTS and nosniff.
check_caddy() {
	local file=$1 compose=$2 bad=0 want alias
	alias=$(crmd_edge_alias "$compose")
	if [[ -z $alias ]]; then
		echo "$compose: crmd has no alias \${CRM_EDGE_ALIAS:-<default>} on edge"
		bad=1
	elif ! grep -Eq "reverse_proxy \\{\\\$CRM_EDGE_ALIAS:${alias//./\\.}\\}:8080" "$file"; then
		echo "$file: does not proxy to {\$CRM_EDGE_ALIAS:$alias}:8080, crmd's alias on edge in $compose"
		bad=1
	fi
	for want in "^\\*\\.\\{\\\$CRM_BASE_DOMAIN\\} \\{" 'Strict-Transport-Security "max-age=[0-9]+' 'X-Content-Type-Options "nosniff"'; do
		if ! grep -Eq "$want" "$file"; then
			echo "$file: nothing matches $want"
			bad=1
		fi
	done
	return "$bad"
}

# The guide's shared-Caddy Compose file passes CRM_EDGE_ALIAS as ${CRM_EDGE_ALIAS:-<default>}, with the
# default crmd's alias has in the CRM's Compose file. Compose turns a bare ${CRM_EDGE_ALIAS} that is
# unset into an empty value, which Caddy's {$CRM_EDGE_ALIAS:<default>} does not replace by the
# default, so the site block would proxy to :8080, Caddy's own container.
check_guide_edge_alias() {
	local file=$1 compose=$2 alias
	alias=$(crmd_edge_alias "$compose")
	if [[ -z $alias ]]; then
		echo "$compose: crmd has no alias \${CRM_EDGE_ALIAS:-<default>} on edge"
		return 1
	fi
	if ! grep -Eq "^ +CRM_EDGE_ALIAS: \\\$\\{CRM_EDGE_ALIAS:-${alias//./\\.}\\}( |$)" "$file"; then
		echo "$file: the shared Caddy's environment does not set CRM_EDGE_ALIAS: \${CRM_EDGE_ALIAS:-$alias}"
		return 1
	fi
}

# Every module built into Caddy (`xcaddy build --with <module>`) names a version: an unpinned one
# builds whatever the module's default branch holds into the proxy that holds the TLS keys.
check_caddy_modules_pinned() {
	local bad=0 file module
	for file in "$@"; do
		while read -r module; do
			[[ $module == *@v* ]] && continue
			echo "$file: Caddy module $module is not pinned to a version (--with <module>@<version>)"
			bad=1
		done < <(grep -Eo -- '--with +[^ `)]+' "$file" | awk '{ print $2 }')
	done
	return "$bad"
}

# Every script is executable and stops at the first error.
check_scripts() {
	local bad=0 script
	for script in "$@"; do
		if [[ ! -x $script ]]; then
			echo "$script: not executable"
			bad=1
		fi
		if ! grep -q '^set -euo pipefail$' "$script"; then
			echo "$script: no 'set -euo pipefail'"
			bad=1
		fi
	done
	return "$bad"
}

# The release workflow's emulator (setup-qemu-action's image) and BuildKit (setup-buildx-action's
# driver-opts image) are pinned by digest: their defaults are moving tags, run privileged.
check_release_images_pinned() {
	local file=$1 out
	out=$(awk '
		/^ *- uses: / { step = "" }
		/^ *- uses: docker\/setup-qemu-action@/ { step = "qemu"; seen_qemu = 1 }
		/^ *- uses: docker\/setup-buildx-action@/ { step = "buildx"; seen_buildx = 1 }
		step == "qemu" && /^ +image: [^ ]+@sha256:[0-9a-f]+/ { qemu = 1 }
		step == "buildx" && /^ +driver-opts: .*image=[^ ,]+@sha256:[0-9a-f]+/ { buildx = 1 }
		END {
			if (seen_qemu && !qemu) print "setup-qemu-action: its image is not pinned by digest"
			if (seen_buildx && !buildx) print "setup-buildx-action: its BuildKit image (driver-opts: image=) is not pinned by digest"
		}' "$file")
	if [[ -n $out ]]; then
		echo "$file: $out"
		return 1
	fi
}

# The release workflow checks that the tagged commit is on main before it logs in to the registry.
check_release_from_main() {
	local file=$1 check="git merge-base --is-ancestor \"\$GITHUB_SHA\" origin/main" ancestor login
	ancestor=$(grep -nF "$check" "$file" | head -1 | cut -d: -f1)
	login=$(grep -n 'uses: docker/login-action@' "$file" | head -1 | cut -d: -f1)
	if [[ -z $ancestor || -z $login || $ancestor -gt $login ]]; then
		echo "$file: no check that the tagged commit is on main before docker/login-action"
		return 1
	fi
}

# A Compose overlay publishes and exposes nothing: the e2e runner joins the stack's network instead.
check_no_ports() {
	local file=$1
	if grep -Eq '^    (ports|expose):' "$file"; then
		echo "$file: a service publishes ports (the e2e runner reaches the stack on its own network)"
		return 1
	fi
}

# Mailpit, the slow suites' mail catcher, runs under both their profiles and nothing else (never in
# production, which sets no profile).
check_mailpit_profiles() {
	local file=$1 profiles
	profiles=$(compose_service "$file" mailpit | sed -nE 's/^    profiles: *\[(.*)\]/\1/p' | tr -d ' ')
	if [[ $profiles != "smoke,e2e" ]]; then
		echo "$file: Mailpit's profiles are [${profiles}], not [smoke, e2e]"
		return 1
	fi
}

# The exact version of a package in a package.json (its dependencies or devDependencies) and in the
# lockfile (packages["node_modules/<name>"].version).
package_json_version() {
	sed -nE "s/^ *\"${1//\//\\/}\": *\"([^\"]+)\",?$/\\1/p" "$2" | head -1
}
lock_version() {
	awk -v key="\"node_modules/$1\": {" 'index($0, key) { found = 1; next } found && /"version":/ { gsub(/[",]/, "", $2); print $2; exit }' "$2"
}

# The runner image's Playwright version (FROM mcr.microsoft.com/playwright:v<version>-…) is
# @playwright/test's, exactly, in package.json and the lockfile, and playwright-core's in the lockfile:
# the image's browsers are the builds that version drives (playwright.dev, "Docker").
check_playwright_version() {
	local dockerfile=$1 package=$2 lock=$3 image bad=0 name got
	image=$(sed -nE 's#^FROM mcr\.microsoft\.com/playwright:v([0-9][^-@ ]*)-.*#\1#p' "$dockerfile" | head -1)
	if [[ -z $image ]]; then
		echo "$dockerfile: no FROM mcr.microsoft.com/playwright:v<version>-<distribution>"
		return 1
	fi
	got=$(package_json_version @playwright/test "$package")
	if [[ $got != "$image" ]]; then
		echo "$package: @playwright/test is ${got:-missing}, the runner image's Playwright is $image"
		bad=1
	fi
	for name in @playwright/test playwright-core; do
		got=$(lock_version "$name" "$lock")
		if [[ $got != "$image" ]]; then
			echo "$lock: $name is ${got:-missing}, the runner image's Playwright is $image"
			bad=1
		fi
	done
	return "$bad"
}

# The e2e overlay's Keycloak is the server's tests' (testutil.KeycloakImage, pinned by digest): every
# Keycloak image the overlay names is that one, so `make e2e` and the server's tests run the same
# Keycloak, and a bump to one reaches the other.
check_keycloak_image() {
	local overlay=$1 go=$2 want bad=0 image count=0
	want=$(sed -nE 's/^const KeycloakImage = "([^"]+)"$/\1/p' "$go" | head -1)
	if [[ -z $want ]]; then
		echo "$go: no const KeycloakImage = \"<image>\""
		return 1
	fi
	while read -r image; do
		count=$((count + 1))
		if [[ $image != "$want" ]]; then
			echo "$overlay: Keycloak image $image is not testutil.KeycloakImage ($want)"
			bad=1
		fi
	done < <(compose_images "$overlay" | grep -F 'keycloak' || true)
	if ((count == 0)); then
		echo "$overlay: names no Keycloak image"
		return 1
	fi
	return "$bad"
}

# The runner checks at build time that the image's Node is mise.toml's (web/.npmrc: engine-strict), with
# the version scripts/e2e.sh passes as NODE_VERSION.
check_runner_node() {
	local dockerfile=$1 e2e=$2
	if ! grep -q '^ARG NODE_VERSION$' "$dockerfile" || ! grep -Fq "test \"\$(node --version)\" = \"v\$NODE_VERSION\"" "$dockerfile"; then
		echo "$dockerfile: does not check the image's Node against NODE_VERSION"
		return 1
	fi
	if ! grep -Fq -- "--build-arg \"NODE_VERSION=\$node_version\"" "$e2e" || ! grep -q 'mise.toml' "$e2e"; then
		echo "$e2e: does not build the runner with mise.toml's Node version as NODE_VERSION"
		return 1
	fi
}

# The runner starts with IPv6 off (scripts/e2e.sh): otherwise its eth0's IPv6 link-local address leaves
# the tentative state a second or two after start, Chromium takes that for a network change and fails
# the requests in flight with net::ERR_NETWORK_CHANGED (once the owner's setup, and so the whole run).
check_runner_no_ipv6() {
	local e2e=$1 run
	run=$(grep -F "docker run --name \"\$runner\" " "$e2e" || true)
	if [[ $run != *" --sysctl net.ipv6.conf.all.disable_ipv6=1 "* ]]; then
		echo "$e2e: does not start the runner with IPv6 off (--sysctl net.ipv6.conf.all.disable_ipv6=1)"
		return 1
	fi
}

# --- running them -------------------------------------------------------------------------------------

failed=()

# expect <pass|fail> <name> <command...>: runs one rule and records it when the outcome differs.
expect() {
	local want=$1 name=$2 out
	shift 2
	if out=$("$@" 2>&1); then
		if [[ $want == fail ]]; then
			failed+=("self-test: $name accepted a file that breaks it")
		fi
	else
		if [[ $want == pass ]]; then
			printf '%s\n' "$out"
			failed+=("$name")
		fi
	fi
}

dockerfile=$root/Dockerfile
compose=$root/deploy/compose.yml
smoke_overlay=$root/deploy/compose.smoke.yml
try_overlay=$root/deploy/compose.try.yml
example=$root/deploy/.env.example
caddy=$root/deploy/caddy/crm.caddy
guide=$root/deploy/README.md
mise=$root/mise.toml
e2e_overlay=$root/deploy/compose.e2e.yml
runner=$root/web/e2e/Dockerfile
e2e_script=$root/scripts/e2e.sh
package=$root/web/package.json
try_script=$root/scripts/try.sh
release=$root/.github/workflows/release.yml
lock=$root/web/package-lock.json
keycloak_go=$root/server/internal/testutil/keycloak.go

expect pass "Dockerfile base images pinned" check_dockerfile_pinned "$dockerfile"
expect pass "Dockerfile runs as non-root" check_dockerfile_nonroot "$dockerfile"
expect pass "Dockerfile versions follow mise.toml" check_dockerfile_versions "$dockerfile" "$mise"
expect pass "compose images pinned" check_compose_pinned "$compose"
expect pass "crmd: no ports, on edge" check_crmd_network "$compose"
expect pass "db-init: no passwords in argv" check_dbinit_no_argv_secrets "$compose"
expect pass ".env.example matches compose" check_env_example "$compose" "$example"
expect pass "smoke overlay on loopback only" check_loopback_ports "$smoke_overlay"
expect pass "try.sh's env file matches compose" check_try_env "$compose" "$try_script"
expect pass "release images pinned" check_release_images_pinned "$release"
expect pass "release only from main" check_release_from_main "$release"
expect pass "try overlay on loopback only" check_loopback_ports "$try_overlay"
expect pass "Caddy site block" check_caddy "$caddy" "$compose"
expect pass "Caddy modules pinned" check_caddy_modules_pinned "$guide" "$caddy"
expect pass "guide passes crmd's edge alias to Caddy" check_guide_edge_alias "$guide" "$compose"
expect pass "scripts are strict and executable" check_scripts "$root"/scripts/*.sh
expect pass "e2e overlay publishes nothing" check_no_ports "$e2e_overlay"
expect pass "e2e overlay images pinned" check_compose_pinned "$e2e_overlay"
expect pass "Mailpit under the smoke and e2e profiles" check_mailpit_profiles "$compose"
expect pass "e2e overlay's Keycloak is the server tests'" check_keycloak_image "$e2e_overlay" "$keycloak_go"
expect pass "e2e runner image pinned" check_dockerfile_pinned "$runner"
expect pass "e2e runner runs as non-root" check_dockerfile_nonroot "$runner"
expect pass "e2e runner's Playwright is @playwright/test's" check_playwright_version "$runner" "$package" "$lock"
expect pass "e2e runner's Node is mise.toml's" check_runner_node "$runner" "$e2e_script"
expect pass "e2e runner starts with IPv6 off" check_runner_no_ipv6 "$e2e_script"

# The self-test: each rule fails on a copy of the real file that breaks it.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# awk, not sed's `0,/re/` address: that is GNU sed's alone, and BSD sed (macOS) writes an empty file,
# which every rule accepts.
awk '!done && /^FROM node:/ { sub(/@sha256:[0-9a-f]+/, ""); done = 1 } { print }' "$dockerfile" >"$tmp/Dockerfile.unpinned"
expect fail "Dockerfile base images pinned" check_dockerfile_pinned "$tmp/Dockerfile.unpinned"
sed -E '/^USER /d' "$dockerfile" >"$tmp/Dockerfile.nouser"
expect fail "Dockerfile runs as non-root" check_dockerfile_nonroot "$tmp/Dockerfile.nouser"
sed -E 's/^USER .*/USER 0:0/' "$dockerfile" >"$tmp/Dockerfile.root"
expect fail "Dockerfile runs as non-root" check_dockerfile_nonroot "$tmp/Dockerfile.root"
sed -E 's/^(go = )"[^"]*"/\1"0.0.1"/' "$mise" >"$tmp/mise.toml"
expect fail "Dockerfile versions follow mise.toml" check_dockerfile_versions "$dockerfile" "$tmp/mise.toml"
awk '!done && /^    image: postgres:/ { sub(/@sha256:[0-9a-f]+/, ""); done = 1 } { print }' "$compose" >"$tmp/compose.unpinned.yml"
expect fail "compose images pinned" check_compose_pinned "$tmp/compose.unpinned.yml"
sed -E 's/^(    stop_grace_period:.*)$/\1\n    ports: ["8080:8080"]/' "$compose" >"$tmp/compose.ports.yml"
expect fail "crmd: no ports, on edge" check_crmd_network "$tmp/compose.ports.yml"
sed -E '/^      edge:$/,/^        aliases:/d' "$compose" >"$tmp/compose.noedge.yml"
expect fail "crmd: no ports, on edge" check_crmd_network "$tmp/compose.noedge.yml"
sed -E '/^        aliases: \["\$\{CRM_EDGE_ALIAS/d' "$compose" >"$tmp/compose.noalias.yml"
expect fail "crmd: no ports, on edge" check_crmd_network "$tmp/compose.noalias.yml"
sed -E 's/^( *psql .*ON_ERROR_STOP=1)/\1 -v owner_pw="CRM_OWNER_PASSWORD"/' "$compose" >"$tmp/compose.argv.yml"
expect fail "db-init: no passwords in argv" check_dbinit_no_argv_secrets "$tmp/compose.argv.yml"
sed -E '/^CRM_SESSION_KEY=/d' "$example" >"$tmp/env.missing"
expect fail ".env.example matches compose" check_env_example "$compose" "$tmp/env.missing"
{ cat "$example"; echo "CRM_UNUSED="; } >"$tmp/env.extra"
expect fail ".env.example matches compose" check_env_example "$compose" "$tmp/env.extra"
sed -E 's/"127\.0\.0\.1::8080"/"8080"/' "$smoke_overlay" >"$tmp/smoke.open.yml"
expect fail "smoke overlay on loopback only" check_loopback_ports "$tmp/smoke.open.yml"
sed -E '/^CRM_SESSION_KEY=/d' "$try_script" >"$tmp/try.missing.sh"
expect fail "try.sh's env file matches compose" check_try_env "$compose" "$tmp/try.missing.sh"
sed -E 's/^(CRM_EDGE_ALIAS=.*)$/\1\nCRM_UNUSED=/' "$try_script" >"$tmp/try.extra.sh"
expect fail "try.sh's env file matches compose" check_try_env "$compose" "$tmp/try.extra.sh"
sed -E 's/^( +image: tonistiigi\/binfmt:[^@]+)@sha256:[0-9a-f]+/\1/' "$release" >"$tmp/release.qemu.yml"
expect fail "release images pinned" check_release_images_pinned "$tmp/release.qemu.yml"
sed -E '/^ +driver-opts: image=moby\/buildkit/d' "$release" >"$tmp/release.buildkit.yml"
expect fail "release images pinned" check_release_images_pinned "$tmp/release.buildkit.yml"
sed -E '/git merge-base --is-ancestor/d' "$release" >"$tmp/release.anybranch.yml"
expect fail "release only from main" check_release_from_main "$tmp/release.anybranch.yml"
sed -E 's/"127\.0\.0\.1:/"/' "$try_overlay" >"$tmp/try.open.yml"
expect fail "try overlay on loopback only" check_loopback_ports "$tmp/try.open.yml"
sed -E '/Strict-Transport-Security/d' "$caddy" >"$tmp/crm.nohsts.caddy"
expect fail "Caddy site block" check_caddy "$tmp/crm.nohsts.caddy" "$compose"
sed -E 's/reverse_proxy \{[^}]*\}:8080/reverse_proxy crmd:8080/' "$caddy" >"$tmp/crm.barename.caddy"
expect fail "Caddy site block" check_caddy "$tmp/crm.barename.caddy" "$compose"
sed -E 's/(CRM_EDGE_ALIAS:-)[A-Za-z0-9_.-]+/\1other-crmd/' "$compose" >"$tmp/compose.otheralias.yml"
expect fail "Caddy site block" check_caddy "$caddy" "$tmp/compose.otheralias.yml"
sed -E 's#(caddy-dns/cloudflare)@v[0-9.]+#\1#' "$guide" >"$tmp/README.unpinned.md"
expect fail "Caddy modules pinned" check_caddy_modules_pinned "$tmp/README.unpinned.md"
sed -E 's#(caddy-dns/cloudflare)@v[0-9.]+#\1#' "$caddy" >"$tmp/crm.unpinned.caddy"
expect fail "Caddy modules pinned" check_caddy_modules_pinned "$tmp/crm.unpinned.caddy"
sed -E 's/^( +CRM_EDGE_ALIAS: .\{CRM_EDGE_ALIAS):-[A-Za-z0-9_.-]+\}/\1}/' "$guide" >"$tmp/README.nodefault.md"
expect fail "guide passes crmd's edge alias to Caddy" check_guide_edge_alias "$tmp/README.nodefault.md" "$compose"
expect fail "guide passes crmd's edge alias to Caddy" check_guide_edge_alias "$guide" "$tmp/compose.otheralias.yml"
printf '#!/usr/bin/env bash\necho hi\n' >"$tmp/lax.sh"
chmod +x "$tmp/lax.sh"
expect fail "scripts are strict and executable" check_scripts "$tmp/lax.sh"
printf 'services:\n  crmd:\n    ports:\n      - "127.0.0.1::8080"\n' >"$tmp/e2e.ports.yml"
expect fail "e2e overlay publishes nothing" check_no_ports "$tmp/e2e.ports.yml"
sed -E 's/^(    profiles: )\[smoke, e2e\]/\1[smoke]/' "$compose" >"$tmp/compose.noe2e.yml"
expect fail "Mailpit under the smoke and e2e profiles" check_mailpit_profiles "$tmp/compose.noe2e.yml"
sed -E 's/^(x-keycloak-image: &keycloak-image [^@]+)@sha256:[0-9a-f]+/\1/' "$e2e_overlay" >"$tmp/e2e.unpinned.yml"
expect fail "e2e overlay images pinned" check_compose_pinned "$tmp/e2e.unpinned.yml"
sed -E 's/^(const KeycloakImage = "[^@]+@sha256:)[0-9a-f]+/\1'"$(printf '0%.0s' {1..64})"'/' "$keycloak_go" >"$tmp/keycloak.go"
expect fail "e2e overlay's Keycloak is the server tests'" check_keycloak_image "$e2e_overlay" "$tmp/keycloak.go"
awk '!done && /^    image: \*keycloak-image$/ { $0 = "    image: quay.io/keycloak/keycloak:0.0.1@sha256:" sprintf("%064d", 0); done = 1 } { print }' "$e2e_overlay" >"$tmp/e2e.otherkeycloak.yml"
expect fail "e2e overlay's Keycloak is the server tests'" check_keycloak_image "$tmp/e2e.otherkeycloak.yml" "$keycloak_go"
sed -E '/keycloak/d' "$e2e_overlay" >"$tmp/e2e.nokeycloak.yml"
expect fail "e2e overlay's Keycloak is the server tests'" check_keycloak_image "$tmp/e2e.nokeycloak.yml" "$keycloak_go"
sed -E 's#^(FROM mcr\.microsoft\.com/playwright:[^@ ]*)@sha256:[0-9a-f]+#\1#' "$runner" >"$tmp/Dockerfile.runner.unpinned"
expect fail "e2e runner image pinned" check_dockerfile_pinned "$tmp/Dockerfile.runner.unpinned"
sed -E '/^USER /d' "$runner" >"$tmp/Dockerfile.runner.root"
expect fail "e2e runner runs as non-root" check_dockerfile_nonroot "$tmp/Dockerfile.runner.root"
sed -E 's#^(FROM mcr\.microsoft\.com/playwright:v)[0-9.]+-#\10.0.1-#' "$runner" >"$tmp/Dockerfile.runner.other"
expect fail "e2e runner's Playwright is @playwright/test's" check_playwright_version "$tmp/Dockerfile.runner.other" "$package" "$lock"
sed -E 's#("@playwright/test": )"[^"]+"#\1"0.0.1"#' "$package" >"$tmp/package.json"
expect fail "e2e runner's Playwright is @playwright/test's" check_playwright_version "$runner" "$tmp/package.json" "$lock"
awk '/"node_modules\/playwright-core": \{/ { f = 1 } f && /"version":/ { sub(/"[0-9][^"]*"/, "\"0.0.1\""); f = 0 } { print }' "$lock" >"$tmp/package-lock.json"
expect fail "e2e runner's Playwright is @playwright/test's" check_playwright_version "$runner" "$package" "$tmp/package-lock.json"
sed -E '/^ARG NODE_VERSION$/d' "$runner" >"$tmp/Dockerfile.runner.nonode"
expect fail "e2e runner's Node is mise.toml's" check_runner_node "$tmp/Dockerfile.runner.nonode" "$e2e_script"
sed -E "s/--build-arg \"NODE_VERSION=\\\$node_version\" //" "$e2e_script" >"$tmp/e2e.nonode.sh"
expect fail "e2e runner's Node is mise.toml's" check_runner_node "$runner" "$tmp/e2e.nonode.sh"
sed -E 's/ --sysctl net\.ipv6\.conf\.all\.disable_ipv6=1//' "$e2e_script" >"$tmp/e2e.ipv6.sh"
expect fail "e2e runner starts with IPv6 off" check_runner_no_ipv6 "$tmp/e2e.ipv6.sh"

# stack_server_errors over a crmd log: declared errors pass, an undeclared one and a declared one crmd
# never logged fail, and lines below error level never count.
cat >"$tmp/crmd.log" <<'LOG'
{"time":"2026-12-15T10:00:00Z","level":"INFO","msg":"listening","addr":":8080"}
{"time":"2026-12-15T10:00:01Z","level":"ERROR","msg":"client error","kind":"csp","path":"/e2e-harness-1"}
{"time":"2026-12-15T10:00:02Z","level":"WARN","msg":"e2e-harness-2"}
LOG
printf 'e2e-harness-1\n' >"$tmp/declared"
printf 'e2e-harness-1\ne2e-harness-2\n' >"$tmp/declared.unseen"
grep -v ERROR "$tmp/crmd.log" >"$tmp/crmd.clean.log"
expect pass "crmd log check accepts declared errors" stack_server_errors "$tmp/crmd.log" "$tmp/declared"
expect pass "crmd log check accepts a log without errors" stack_server_errors "$tmp/crmd.clean.log" "$tmp/none"
expect fail "crmd log check refuses an undeclared error" stack_server_errors "$tmp/crmd.log" "$tmp/none"
expect fail "crmd log check refuses a declared error crmd never logged" stack_server_errors "$tmp/crmd.log" "$tmp/declared.unseen"
# A crash writes plain text, not slog JSON: a panic, a Go fatal error and its stack trace all count.
{
	cat "$tmp/crmd.clean.log"
	printf 'panic: runtime error: invalid memory address or nil pointer dereference\n'
	printf 'goroutine 42 [running]:\n\tcrm/internal/auth.(*Service).send(...)\n'
} >"$tmp/crmd.panic.log"
{
	cat "$tmp/crmd.clean.log"
	printf 'fatal error: concurrent map writes\n'
} >"$tmp/crmd.fatal.log"
printf '\n' >>"$tmp/crmd.clean.log"
expect pass "crmd log check ignores empty lines" stack_server_errors "$tmp/crmd.clean.log" "$tmp/none"
expect fail "crmd log check refuses a panic (a line that is not slog JSON)" stack_server_errors "$tmp/crmd.panic.log" "$tmp/none"
expect fail "crmd log check refuses a Go fatal error" stack_server_errors "$tmp/crmd.fatal.log" "$tmp/none"
# A failed run prints crmd's last log lines, unless its log was checked and found clean: then the
# failure is elsewhere (Playwright's), and crmd's declared error lines would bury the tests that failed
# under the last lines a caller keeps (a harness CSP line once was all a failed gate showed).
cleanup_output() {
	(
		compose() { echo "crmd log tail"; }
		stack_suite=e2e stack_started=1 stack_keep=1 stack_work="" stack_edge="" stack_log_clean=""
		if [[ $1 == checked ]]; then stack_log_checked; fi
		stack_cleanup 1 2>&1 || true
	)
}
cleanup_prints_crmd_log() { [[ $(cleanup_output "$1") == *"crmd log tail"* ]]; }
expect pass "a failed run prints crmd's last log lines" cleanup_prints_crmd_log unchecked
expect fail "a failed run after crmd's log was found clean prints no crmd log lines" cleanup_prints_crmd_log checked
# A crmd container Docker restarted (restart: unless-stopped) fails the run, however clean its log.
expect pass "crmd restart check accepts a container that never restarted" stack_no_restarts 0
expect fail "crmd restart check refuses a restarted container" stack_no_restarts 1

if ((${#failed[@]})); then
	printf 'deploy_test: FAILED: %s\n' "${failed[@]}" >&2
	exit 1
fi
echo "deploy_test: all deployment rules hold (and each fails on a file that breaks it)"
