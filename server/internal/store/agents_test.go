package store_test

import (
	"bytes"
	"strings"
	"testing"
)

// The constraints of migration 23 that only the database enforces (docs/SPEC.md §3.13, R-3.13.3 to
// R-3.13.5, and the data model): an agent's name, description and status, its name unique in the
// workspace whatever its case; a policy override's command name and policy; a token's scopes, hash,
// hint and expiry, its hash unique across workspaces; and an app role that may set only when a token
// was revoked and last used, and deletes agents and tokens never.
func TestAgentConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws, otherWS := newWorkspace(t, s), newWorkspace(t, s)
	line, agentID, token := newID(t), newID(t), newID(t)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }
	must := func(sql string, args ...any) {
		t.Helper()
		if err := in(sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	must("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Line', 'teal', 'EUR')", ws, line)

	const insertAgent = "INSERT INTO agents (workspace_id, id, name, description, all_lines, status, created_by_kind) VALUES ($1, $2, $3, $4, true, $5, $6)"
	for what, args := range map[string][]any{
		"a blank name":                   {" ", "", "active", "user"},
		"a name with surrounding spaces": {" Triage", "", "active", "user"},
		"a name of 101 characters":       {strings.Repeat("a", 101), "", "active", "user"},
		"a description of 1001":          {"Triage", strings.Repeat("d", 1001), "active", "user"},
		"an unknown status":              {"Triage", "", "paused", "user"},
		"an unknown actor kind":          {"Triage", "", "active", "robot"},
	} {
		wantCode(t, in(insertAgent, append([]any{ws, newID(t)}, args...)...), "23514", what)
	}
	must(insertAgent, ws, agentID, strings.Repeat("a", 100), strings.Repeat("d", 1000), "active", "user")
	must(insertAgent, ws, newID(t), "Triage", "", "deactivated", "agent")
	wantCode(t, in(insertAgent, ws, newID(t), "TRIAGE", "", "active", "user"), "23505", "a second agent named in another case")
	if err := execIn(t, s, otherWS, insertAgent, otherWS, newID(t), "Triage", "", "active", "user"); err != nil {
		t.Errorf("the same name in another workspace: %v", err)
	}

	const insertLine = "INSERT INTO agent_lines (workspace_id, agent_id, business_line_id) VALUES ($1, $2, $3)"
	wantCode(t, in(insertLine, ws, newID(t), line), "23503", "a chosen line of an agent that is not there")
	wantCode(t, in(insertLine, ws, agentID, newID(t)), "23503", "a chosen line that is not there")
	must(insertLine, ws, agentID, line)

	const insertPolicy = "INSERT INTO agent_policies (workspace_id, agent_id, command, policy) VALUES ($1, $2, $3, $4)"
	wantCode(t, in(insertPolicy, ws, agentID, "Deal.move", "auto"), "23514", "a command name with capitals")
	wantCode(t, in(insertPolicy, ws, agentID, "deal..move", "auto"), "23514", "a command name with an empty part")
	wantCode(t, in(insertPolicy, ws, agentID, "a."+strings.Repeat("b", 99), "auto"), "23514", "a command name of 101 characters")
	wantCode(t, in(insertPolicy, ws, agentID, "deal.move", "sometimes"), "23514", "an unknown policy")
	wantCode(t, in(insertPolicy, ws, agentID, "deal.move", "default"), "23514", "default, which is no override")
	wantCode(t, in(insertPolicy, ws, newID(t), "deal.move", "auto"), "23503", "a policy of an agent that is not there")
	must(insertPolicy, ws, agentID, "deal.move", "propose")

	const insertIssued = `INSERT INTO agent_tokens (workspace_id, id, agent_id, name, scopes, token_hash, token_hint, created_by_kind, expires_at)
		VALUES ($1, $2, $3, 'CI', $4::text[], $5, $6, $7, now() + $8::interval)`
	hash := bytes.Repeat([]byte{1}, 32)
	for what, args := range map[string][]any{
		"scopes without crm:read":  {"{crm:write}", hash, "abcd", "user", "90 days"},
		"crm:read twice":           {"{crm:read,crm:read}", hash, "abcd", "user", "90 days"},
		"scopes in another order":  {"{crm:write,crm:read}", hash, "abcd", "user", "90 days"},
		"no scopes":                {"{}", hash, "abcd", "user", "90 days"},
		"an unknown scope":         {"{crm:read,crm:admin}", hash, "abcd", "user", "90 days"},
		"a hash of 31 bytes":       {"{crm:read}", hash[:31], "abcd", "user", "90 days"},
		"a hint of 3 characters":   {"{crm:read}", hash, "abc", "user", "90 days"},
		"a hint outside base64url": {"{crm:read}", hash, "ab+d", "user", "90 days"},
		"an unknown actor kind":    {"{crm:read}", hash, "abcd", "robot", "90 days"},
		"an expiry at creation":    {"{crm:read}", hash, "abcd", "user", "0 seconds"},
		"an expiry in the past":    {"{crm:read}", hash, "abcd", "user", "-1 day"},
	} {
		wantCode(t, in(insertIssued, append([]any{ws, newID(t), agentID}, args...)...), "23514", what)
	}
	wantCode(t, in(insertIssued, ws, newID(t), newID(t), "{crm:read}", hash, "abcd", "user", "90 days"), "23503", "a token of an agent that is not there")
	must(insertIssued, ws, token, agentID, "{crm:read,crm:write}", hash, "ab_-", "user", "90 days")
	must(insertIssued, ws, newID(t), agentID, "{crm:read}", bytes.Repeat([]byte{2}, 32), "abcd", "agent", "30 days")
	wantCode(t, in(insertIssued, ws, newID(t), agentID, "{crm:read}", hash, "abcd", "user", "90 days"), "23505", "a second token with the hash")
	other := newID(t)
	if err := execIn(t, s, otherWS, insertAgent, otherWS, other, "Other", "", "active", "user"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, execIn(t, s, otherWS, insertIssued, otherWS, newID(t), other, "{crm:read}", hash, "abcd", "user", "90 days"), "23505",
		"a token with the hash in another workspace")

	// The app role may set when a token was revoked and last used, nothing else of it, and deletes
	// neither agents nor tokens (the data model; R-3.13.5: a token is revoked, never deleted).
	must("UPDATE agent_tokens SET revoked_at = now(), last_used_at = now() WHERE id = $1", token)
	for _, sql := range []string{
		"UPDATE agent_tokens SET token_hash = $2 WHERE id = $1",
		"UPDATE agent_tokens SET scopes = '{crm:read,crm:write}' WHERE id = $1 AND $2::bytea IS NOT NULL",
		"UPDATE agent_tokens SET expires_at = expires_at + interval '1 year' WHERE id = $1 AND $2::bytea IS NOT NULL",
		"UPDATE agent_tokens SET agent_id = agent_id WHERE id = $1 AND $2::bytea IS NOT NULL",
		"UPDATE agent_tokens SET token_hint = 'wxyz' WHERE id = $1 AND $2::bytea IS NOT NULL",
		"DELETE FROM agent_tokens WHERE id = $1 AND $2::bytea IS NOT NULL",
	} {
		wantCode(t, in(sql, token, bytes.Repeat([]byte{3}, 32)), insufficientPrivilege, sql)
	}
	wantCode(t, in("DELETE FROM agents WHERE id = $1", agentID), insufficientPrivilege, "deleting an agent")
}
