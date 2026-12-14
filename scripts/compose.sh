#!/usr/bin/env bash
# Runs Docker Compose with the arguments given: `docker compose` when the Docker CLI has the plugin,
# otherwise the standalone Compose binary pinned below (version and SHA-256 per platform), fetched
# once into the user's cache and checked before it runs. Used by smoke.sh, backup.sh and restore.sh.
#
#   scripts/compose.sh <compose arguments...>
set -euo pipefail

COMPOSE_VERSION=5.8.1

if docker compose version >/dev/null 2>&1; then
	exec docker compose "$@"
fi

case "$(uname -s)-$(uname -m)" in
Linux-x86_64)
	asset=docker-compose-linux-x86_64
	sha256=cf2713394ca63900da5d00e0be12045634cea93a504e1ab2f2ae24eed7f2d359
	;;
Linux-aarch64 | Linux-arm64)
	asset=docker-compose-linux-aarch64
	sha256=e169103deb35aa6633a78eca0a2a0658275d573dd689a33c839c71badfa00cce
	;;
Darwin-arm64)
	asset=docker-compose-darwin-aarch64
	sha256=775ddf9cfad37b21a29dd83707481d3806c2a83ed2139bc5f19543857d341d81
	;;
Darwin-x86_64)
	asset=docker-compose-darwin-x86_64
	sha256=59ddcb7f6a077b2b11b361fca4c62a1de20fd44054ec6c98188c9bb993db4fbb
	;;
*)
	echo "compose.sh: no docker compose plugin, and no pinned Compose binary for $(uname -s)-$(uname -m)" >&2
	exit 1
	;;
esac

sha256_of() {
	if command -v sha256sum >/dev/null; then
		sha256sum "$1" | cut -d' ' -f1
	else
		shasum -a 256 "$1" | cut -d' ' -f1
	fi
}

dir="${XDG_CACHE_HOME:-$HOME/.cache}/crm/compose-$COMPOSE_VERSION"
bin="$dir/$asset"
if [[ ! -x $bin ]]; then
	mkdir -p "$dir"
	tmp=$(mktemp "$dir/.download.XXXXXX")
	trap 'rm -f "$tmp"' EXIT
	echo "compose.sh: fetching Docker Compose $COMPOSE_VERSION ($asset)" >&2
	curl -fsSL --retry 3 -o "$tmp" "https://github.com/docker/compose/releases/download/v$COMPOSE_VERSION/$asset"
	actual=$(sha256_of "$tmp")
	if [[ $actual != "$sha256" ]]; then
		echo "compose.sh: $asset has SHA-256 $actual, expected $sha256; not using it" >&2
		exit 1
	fi
	chmod 0755 "$tmp"
	mv "$tmp" "$bin"
	trap - EXIT
fi
exec "$bin" "$@"
