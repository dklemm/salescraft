#!/usr/bin/env bash
# Restores the CRM's database from a dump of scripts/backup.sh (deploy/README.md "Restore"), replacing
# everything in it. crmd is stopped meanwhile. The dump is first restored into a database of its own
# (crm_restoring); only when that succeeds is the current database dropped and the restored one
# renamed to crm, so a failed restore leaves the current data as it was (and starts crmd on it again).
#
#   scripts/restore.sh --yes <dump-file>
#
# The roles (crm_owner, crm_app) are not in a dump: the db-init service creates them at every start.
# Compose finds the project as scripts/backup.sh does.
set -euo pipefail

if [[ $# -ne 2 || $1 != --yes ]]; then
	echo "usage: $0 --yes <dump-file>   (replaces the current database with the dump)" >&2
	exit 2
fi
dump=$2
if [[ ! -r $dump ]]; then
	echo "restore: cannot read $dump" >&2
	exit 2
fi

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
export COMPOSE_FILE="${COMPOSE_FILE:-$here/../deploy/compose.yml}"
compose() { "$here/compose.sh" "$@"; }
psql_admin() { compose exec -T postgres psql -X -q --username=postgres --dbname=postgres -v ON_ERROR_STOP=1 "$@"; }

echo "restore: stopping crmd"
compose stop crmd

echo "restore: restoring $dump into crm_restoring"
psql_admin -c 'DROP DATABASE IF EXISTS crm_restoring' -c 'CREATE DATABASE crm_restoring OWNER crm_owner'
if ! compose exec -T postgres pg_restore --username=postgres --dbname=crm_restoring --exit-on-error --no-password <"$dump"; then
	psql_admin -c 'DROP DATABASE IF EXISTS crm_restoring'
	compose start crmd
	echo "restore: the dump could not be restored; the database crm is unchanged and crmd runs on it" >&2
	exit 1
fi

echo "restore: replacing crm with the restored database"
psql_admin -c 'DROP DATABASE IF EXISTS crm WITH (FORCE)' -c 'ALTER DATABASE crm_restoring RENAME TO crm'

echo "restore: starting crmd"
compose start crmd
