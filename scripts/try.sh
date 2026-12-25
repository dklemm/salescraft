#!/usr/bin/env bash
# Tries the CRM on this machine in one command: builds the image (or runs CRM_IMAGE), starts Postgres
# and crmd as the Compose project crm-try with throwaway secrets, creates the workspace "demo", fills it
# with the demo data (crmd admin seed-demo) and prints the owner's one-time link to set a password.
# Nothing is published beyond http://localhost:<port>. Not for production: deploy/README.md is.
#
#   scripts/try.sh          start (again); the workspace and its data are kept between runs
#   scripts/try.sh down     stop, and delete the data, the secrets and the network
#
# Needs Docker with Compose (or scripts/compose.sh fetches it), git, openssl and curl.
# Environment: CRM_TRY_PORT (default: the port of the run before, else 8080; a new port also moves the
# links in emails to it); CRM_IMAGE to run a published image instead of building one
# (e.g. ghcr.io/<owner>/<repository>:<version>).
set -euo pipefail

cd "$(dirname "$0")/.."

project=crm-try
env_file=deploy/try.env
network=crm-try-edge
# Written to the env file once the workspace is created, filled and its link printed: a later run that
# finds the workspace without it knows the first setup stopped half way.
done_marker="# try: set up"
previous_port=""
if [[ -f $env_file ]]; then
	previous_port=$(sed -nE 's|^CRM_PUBLIC_URL=http://localhost:([0-9]+)$|\1|p' "$env_file")
fi
port=${CRM_TRY_PORT:-${previous_port:-8080}}
url="http://localhost:$port"

compose() {
	CRM_TRY_PORT=$port scripts/compose.sh -p "$project" --env-file "$env_file" \
		-f deploy/compose.yml -f deploy/compose.try.yml "$@"
}

if [[ ${1:-} == down ]]; then
	if [[ -f $env_file ]]; then
		compose down --volumes --remove-orphans
		rm -f "$env_file"
	else
		# Without the env file Compose can't read its files, so remove what it made by its project label:
		# a database left from an earlier run would refuse the next run's new passwords.
		label=com.docker.compose.project=$project
		docker ps -aq --filter "label=$label" | xargs docker rm -f >/dev/null 2>&1 || true
		docker volume ls -q --filter "label=$label" | xargs docker volume rm >/dev/null 2>&1 || true
	fi
	docker network rm "$network" >/dev/null 2>&1 || true
	echo "try: stopped; the demo workspace and its data are deleted"
	exit 0
fi
if [[ $# -gt 0 ]]; then
	echo "usage: scripts/try.sh [down]" >&2
	exit 2
fi

# The database keeps the passwords of the env file it was created with: new ones would lock crmd out.
if [[ ! -f $env_file ]] && docker volume inspect "${project}_pgdata" >/dev/null 2>&1; then
	cat >&2 <<MSG
try: the demo database from an earlier run exists, but its secrets ($env_file) are gone.
Delete it and start over with:
  scripts/try.sh down && scripts/try.sh
MSG
	exit 1
fi

image=${CRM_IMAGE:-crm:try}
if [[ -z ${CRM_IMAGE:-} ]]; then
	echo "try: building the image $image (a few minutes the first time)"
	docker build --build-arg VERSION="$(git describe --always --dirty 2>/dev/null || echo dev)" -t "$image" .
fi

if [[ ! -f $env_file ]]; then
	# Throwaway secrets, readable by this user only; deleted by `scripts/try.sh down`.
	(
		umask 077
		cat >"$env_file" <<ENV
CRM_IMAGE=$image
POSTGRES_PASSWORD=$(openssl rand -hex 32)
CRM_OWNER_PASSWORD=$(openssl rand -hex 32)
CRM_APP_PASSWORD=$(openssl rand -hex 32)
CRM_BASE_DOMAIN=
CRM_SINGLE_WORKSPACE=demo
CRM_PUBLIC_URL=$url
CRM_SMTP_URL=
CRM_SESSION_KEY=$(openssl rand -base64 32)
CRM_INGEST_KEY=$(openssl rand -base64 32)
CRM_QUERY_TOOL=on
CRM_OIDC_PRIVATE_ISSUERS=off
OTEL_EXPORTER_OTLP_ENDPOINT=
CRM_EDGE_NETWORK=$network
CRM_EDGE_ALIAS=crm-try-crmd
ENV
	)
else
	# The image and the address may differ from the run before (CRM_IMAGE, CRM_TRY_PORT): the links
	# crmd puts in emails follow CRM_PUBLIC_URL.
	sed -i.bak -e "s|^CRM_IMAGE=.*|CRM_IMAGE=$image|" -e "s|^CRM_PUBLIC_URL=.*|CRM_PUBLIC_URL=$url|" "$env_file" &&
		rm -f "$env_file.bak"
fi

docker network inspect "$network" >/dev/null 2>&1 || docker network create "$network" >/dev/null
compose up -d

echo "try: waiting for crmd at $url"
ready=0
for _ in $(seq 1 90); do
	if [[ $(curl -s --max-time 2 -o /dev/null -w '%{http_code}' "$url/readyz" || true) == 200 ]]; then
		ready=1
		break
	fi
	sleep 1
done
if [[ $ready != 1 ]]; then
	echo "try: crmd did not answer within 90 s; its log:" >&2
	compose logs --tail 30 crmd >&2
	exit 1
fi

# incomplete <what failed>: the workspace exists, but the first setup did not finish; only starting
# over gets the demo data and the owner's link.
incomplete() {
	cat >&2 <<MSG
try: $1
The demo workspace exists but its setup did not finish. Start over with:
  scripts/try.sh down && scripts/try.sh
MSG
	exit 1
}

# The workspace is created, and filled with the demo data, on the first run that gets this far; a
# later run finds its slug taken and leaves it as it is.
if created=$(compose exec -T crmd /crmd admin create-workspace --slug demo --name "Demo workspace" \
	--owner-email owner@demo.example --owner-name "Demo Owner" 2>&1); then
	seeded=$(compose exec -T crmd /crmd admin seed-demo --slug demo 2>&1) ||
		incomplete "crmd admin seed-demo failed: $seeded"
	link=$(grep -Eo "https?://[^ ]+/set-password#token=[A-Za-z0-9_-]+" <<<"$created" | head -1) ||
		incomplete "no set-password link in what crmd admin create-workspace printed: $created"
	echo "$done_marker" >>"$env_file"
	cat <<MSG

The CRM is running at $url with a workspace full of demo data.

  1. Open this one-time link and choose a password (it works once, for 7 days):
     $link
  2. Sign in as owner@demo.example.

No mail server is set up: invitation and password-reset emails are printed in crmd's log
(scripts/compose.sh -p $project logs crmd). Stop it and delete everything: scripts/try.sh down
MSG
elif [[ $created == *workspace_slug_taken* ]]; then
	grep -qxF "$done_marker" "$env_file" ||
		incomplete "an earlier run created the workspace but stopped before its demo data and link"
	cat <<MSG

The CRM is running again at $url (owner@demo.example). Forgot the password? Ask for a reset on the
sign-in page; the email is printed in crmd's log (scripts/compose.sh -p $project logs crmd).
Stop it and delete everything: scripts/try.sh down
MSG
else
	echo "try: crmd admin create-workspace failed: $created" >&2
	exit 1
fi
