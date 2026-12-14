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
#   - deploy/.env.example lists exactly the variables deploy/compose.yml reads;
#   - the smoke overlay publishes on the loopback interface only;
#   - the Caddy site block proxies to crmd's edge alias on 8080, serves the wildcard and sets HSTS and
#     nosniff;
#   - the guide's shared-Caddy Compose file passes CRM_EDGE_ALIAS with crmd's default, so an empty or
#     unset value gives the same alias on both sides (Caddy's {$VAR:default} ignores the default
#     when the variable is set but empty);
#   - every Caddy module the guide and the site block build in (xcaddy --with) is pinned to a version;
#   - every script in scripts/ is executable and runs with `set -euo pipefail`.
# Exits non-zero naming every rule that failed.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/.." && pwd)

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

# Every image: in a Compose file is pinned by digest; crmd's comes from deploy/.env (CRM_IMAGE).
check_compose_pinned() {
	local file=$1 bad=0 image
	while read -r image; do
		[[ $image == *@sha256:* || $image == \$\{* ]] && continue
		echo "$file: image $image is not pinned by digest"
		bad=1
	done < <(awk '$1 == "image:" { print $2 }' "$file")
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
example=$root/deploy/.env.example
caddy=$root/deploy/caddy/crm.caddy
guide=$root/deploy/README.md
mise=$root/mise.toml

expect pass "Dockerfile base images pinned" check_dockerfile_pinned "$dockerfile"
expect pass "Dockerfile runs as non-root" check_dockerfile_nonroot "$dockerfile"
expect pass "Dockerfile versions follow mise.toml" check_dockerfile_versions "$dockerfile" "$mise"
expect pass "compose images pinned" check_compose_pinned "$compose"
expect pass "crmd: no ports, on edge" check_crmd_network "$compose"
expect pass "db-init: no passwords in argv" check_dbinit_no_argv_secrets "$compose"
expect pass ".env.example matches compose" check_env_example "$compose" "$example"
expect pass "smoke overlay on loopback only" check_loopback_ports "$smoke_overlay"
expect pass "Caddy site block" check_caddy "$caddy" "$compose"
expect pass "Caddy modules pinned" check_caddy_modules_pinned "$guide" "$caddy"
expect pass "guide passes crmd's edge alias to Caddy" check_guide_edge_alias "$guide" "$compose"
expect pass "scripts are strict and executable" check_scripts "$root"/scripts/*.sh

# The self-test: each rule fails on a copy of the real file that breaks it.
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

sed -E '0,/^FROM node:/s/^(FROM node:[^@ ]*)@sha256:[0-9a-f]+/\1/' "$dockerfile" >"$tmp/Dockerfile.unpinned"
expect fail "Dockerfile base images pinned" check_dockerfile_pinned "$tmp/Dockerfile.unpinned"
sed -E '/^USER /d' "$dockerfile" >"$tmp/Dockerfile.nouser"
expect fail "Dockerfile runs as non-root" check_dockerfile_nonroot "$tmp/Dockerfile.nouser"
sed -E 's/^USER .*/USER 0:0/' "$dockerfile" >"$tmp/Dockerfile.root"
expect fail "Dockerfile runs as non-root" check_dockerfile_nonroot "$tmp/Dockerfile.root"
sed -E 's/^(go = )"[^"]*"/\1"0.0.1"/' "$mise" >"$tmp/mise.toml"
expect fail "Dockerfile versions follow mise.toml" check_dockerfile_versions "$dockerfile" "$tmp/mise.toml"
sed -E '0,/^    image: postgres:/s/@sha256:[0-9a-f]+//' "$compose" >"$tmp/compose.unpinned.yml"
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

if ((${#failed[@]})); then
	printf 'deploy_test: FAILED: %s\n' "${failed[@]}" >&2
	exit 1
fi
echo "deploy_test: all deployment rules hold (and each fails on a file that breaks it)"
