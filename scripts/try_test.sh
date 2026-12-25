#!/usr/bin/env bash
# scripts/try.sh's handling of a demo database whose secrets are gone (make test-deploy), run against a
# fake docker so it needs no Docker and builds nothing:
#   - started without deploy/try.env while the database volume exists, it refuses and writes no new
#     secrets, which the database would turn down ("password authentication failed");
#   - started without either, it goes on to build the image;
#   - `down` without deploy/try.env still removes the project's containers, volumes and network.
#
#   scripts/try_test.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failed=()

# A copy of the repository's layout that try.sh needs, and a docker that logs its arguments. It answers
# as a Docker holding the volume when FAKE_VOLUME is set, and fails `docker build` so a start stops
# there.
mkdir -p "$tmp/repo/scripts" "$tmp/repo/deploy" "$tmp/bin"
cp "$root/scripts/try.sh" "$tmp/repo/scripts/try.sh"
cat >"$tmp/bin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >>"$FAKE_LOG"
case "$1 ${2:-}" in
"volume inspect") [[ -n ${FAKE_VOLUME:-} ]] ;;
"volume ls") [[ -n ${FAKE_VOLUME:-} ]] && echo crm-try_pgdata ;;
"ps -aq") [[ -n ${FAKE_VOLUME:-} ]] && echo c0ffee ;;
"build "*) exit 1 ;;
*) exit 0 ;;
esac
FAKE
chmod +x "$tmp/bin/docker"

# run <volume?> <args...>: runs the copy of try.sh with a fresh log; prints its output.
run() {
	local volume=$1
	shift
	: >"$tmp/log"
	rm -f "$tmp/repo/deploy/try.env"
	PATH="$tmp/bin:$PATH" FAKE_LOG="$tmp/log" FAKE_VOLUME=$volume "$tmp/repo/scripts/try.sh" "$@" 2>&1
}

check() {
	local name=$1
	shift
	"$@" || failed+=("$name")
}

if out=$(run yes); then
	failed+=("start with the volume and no env file: exited 0")
fi
check "start with the volume and no env file: says the secrets are gone" grep -q "secrets" <<<"$out"
check "start with the volume and no env file: writes no env file" test ! -e "$tmp/repo/deploy/try.env"
check "start with the volume and no env file: builds nothing" bash -c '! grep -q "^docker build" "$1"' _ "$tmp/log"

run "" >/dev/null || true
check "start with neither: goes on to build" grep -q "^docker build" "$tmp/log"

if ! out=$(run yes down); then
	printf '%s\n' "$out"
	failed+=("down without the env file: failed")
fi
check "down without the env file: removes the containers" grep -q "^docker rm -f c0ffee" "$tmp/log"
check "down without the env file: removes the volume" grep -q "^docker volume rm crm-try_pgdata" "$tmp/log"
check "down without the env file: removes the network" grep -q "^docker network rm crm-try-edge" "$tmp/log"

if ((${#failed[@]})); then
	printf 'try_test: FAILED: %s\n' "${failed[@]}" >&2
	exit 1
fi
echo "try_test: try.sh refuses a database without its secrets, and down removes it without them"
