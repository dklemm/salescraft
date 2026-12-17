#!/usr/bin/env bash
# Backs up the CRM's database (docs/SPEC.md §4.6: nightly pg_dump, deploy/README.md "Backups"): a
# pg_dump in custom format of the database crm, taken in the running postgres service, written to
# <dir>/crm-<UTC time>.dump (readable by its owner only). Dumps older than CRM_BACKUP_KEEP_DAYS days
# (default 14) in <dir> are deleted afterwards. Prints the new dump's path.
#
#   scripts/backup.sh <dir>
#
# Compose finds the project as usual: COMPOSE_FILE, COMPOSE_PROJECT_NAME and the like when set,
# otherwise deploy/compose.yml with deploy/.env. Restore with scripts/restore.sh.
set -euo pipefail

if [[ $# -ne 1 ]]; then
	echo "usage: $0 <backup-directory>" >&2
	exit 2
fi
dir=$1
keep=${CRM_BACKUP_KEEP_DAYS:-14}
if [[ ! $keep =~ ^[0-9]+$ ]]; then
	echo "backup: CRM_BACKUP_KEEP_DAYS must be a whole number of days, not '$keep'" >&2
	exit 2
fi

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
export COMPOSE_FILE="${COMPOSE_FILE:-$here/../deploy/compose.yml}"

umask 077
mkdir -p "$dir"
dump="$dir/crm-$(date -u +%Y%m%dT%H%M%SZ).dump"
partial="$dump.partial"
trap 'rm -f "$partial"' EXIT

# As the cluster's superuser over the container's local socket, so the dump holds every table whatever
# its row-level security.
"$here/compose.sh" exec -T postgres pg_dump --username=postgres --dbname=crm --format=custom >"$partial"
# A dump that pg_restore cannot read is no backup. It reads the whole dump (as SQL, thrown away): `--list`
# reads only the table of contents, so it passes a dump cut short after it, and exits before the Docker CLI
# has sent the rest, which then fails with "read unixpacket …/attach: connection reset by peer".
"$here/compose.sh" exec -T postgres pg_restore --file=/dev/null <"$partial"
mv "$partial" "$dump"
trap - EXIT

find "$dir" -maxdepth 1 -name 'crm-*.dump' -type f -mtime "+$keep" -delete
echo "$dump"
