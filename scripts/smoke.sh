#!/usr/bin/env bash
# The smoke test of the deployment (docs/SPEC.md §4.6; make smoke): the image as it ships, started with
# deploy/compose.yml as on a server, plus Mailpit (the smoke profile), driven over HTTP like a browser
# would. A slow suite run on demand, not part of `make check`. Needs Docker, curl, jq and openssl.
#
#   scripts/smoke.sh
#
# Steps: build the image; validate the Caddy site block; start Compose; create workspace A with
# `crmd admin create-workspace`; set the owner's password through the printed link and sign in; create
# two business lines; create an agent and its API token, and list its tools and call one over MCP with it
# (docs/proposals/agents.md §5 "Smoke"); create a capture token and capture a lead with it as a form's backend would, create
# a product and an ingest key and send a signed product event, and find both leads in GET /v1/leads
# (docs/proposals/inbound.md §5 "Smoke"); invite a member restricted to one of them and accept through the link in
# Mailpit; check the member sees only that line; create workspace B, fill it with the demo data
# (`crmd admin seed-demo`), check a board answers cards and its owner reads the pipeline report
# (docs/proposals/reports.md §5 "Smoke"); check B's session is refused on A; back
# up, restore and check the data is back. Exits non-zero at the first failed step and names it.
#
# Environment: SMOKE_IMAGE=<image> skips the build and tests that image; SMOKE_KEEP=1 leaves the stack
# running afterwards (its project name is printed; remove it with `docker compose -p <name> down -v`).
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
root=$(cd "$here/.." && pwd)
# shellcheck source=scripts/stack.sh
source "$here/stack.sh"

# Pinned like the images in deploy/compose.yml: the stock Caddy, to validate the site block.
CADDY_IMAGE=caddy:2.11.9-alpine@sha256:003a97808e781aa9f7e75cc2f43d34d461099031faf5e20faefb9f61126836f0

base_domain=smoke.test
host_a=alpha.$base_domain
host_b=beta.$base_domain
owner_a=owner@alpha.example.com
owner_b=owner@beta.example.com
member=member@alpha.example.com
password_owner_a="smoke-owner-a-$(openssl rand -hex 8)"
password_owner_b="smoke-owner-b-$(openssl rand -hex 8)"
password_member="smoke-member-$(openssl rand -hex 8)"

stack_init smoke "${SMOKE_KEEP:-}"
work=$stack_work
current="(setting up)"
steps=0

step() {
	current=$1
	steps=$((steps + 1))
	printf '\nsmoke: [%d] %s\n' "$steps" "$current"
}

# fail (stack.sh) stops the test; cleanup names the step that failed.
cleanup() {
	local code=$?
	stack_cleanup "$code" || true
	if [[ $code -ne 0 ]]; then
		echo "smoke: FAILED at step $steps ($current)" >&2
	fi
	exit "$code"
}
trap cleanup EXIT

for tool in docker curl jq openssl; do
	command -v "$tool" >/dev/null || fail "$tool is not installed"
done

# --- HTTP helpers ------------------------------------------------------------------------------------
# req <method> <host> <path> [json]: a request to crmd as <host>, with the cookies in $cookie and the
# CSRF token in $csrf when set. Leaves the status in $status, the body in $work/body and the response
# headers in $work/headers.
# $headers holds more request headers for the next requests (a bearer token, an ingest signature).
cookie=""
csrf=""
status=""
headers=()
req() {
	local method=$1 host=$2 path=$3 data=${4-}
	local args=(-sS --max-time 30 -o "$work/body" -D "$work/headers" -w '%{http_code}' -X "$method" -H "Host: $host")
	if [[ -n $cookie ]]; then args+=(-H "Cookie: $cookie"); fi
	if [[ -n $csrf ]]; then args+=(-H "X-CSRF-Token: $csrf"); fi
	for h in ${headers[@]+"${headers[@]}"}; do args+=(-H "$h"); done
	if [[ -n $data ]]; then args+=(-H 'Content-Type: application/json' --data-binary "$data"); fi
	status=$(curl "${args[@]}" "http://$crmd$path") || fail "$method $path: no answer from crmd"
}

body() { cat "$work/body"; }

expect() {
	[[ $status == "$1" ]] || fail "expected HTTP $1, got $status: $(head -c 600 "$work/body")"
}

# The cookies the last answer set, as a Cookie header value (the session cookie is Secure, which curl's
# own cookie jar keeps from plain-HTTP requests, so they are carried by hand).
set_cookies() {
	grep -i '^set-cookie:' "$work/headers" | tr -d '\r' | sed -E 's/^[Ss]et-[Cc]ookie: *([^;]*).*/\1/' | paste -sd ';' - | sed 's/;/; /g'
}

# sign_in_from_answer: take the session from the last answer (sign-in, invite acceptance, set password).
sign_in_from_answer() {
	cookie=$(set_cookies)
	[[ $cookie == *crm_session=* ]] || fail "the answer set no session cookie"
	csrf=""
	req GET "$1" /v1/auth/me
	expect 200
	csrf=$(jq -er .csrfToken "$work/body") || fail "GET /v1/auth/me has no csrfToken"
}

# create_workspace <slug> <name> <owner email>: creates the workspace (stack.sh) and leaves the owner's
# set-password token in $token; the link must point to the workspace's own subdomain.
token=""
create_workspace() {
	stack_create_workspace "$1" "$2" "$3"
	[[ $stack_link == "https://$1.$base_domain/set-password#token="* ]] ||
		fail "the set-password link $stack_link does not point to $1.$base_domain"
	token=${stack_link##*#token=}
}

# set_password <host> <token> <password>: uses the set-password link, which signs the owner in.
set_password() {
	cookie="" csrf=""
	req POST "$1" /v1/auth/password-reset/confirm "$(jq -nc --arg t "$2" --arg p "$3" '{token: $t, password: $p}')"
	[[ $status == 200 || $status == 204 ]] || fail "setting the password: HTTP $status: $(body)"
}

# log_in <host> <email> <password>
log_in() {
	cookie="" csrf=""
	req POST "$1" /v1/auth/login "$(jq -nc --arg e "$2" --arg p "$3" '{email: $e, password: $p}')"
	expect 200
	sign_in_from_answer "$1"
}

# line_names: the names of the business lines in the last answer, sorted, one line.
line_names() { jq -r '[.businessLines[].name] | sort | join(",")' "$work/body"; }

# --- the steps ---------------------------------------------------------------------------------------

step "build the image"
if [[ -n ${SMOKE_IMAGE:-} ]]; then
	image=$SMOKE_IMAGE
	docker image inspect "$image" >/dev/null 2>&1 || fail "SMOKE_IMAGE $image does not exist"
else
	image=crm:smoke
	stack_build_image "$image" smoke
fi

step "validate the Caddy site block"
docker run --rm -i -e CRM_BASE_DOMAIN=crm.example.com "$CADDY_IMAGE" sh -ec '
	mkdir -p /etc/caddy/sites
	cat >/etc/caddy/sites/crm.caddy
	printf "import sites/*.caddy\n" >/etc/caddy/Caddyfile
	cd /etc/caddy
	caddy validate --config Caddyfile --adapter caddyfile 2>/dev/null
	caddy fmt --diff sites/crm.caddy | { ! grep -E "^[-+]" ; }
' <"$root/deploy/caddy/crm.caddy" >"$work/caddy" 2>&1 || fail "caddy validate: $(cat "$work/caddy")"

step "start Compose (crmd, Postgres, Mailpit)"
cat >"$work/env" <<EOF
CRM_IMAGE=$image
CRM_BASE_DOMAIN=$base_domain
CRM_SMTP_URL=smtp://mailpit:1025?from=crm@$base_domain
EOF
stack_secrets_env "$work/env"
stack_up "$work/env" smoke "$root/deploy/compose.yml" "$root/deploy/compose.smoke.yml"
mailpit_published=$(compose port mailpit 8025) || fail "Mailpit publishes no port in the smoke overlay"
mailpit=$(stack_reachable "$mailpit_published" "${stack_project}-mailpit-1" 8025) || fail "Mailpit's API is not reachable"
stack_wait_ready

# header <name>: the last answer's header, without its line end.
header() { grep -i "^$1:" "$work/headers" | head -1 | cut -d: -f2- | sed -E 's/^ *//' | tr -d '\r'; }

# index_nonce: the nonce of the last answer of the index page, checked to be the same well-formed one
# in its CSP's style-src and in its csp-nonce meta (docs/SPEC.md R-4.2.3).
index_nonce() {
	local csp in_csp in_meta
	csp=$(header content-security-policy)
	in_csp=$(sed -nE "s/.*style-src 'self' 'nonce-([A-Za-z0-9_-]{22})';.*/\1/p" <<<"$csp")
	in_meta=$(sed -nE 's/.*<meta name="csp-nonce" content="([^"]*)".*/\1/p' "$work/body" | head -1)
	[[ -n $in_csp ]] || fail "the index page's CSP has no style-src nonce: $csp"
	[[ $in_csp == "$in_meta" ]] || fail "the index page's CSP nonce ($in_csp) is not its meta's ($in_meta)"
	[[ $csp != *unsafe-inline* ]] || fail "the CSP allows inline code: $csp"
	echo "$in_csp"
}

step "the web app is served, with its security headers and a fresh style nonce"
req GET "$host_a" /
expect 200
grep -qi '^content-security-policy:' "$work/headers" || fail "GET / has no Content-Security-Policy"
grep -qi '<div id="root"' "$work/body" || fail "GET / is not the web app's index.html"
[[ $(header cache-control) == no-store ]] || fail "the index page is cached: Cache-Control $(header cache-control)"
[[ -z $(header etag) ]] || fail "the index page has an ETag: $(header etag)"
nonce_first=$(index_nonce)
asset=$(grep -oE '/assets/[A-Za-z0-9._-]+\.js' "$work/body" | head -1)
[[ -n $asset ]] || fail "the index page names no script under /assets/"
req GET "$host_a" /members
expect 200
nonce_second=$(index_nonce)
[[ $nonce_first != "$nonce_second" ]] || fail "two answers of the index page share the nonce $nonce_first"
req GET "$host_a" "$asset"
expect 200
[[ $(header cache-control) == *immutable* ]] || fail "$asset is not cached as immutable: $(header cache-control)"
[[ $(header content-security-policy) != *nonce-* ]] || fail "$asset carries a nonce in its CSP"
req GET "$host_a" /theme.js
expect 200
[[ $(header cache-control) == no-cache && -n $(header etag) ]] || fail "/theme.js: Cache-Control $(header cache-control), ETag $(header etag)"

step "create workspace A (crmd admin create-workspace)"
create_workspace alpha "Alpha Consulting" "$owner_a"
token_a=$token

step "the owner of A sets their password through the printed link"
set_password "$host_a" "$token_a" "$password_owner_a"

step "the owner of A signs in"
log_in "$host_a" "$owner_a" "$password_owner_a"
[[ $(jq -r .role "$work/body") == owner ]] || fail "the owner's role is $(jq -r .role "$work/body")"
owner_cookie=$cookie owner_csrf=$csrf

step "the owner creates two business lines"
req POST "$host_a" /v1/commands/business_line.create '{"name":"Consulting"}'
expect 200
line_consulting=$(jq -er .id "$work/body")
req POST "$host_a" /v1/commands/business_line.create '{"name":"SaaS"}'
expect 200
req GET "$host_a" /v1/business-lines
expect 200
[[ $(line_names) == "Consulting,SaaS" ]] || fail "the owner sees lines $(line_names), not Consulting,SaaS"

step "the owner creates an agent and its API token; the agent lists its tools and calls one over MCP"
req POST "$host_a" /v1/commands/agent.create '{"name":"Smoke agent","allLines":true}'
expect 200
agent=$(jq -er .id "$work/body") || fail "agent.create answered no id"
req POST "$host_a" /v1/commands/agent_token.create "$(jq -nc --arg a "$agent" '{agentId: $a, name: "Smoke", scopes: ["crm:read", "crm:write"]}')"
expect 200
agent_token=$(jq -er .token "$work/body") || fail "agent_token.create answered no token"
cookie="" csrf=""
# docs/SPEC.md R-3.13.11: stateless Streamable HTTP, each request standing alone with its bearer token.
headers=("Authorization: Bearer $agent_token" "Accept: application/json, text/event-stream" "MCP-Protocol-Version: 2025-06-18")
req POST "$host_a" /mcp '{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}'
expect 200
jq -e '.result.tools | map(.name) | index("business_lines_list") != null' "$work/body" >/dev/null ||
	fail "tools/list has no business_lines_list: $(head -c 600 "$work/body")"
jq -e '.result.tools | map(.name) | index("business_line_create") == null' "$work/body" >/dev/null ||
	fail "tools/list offers an agent business_line_create, which §2 denies agents"
req POST "$host_a" /mcp '{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"business_lines_list","arguments":{}}}'
expect 200
[[ $(jq -r '.result.isError // false' "$work/body") == false && $(jq '.result.structuredContent.businessLines | length' "$work/body") == 2 ]] ||
	fail "business_lines_list over MCP: $(head -c 600 "$work/body")"
[[ $(jq -r '.result.content[0].text' "$work/body") == "CRM data follows."* ]] || fail "the tool's text is not marked as data: $(head -c 600 "$work/body")"
headers=()
cookie=$owner_cookie csrf=$owner_csrf

step "the owner creates a capture token; a form's backend captures a lead with it"
req POST "$host_a" /v1/commands/capture_token.create "$(jq -nc --arg l "$line_consulting" '{name: "Smoke signup form", businessLineId: $l}')"
expect 200
capture_token=$(jq -er .token "$work/body") || fail "capture_token.create answered no token"
captured_email=captured@smoke.example.com
cookie="" csrf=""
headers=("Authorization: Bearer $capture_token" "Idempotency-Key: smoke-form-1")
req POST "$host_a" /v1/commands/capture.submit "$(jq -nc --arg l "$line_consulting" --arg e "$captured_email" '{businessLineId: $l, person: {email: $e, name: "Cara Captured"}, attribution: {utmSource: "smoke"}}')"
expect 200
[[ $(jq -r .created "$work/body") == true ]] || fail "capture.submit created nothing: $(body)"
headers=()
cookie=$owner_cookie csrf=$owner_csrf

step "the owner creates a product and its ingest key; the product sends a signed event"
req POST "$host_a" /v1/commands/product.create "$(jq -nc --arg l "$line_consulting" '{businessLineId: $l, name: "Smoke App"}')"
expect 200
product=$(jq -er .id "$work/body") || fail "product.create answered no id"
req POST "$host_a" /v1/commands/ingest_key.create "$(jq -nc --arg p "$product" '{productId: $p, name: "Smoke backend"}')"
expect 200
key_id=$(jq -er .id "$work/body") || fail "ingest_key.create answered no id"
key_secret=$(jq -er .secret "$work/body") || fail "ingest_key.create answered no secret"
ingested_email=ingested@smoke.example.com
event=$(jq -nc --arg e "$ingested_email" --arg at "$(date -u +%Y-%m-%dT%H:%M:%SZ)" \
	'{events: [{id: "smoke-evt-1", type: "signup", occurredAt: $at, user: {externalId: "smoke-user-1", email: $e, name: "Ian Ingested"}}]}')
timestamp=$(date +%s)
# R-3.10.4: v1=hex(HMAC-SHA256(secret, "<timestamp>.<body>")), the body exactly as sent.
signature=$(printf '%s.%s' "$timestamp" "$event" | openssl dgst -sha256 -hmac "$key_secret" -r | cut -d' ' -f1)
cookie="" csrf=""
headers=("X-CRM-Key-Id: $key_id" "X-CRM-Timestamp: $timestamp" "X-CRM-Signature: v1=$signature")
req POST "$host_a" /ingest/v1/events "$event"
expect 200
[[ $(jq -r '.results[0].status' "$work/body") == created ]] || fail "the signed event was not taken: $(body)"
headers=("X-CRM-Key-Id: $key_id" "X-CRM-Timestamp: $timestamp" "X-CRM-Signature: v1=${signature}0")
req POST "$host_a" /ingest/v1/events "$event"
expect 401
headers=()
cookie=$owner_cookie csrf=$owner_csrf

step "both leads are in the Consulting line's inbox"
req GET "$host_a" "/v1/leads?businessLine=$line_consulting"
expect 200
emails=$(jq -r '[.leads[].person.email // empty] | sort | join(",")' "$work/body")
[[ $emails == "$captured_email,$ingested_email" ]] || fail "the line's leads are for '$emails', not the captured and the ingested person"

step "the owner invites a member restricted to the Consulting line"
req POST "$host_a" /v1/commands/invite.create "$(jq -nc --arg e "$member" --arg l "$line_consulting" '{email: $e, role: "member", allLines: false, businessLines: [$l]}')"
expect 200

step "the member accepts the invitation through the link in Mailpit"
invite_token=""
for _ in $(seq 1 20); do
	curl -sS --max-time 10 -o "$work/search" -G "http://$mailpit/api/v1/search" --data-urlencode "query=to:\"$member\"" || true
	message_id=$(jq -r '.messages[0].ID // empty' "$work/search" 2>/dev/null || true)
	if [[ -n $message_id ]]; then
		curl -sS --max-time 10 -o "$work/message" "http://$mailpit/api/v1/message/$message_id" || fail "reading the invitation from Mailpit"
		link=$(jq -r '.Text' "$work/message" | grep -Eo "https://$host_a/accept-invite#token=[A-Za-z0-9_-]+" | head -1 || true)
		[[ -n $link ]] || fail "the invitation holds no accept link to $host_a: $(jq -r .Text "$work/message" | head -c 600)"
		invite_token=${link##*#token=}
		break
	fi
	sleep 1
done
[[ -n $invite_token ]] || fail "no invitation reached Mailpit for $member within 20 s"
cookie="" csrf=""
req POST "$host_a" /v1/auth/invites/accept "$(jq -nc --arg t "$invite_token" --arg p "$password_member" '{token: $t, password: $p, name: "Mia Member"}')"
[[ $status == 200 || $status == 204 ]] || fail "accepting the invitation: HTTP $status: $(body)"
sign_in_from_answer "$host_a"
[[ $(jq -r .role "$work/body") == member ]] || fail "the invitee's role is $(jq -r .role "$work/body")"
[[ $(jq -r .access.allLines "$work/body") == false ]] || fail "the member has all lines: $(jq -c .access "$work/body")"

step "the member sees only the Consulting line"
req GET "$host_a" /v1/business-lines
expect 200
[[ $(line_names) == "Consulting" ]] || fail "the member sees lines '$(line_names)', not only Consulting"

step "create workspace B and sign its owner in"
create_workspace beta "Beta Sales" "$owner_b"
set_password "$host_b" "$token" "$password_owner_b"
log_in "$host_b" "$owner_b" "$password_owner_b"
req GET "$host_b" /v1/business-lines
expect 200
[[ $(jq '.businessLines | length' "$work/body") == 0 ]] || fail "workspace B sees lines: $(line_names)"

step "fill workspace B with the demo data (crmd admin seed-demo); its board answers cards"
compose exec -T crmd /crmd admin seed-demo --slug beta --seed 1 >"$work/seeded" 2>&1 ||
	fail "crmd admin seed-demo failed: $(tail -5 "$work/seeded")"
grep -q '"msg":"demo data seeded"' "$work/seeded" || fail "seed-demo logged no counts: $(cat "$work/seeded")"
req GET "$host_b" /v1/pipelines
expect 200
[[ $(jq '.pipelines | length' "$work/body") == 3 ]] || fail "workspace B has $(jq '.pipelines | length' "$work/body") pipelines after seeding, not 3"
pipeline_b=$(jq -er '.pipelines[0].id' "$work/body") || fail "GET /v1/pipelines names no pipeline"
req GET "$host_b" "/v1/pipelines/$pipeline_b/board"
expect 200
cards=$(jq '[.stages[].deals | length] | add // 0' "$work/body")
[[ $cards -gt 0 ]] || fail "the board of a seeded pipeline answers no cards: $(head -c 600 "$work/body")"

step "the owner of B reads the pipeline report of the seeded data (GET /v1/reports/pipeline)"
# docs/proposals/reports.md §5 "Smoke"; docs/SPEC.md R-3.16.7: by pipeline without one given, and the
# rows add up to the total.
req GET "$host_b" /v1/reports/pipeline
expect 200
[[ $(jq -r .groupBy "$work/body") == pipeline ]] || fail "the pipeline report is grouped by $(jq -r .groupBy "$work/body"), not pipeline"
open_deals=$(jq '.total.count' "$work/body")
[[ $open_deals -gt 0 ]] || fail "the pipeline report of the seeded workspace counts no open deals: $(head -c 600 "$work/body")"
[[ $(jq '[.rows[].count] | add // 0' "$work/body") == "$open_deals" ]] ||
	fail "the pipeline report's rows do not add up to its $open_deals open deals: $(head -c 600 "$work/body")"

step "B's session is refused on workspace A"
req GET "$host_a" /v1/auth/me
expect 401
req GET "$host_a" /v1/business-lines
expect 401
req POST "$host_a" /v1/commands/business_line.create '{"name":"From B"}'
[[ $status == 401 || $status == 403 ]] || fail "a write to A with B's session: HTTP $status: $(body)"
cookie=$owner_cookie csrf=$owner_csrf
req GET "$host_a" /v1/business-lines
expect 200
[[ $(line_names) == "Consulting,SaaS" ]] || fail "after B's attempts A has lines $(line_names)"

step "back up the database (scripts/backup.sh)"
dump=$("$here/backup.sh" "$work/backups" 2>"$work/backup.err") || fail "backup.sh failed: $(cat "$work/backup.err")"
# A backup that succeeds says nothing on stderr (the Docker CLI's "connection reset by peer" was one).
[[ ! -s $work/backup.err ]] || fail "backup.sh wrote to stderr: $(cat "$work/backup.err")"
[[ -s $dump ]] || fail "backup.sh wrote no dump"

step "restore the backup (scripts/restore.sh) and find the data again"
# A line created after the backup must be gone once it is restored.
req POST "$host_a" /v1/commands/business_line.create '{"name":"After the backup"}'
expect 200
"$here/restore.sh" --yes "$dump" >"$work/restore" 2>&1 || fail "restore.sh: $(tail -20 "$work/restore")"
stack_wait_ready
log_in "$host_a" "$member" "$password_member"
req GET "$host_a" /v1/business-lines
expect 200
[[ $(line_names) == "Consulting" ]] || fail "after the restore the member sees lines '$(line_names)'"
# The owner's session from before the backup is in the dump: it works again (deploy/README.md "Restore").
cookie=$owner_cookie csrf=$owner_csrf
req GET "$host_a" /v1/business-lines
expect 200
[[ $(line_names) == "Consulting,SaaS" ]] || fail "after the restore the owner sees lines '$(line_names)'"

current="(done)"
printf '\nsmoke: all %d steps passed\n' "$steps"
