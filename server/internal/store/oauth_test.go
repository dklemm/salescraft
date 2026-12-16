package store_test

import (
	"bytes"
	"strings"
	"testing"
)

// The constraints of migration 29 that only the database enforces (docs/SPEC.md R-3.13.12 to
// R-3.13.16, §4.5): a client's name and redirect URIs; a request's client kind, scopes, state, PKCE
// challenge and expiry; a grant's scopes, client and agent; a code's and a token's hash (unique across
// workspaces), challenge, kind, scopes and expiry; and an app role that may change only when a client
// was last used, when a request was decided, when a grant was revoked and last used, when a code was
// used and when a token was used and revoked, and that deletes grants never.
func TestOAuthConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws, otherWS := newWorkspace(t, s), newWorkspace(t, s)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }
	must := func(sql string, args ...any) {
		t.Helper()
		if err := in(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	const challenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	const resource = "https://acme.crm.test/mcp"
	const insertAgent = "INSERT INTO agents (workspace_id, id, name, all_lines, status, created_by_kind) VALUES ($1, $2, $3, true, 'active', 'user')"
	agentID := newID(t)
	must(insertAgent, ws, agentID, "Claude")

	// Clients.
	const insertClient = "INSERT INTO oauth_clients (workspace_id, id, client_name, redirect_uris) VALUES ($1, $2, $3, $4::text[])"
	elevenURIs := "{" + strings.TrimSuffix(strings.Repeat("https://c.example/cb,", 11), ",") + "}"
	tenURIs := "{" + strings.TrimSuffix(strings.Repeat("https://c.example/cb,", 10), ",") + "}"
	for what, args := range map[string][]any{
		"a blank name":             {" ", "{https://c.example/cb}"},
		"a name of 201 characters": {strings.Repeat("n", 201), "{https://c.example/cb}"},
		"no redirect URI":          {"Client", "{}"},
		"11 redirect URIs":         {"Client", elevenURIs},
	} {
		wantCode(t, in(insertClient, append([]any{ws, newID(t)}, args...)...), "23514", "a client with "+what)
	}
	clientID := newID(t)
	must(insertClient, ws, clientID, strings.Repeat("n", 200), tenURIs)

	// Requests.
	const insertRequest = `INSERT INTO oauth_requests (workspace_id, id, client_id, client_kind, client_name, redirect_uri, scopes, state, code_challenge, resource, created_at, expires_at)
		VALUES ($1, $2, 'https://client.example/meta.json', $3, 'Client', 'https://client.example/cb', $4::text[], $5, $6, $7, now(), now() + $8::interval)`
	for what, args := range map[string][]any{
		"an unknown client kind":        {"secret", "{crm:read}", nil, challenge, resource, "10 minutes"},
		"crm:write alone":               {"registered", "{crm:write}", nil, challenge, resource, "10 minutes"},
		"scopes in another order":       {"registered", "{crm:write,crm:read}", nil, challenge, resource, "10 minutes"},
		"no scopes":                     {"registered", "{}", nil, challenge, resource, "10 minutes"},
		"an unknown scope":              {"registered", "{crm:read,crm:admin}", nil, challenge, resource, "10 minutes"},
		"a state of 1025 characters":    {"registered", "{crm:read}", strings.Repeat("s", 1025), challenge, resource, "10 minutes"},
		"a challenge of 42 characters":  {"registered", "{crm:read}", nil, challenge[:42], resource, "10 minutes"},
		"a challenge of 44 characters":  {"registered", "{crm:read}", nil, challenge + "A", resource, "10 minutes"},
		"a challenge outside base64url": {"registered", "{crm:read}", nil, "+" + challenge[1:], resource, "10 minutes"},
		"an empty resource":             {"registered", "{crm:read}", nil, challenge, "", "10 minutes"},
		"an expiry at creation":         {"registered", "{crm:read}", nil, challenge, resource, "0 seconds"},
	} {
		wantCode(t, in(insertRequest, append([]any{ws, newID(t)}, args...)...), "23514", "a request with "+what)
	}
	requestID := newID(t)
	must(insertRequest, ws, requestID, "metadata_document", "{crm:read,crm:write}", strings.Repeat("s", 1024), challenge, resource, "10 minutes")

	// Grants.
	const insertGrant = `INSERT INTO oauth_grants (workspace_id, id, agent_id, client_id, client_kind, client_name, redirect_uri, scopes, created_by_kind)
		VALUES ($1, $2, $3, 'https://client.example/meta.json', $4, 'Client', 'https://client.example/cb', $5::text[], $6)`
	for what, args := range map[string][]any{
		"crm:write alone":        {"registered", "{crm:write}", "user"},
		"an unknown scope":       {"registered", "{crm:admin}", "user"},
		"an unknown client kind": {"public", "{crm:read}", "user"},
		"an unknown actor kind":  {"registered", "{crm:read}", "robot"},
	} {
		wantCode(t, in(insertGrant, append([]any{ws, newID(t), agentID}, args...)...), "23514", "a grant with "+what)
	}
	wantCode(t, in(insertGrant, ws, newID(t), newID(t), "registered", "{crm:read}", "user"), "23503", "a grant of an agent that is not there")
	grantID := newID(t)
	must(insertGrant, ws, grantID, agentID, "registered", "{crm:read,crm:write}", "user")

	// Codes.
	const insertCode = `INSERT INTO oauth_codes (workspace_id, id, grant_id, code_hash, code_challenge, redirect_uri, resource, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, 'https://client.example/cb', $6, now(), now() + $7::interval)`
	hash := bytes.Repeat([]byte{1}, 32)
	for what, args := range map[string][]any{
		"a hash of 31 bytes":    {hash[:31], challenge, resource, "60 seconds"},
		"a hash of 33 bytes":    {append(bytes.Clone(hash), 1), challenge, resource, "60 seconds"},
		"a malformed challenge": {hash, challenge[:42] + "=", resource, "60 seconds"},
		"an expiry at creation": {hash, challenge, resource, "0 seconds"},
		"an expiry in the past": {hash, challenge, resource, "-1 second"},
	} {
		wantCode(t, in(insertCode, append([]any{ws, newID(t), grantID}, args...)...), "23514", "a code with "+what)
	}
	wantCode(t, in(insertCode, ws, newID(t), newID(t), hash, challenge, resource, "60 seconds"), "23503", "a code of a grant that is not there")
	codeID := newID(t)
	must(insertCode, ws, codeID, grantID, hash, challenge, resource, "60 seconds")
	wantCode(t, in(insertCode, ws, newID(t), grantID, hash, challenge, resource, "60 seconds"), "23505", "a second code with the hash")

	// Tokens.
	const insertIssued = `INSERT INTO oauth_tokens (workspace_id, id, grant_id, kind, token_hash, resource, scopes, created_at, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::text[], now(), now() + $8::interval)`
	for what, args := range map[string][]any{
		"an unknown kind":       {"bearer", hash, resource, "{crm:read}", "1 hour"},
		"a hash of 31 bytes":    {"access", hash[:31], resource, "{crm:read}", "1 hour"},
		"an empty resource":     {"access", hash, "", "{crm:read}", "1 hour"},
		"crm:write alone":       {"access", hash, resource, "{crm:write}", "1 hour"},
		"no scopes":             {"access", hash, resource, "{}", "1 hour"},
		"an expiry at creation": {"refresh", hash, resource, "{crm:read}", "0 seconds"},
	} {
		wantCode(t, in(insertIssued, append([]any{ws, newID(t), grantID}, args...)...), "23514", "a token with "+what)
	}
	wantCode(t, in(insertIssued, ws, newID(t), newID(t), "access", hash, resource, "{crm:read}", "1 hour"), "23503", "a token of a grant that is not there")
	tokenID := newID(t)
	must(insertIssued, ws, tokenID, grantID, "access", hash, resource, "{crm:read,crm:write}", "1 hour")
	wantCode(t, in(insertIssued, ws, newID(t), grantID, "refresh", hash, resource, "{crm:read}", "30 days"), "23505", "a second token with the hash")

	// The hashes are unique across workspaces: a code or token is looked up by its hash alone.
	otherAgent, otherGrant := newID(t), newID(t)
	if err := execIn(t, s, otherWS, insertAgent, otherWS, otherAgent, "Claude"); err != nil {
		t.Fatal(err)
	}
	if err := execIn(t, s, otherWS, insertGrant, otherWS, otherGrant, otherAgent, "registered", "{crm:read}", "user"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, execIn(t, s, otherWS, insertCode, otherWS, newID(t), otherGrant, hash, challenge, resource, "60 seconds"), "23505",
		"a code with the hash in another workspace")
	wantCode(t, execIn(t, s, otherWS, insertIssued, otherWS, newID(t), otherGrant, "access", hash, resource, "{crm:read}", "1 hour"), "23505",
		"a token with the hash in another workspace")

	// The app role changes only the columns that record use, decisions and revocation: never what a
	// grant or token may do, whom it acts as, or how long it lasts.
	must("UPDATE oauth_clients SET last_used_at = now() WHERE id = $1", clientID)
	must("UPDATE oauth_requests SET decided_at = now() WHERE id = $1", requestID)
	must("UPDATE oauth_grants SET revoked_at = now(), last_used_at = now() WHERE id = $1", grantID)
	must("UPDATE oauth_codes SET used_at = now() WHERE id = $1", codeID)
	must("UPDATE oauth_tokens SET used_at = now(), revoked_at = now() WHERE id = $1", tokenID)
	for _, c := range []struct{ sql, id string }{
		{"UPDATE oauth_clients SET client_name = 'Other' WHERE id = $1", clientID.String()},
		{"UPDATE oauth_clients SET redirect_uris = '{https://evil.example/cb}' WHERE id = $1", clientID.String()},
		{"UPDATE oauth_requests SET scopes = '{crm:read,crm:write}' WHERE id = $1", requestID.String()},
		{"UPDATE oauth_requests SET redirect_uri = 'https://evil.example/cb' WHERE id = $1", requestID.String()},
		{"UPDATE oauth_requests SET expires_at = expires_at + interval '1 day' WHERE id = $1", requestID.String()},
		{"UPDATE oauth_grants SET scopes = '{crm:read,crm:write}' WHERE id = $1", grantID.String()},
		{"UPDATE oauth_grants SET agent_id = agent_id WHERE id = $1", grantID.String()},
		{"UPDATE oauth_grants SET client_id = 'https://evil.example/meta.json' WHERE id = $1", grantID.String()},
		{"UPDATE oauth_grants SET redirect_uri = 'https://evil.example/cb' WHERE id = $1", grantID.String()},
		{"DELETE FROM oauth_grants WHERE id = $1", grantID.String()},
		{"UPDATE oauth_codes SET grant_id = grant_id WHERE id = $1", codeID.String()},
		{"UPDATE oauth_codes SET expires_at = expires_at + interval '1 day' WHERE id = $1", codeID.String()},
		{"UPDATE oauth_codes SET code_challenge = code_challenge WHERE id = $1", codeID.String()},
		{"UPDATE oauth_tokens SET grant_id = grant_id WHERE id = $1", tokenID.String()},
		{"UPDATE oauth_tokens SET expires_at = expires_at + interval '1 day' WHERE id = $1", tokenID.String()},
		{"UPDATE oauth_tokens SET scopes = '{crm:read,crm:write}' WHERE id = $1", tokenID.String()},
		{"UPDATE oauth_tokens SET kind = 'refresh' WHERE id = $1", tokenID.String()},
		{"UPDATE oauth_tokens SET resource = 'https://elsewhere.example/mcp' WHERE id = $1", tokenID.String()},
	} {
		wantCode(t, in(c.sql, c.id), insufficientPrivilege, c.sql)
	}
	// Expired codes and tokens are deleted (issuing tokens for a grant clears its expired ones), as
	// are stale requests and unused clients.
	must("DELETE FROM oauth_tokens WHERE id = $1", tokenID)
	must("DELETE FROM oauth_codes WHERE id = $1", codeID)
	must("DELETE FROM oauth_requests WHERE id = $1", requestID)
	must("DELETE FROM oauth_clients WHERE id = $1", clientID)
}
