package oauth_test

// The refresh_token grant's refusals, narrowing and pruning, its lock order against a disconnect, and
// the endpoints' rate limits (docs/SPEC.md R-3.13.15, R-3.13.16).

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/oauth"
	"github.com/chaordic-io/crm/server/internal/secret"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// count is the result of a count(*) query in the first workspace.
func (e *env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	err := e.st.WithTenant(t.Context(), e.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), sql, args...).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// newestGrant is the newest grant of the env's agent.
func (e *env) newestGrant(t *testing.T) oauth.ClientGrant {
	t.Helper()
	grants, err := oauth.NewReader(e.st, nil).Grants(t.Context(), e.owner, e.agentID)
	if err != nil || len(grants) == 0 {
		t.Fatalf("grants: %v %v", grants, err)
	}
	return grants[0]
}

// refreshForm is the token request that refreshes with the token as the client.
func refreshForm(c client, token string) url.Values {
	return url.Values{"grant_type": {"refresh_token"}, "refresh_token": {token}, "client_id": {c.id}}
}

// A refresh token is refused (invalid_grant, nothing issued, the token left unused) when another
// client presents it, when it names another resource, when its agent is deactivated and when its
// grant was disconnected (R-3.13.15).
func TestRefreshRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	other := e.register(t, "https://other.example/cb")
	for _, tc := range []struct {
		name    string
		before  func(form url.Values)
		after   func() // undoes the cause, where it can be undone
		revived bool   // whether the token refreshes once the cause is undone
	}{
		{name: "another client's id", before: func(f url.Values) { f.Set("client_id", other.id) }, revived: true},
		{name: "another resource", before: func(f url.Values) { f.Set("resource", "https://elsewhere.example/mcp") }, revived: true},
		{
			name:   "a deactivated agent",
			before: func(url.Values) { deactivate(t, e) },
			after: func() {
				run[agent.UpdatedAgent](t, e, e.owner, "agent.reactivate", agent.AgentInput{AgentID: e.agentID})
			},
			revived: true,
		},
		{
			name: "a grant the owner disconnected",
			before: func(url.Values) {
				run[oauth.ClientGrant](t, e, e.owner, "oauth_grant.revoke", oauth.RevokeGrantInput{GrantID: e.newestGrant(t).ID})
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			issued := e.tokens(t, c, "")
			form := refreshForm(c, str(issued, "refresh_token"))
			tc.before(form)
			rows := e.count(t, "SELECT count(*) FROM oauth_tokens")
			if status, body := e.postForm(t, e.host, oauth.TokenPath, form); status != http.StatusBadRequest || str(body, "error") != "invalid_grant" {
				t.Errorf("refused: %d %v", status, body)
			}
			if n := e.count(t, "SELECT count(*) FROM oauth_tokens"); n != rows {
				t.Errorf("a refused refresh stored tokens: %d rows, were %d", n, rows)
			}
			if n := e.count(t, "SELECT count(*) FROM oauth_tokens WHERE token_hash = $1 AND used_at IS NOT NULL", secret.Hash(str(issued, "refresh_token"))); n != 0 {
				t.Error("a refused refresh used up the token")
			}
			if tc.after != nil {
				tc.after()
			}
			status, body := e.postForm(t, e.host, oauth.TokenPath, refreshForm(c, str(issued, "refresh_token")))
			if tc.revived && status != http.StatusOK {
				t.Errorf("the token after the cause was undone: %d %v", status, body)
			}
			if !tc.revived && status != http.StatusBadRequest {
				t.Errorf("the token of a disconnected grant: %d %v", status, body)
			}
		})
	}
}

// A refresh that asks for less narrows the new access token to it (RFC 6749 §6; assumed 2026-12-16,
// not confirmed, docs/assumptions/agents.md); the new refresh token keeps the grant's scopes, so a
// later refresh may ask for them again.
func TestRefreshNarrowsScope(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	full := e.tokens(t, c, "crm:read crm:write")
	form := refreshForm(c, str(full, "refresh_token"))
	form.Set("scope", "crm:read")
	status, narrow := e.postForm(t, e.host, oauth.TokenPath, form)
	if status != http.StatusOK || str(narrow, "scope") != "crm:read" {
		t.Fatalf("a narrowing refresh: %d %v", status, narrow)
	}
	command := map[string]any{"name": "business_line_create", "arguments": map[string]any{"name": "Consulting"}}
	if out := e.rpc(t, str(narrow, "access_token"), "tools/call", command); !strings.Contains(out, "insufficient_scope") ||
		!strings.Contains(out, "connect again asking for crm:write") {
		t.Errorf("a command with the narrowed token: %s", out)
	}
	if out := e.rpc(t, str(narrow, "access_token"), "tools/call", map[string]any{"name": "business_lines_list", "arguments": map[string]any{}}); strings.Contains(out, "insufficient_scope") {
		t.Errorf("a read with the narrowed token: %s", out)
	}
	status, wide := e.postForm(t, e.host, oauth.TokenPath, refreshForm(c, str(narrow, "refresh_token")))
	if status != http.StatusOK || str(wide, "scope") != "crm:read crm:write" {
		t.Fatalf("a refresh of the narrowed token's refresh token: %d %v", status, wide)
	}
	if out := e.rpc(t, str(wide, "access_token"), "tools/call", command); strings.Contains(out, "insufficient_scope") {
		t.Errorf("a command with the grant's scopes again: %s", out)
	}
}

// Issuing tokens deletes the grant's codes and tokens that expired; revoking a grant leaves its expired
// tokens alone (they authenticate nothing already).
func TestRefreshPrunesExpired(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	first := e.tokens(t, c, "")
	grant := e.newestGrant(t).ID
	if n := e.count(t, "SELECT count(*) FROM oauth_tokens WHERE grant_id = $1", grant); n != 2 {
		t.Fatalf("tokens after the exchange: %d", n)
	}
	e.clock.advance(2 * time.Hour)
	status, second := e.postForm(t, e.host, oauth.TokenPath, refreshForm(c, str(first, "refresh_token")))
	if status != http.StatusOK {
		t.Fatalf("refresh: %d %v", status, second)
	}
	// The expired access token and code are gone; the used refresh token stays until it expires, so
	// presenting it again is still caught.
	if n := e.count(t, "SELECT count(*) FROM oauth_tokens WHERE grant_id = $1 AND kind = 'access'", grant); n != 1 {
		t.Errorf("access tokens after a refresh: %d, want the new one", n)
	}
	if n := e.count(t, "SELECT count(*) FROM oauth_tokens WHERE grant_id = $1 AND kind = 'refresh'", grant); n != 2 {
		t.Errorf("refresh tokens after a refresh: %d, want the used and the new one", n)
	}
	if n := e.count(t, "SELECT count(*) FROM oauth_codes WHERE grant_id = $1", grant); n != 0 {
		t.Errorf("codes after a refresh: %d", n)
	}

	e.clock.advance(2 * time.Hour)
	run[oauth.ClientGrant](t, e, e.owner, "oauth_grant.revoke", oauth.RevokeGrantInput{GrantID: grant})
	if n := e.count(t, "SELECT count(*) FROM oauth_tokens WHERE grant_id = $1 AND kind = 'access' AND revoked_at IS NULL", grant); n != 1 {
		t.Errorf("an expired access token was revoked: %d unrevoked", n)
	}
	if n := e.count(t, "SELECT count(*) FROM oauth_tokens WHERE grant_id = $1 AND kind = 'refresh' AND revoked_at IS NULL", grant); n != 0 {
		t.Errorf("live refresh tokens of a revoked grant: %d", n)
	}
}

// A refresh and a disconnect of the same grant wait for each other: the refresh locks the grant before
// the token, as revoking does, so neither deadlocks (40P01, a 500 and an error log) and the refresh
// that comes second is refused.
func TestRefreshWaitsForRevoke(t *testing.T) {
	e := newEnv(t)
	c := e.metadataClient()
	issued := e.tokens(t, c, "")
	grant := e.newestGrant(t).ID
	e.clock.advance(10 * time.Minute) // the grant's last use is stale: a refresh writes it

	type result struct {
		status int
		body   map[string]any
		err    error
	}
	done := make(chan result, 1)
	err := e.st.WithTenant(t.Context(), e.ws, func(q *db.Queries, tx pgx.Tx) error {
		// Revoke as oauth_grant.revoke does: the grant first, then its tokens.
		if _, err := q.LockOAuthGrant(t.Context(), db.LockOAuthGrantParams{WorkspaceID: e.ws, ID: grant}); err != nil {
			return err
		}
		var pid int
		if err := tx.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
			return err
		}
		go func() {
			status, body, err := postRaw(t.Context(), e, oauth.TokenPath, refreshForm(c, str(issued, "refresh_token")))
			done <- result{status, body, err}
		}()
		if err := e.waitBlocked(t.Context(), pid); err != nil {
			return err
		}
		return q.RevokeOAuthGrant(t.Context(), db.RevokeOAuthGrantParams{WorkspaceID: e.ws, ID: grant, Now: e.clock.now()})
	})
	if err != nil {
		t.Fatalf("revoke while a refresh waits: %v", err)
	}
	r := <-done
	if r.err != nil || r.status != http.StatusBadRequest || str(r.body, "error") != "invalid_grant" {
		t.Errorf("the refresh that waited: %d %v %v", r.status, r.body, r.err)
	}
}

// waitBlocked waits until a session waits for a lock the backend pid holds.
func (e *env) waitBlocked(ctx context.Context, pid int) error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var n int
		err := e.st.WithTenant(ctx, e.ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid))", pid).Scan(&n)
		})
		if err != nil || n > 0 {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return context.DeadlineExceeded
}

// postRaw posts the form to the first workspace's host, without the test's helpers (for goroutines).
func postRaw(ctx context.Context, e *env, path string, form url.Values) (status int, body map[string]any, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.url+path, strings.NewReader(form.Encode()))
	if err != nil {
		return 0, nil, err
	}
	req.Host = e.host
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, out, nil
}

// The endpoints' limits per client address (R-3.13.16): 60 authorisation requests per 10 minutes,
// and 300 token and revocation requests per 10 minutes, one bucket for both. Over a limit the answer
// is 429 too_many_attempts with Retry-After, and the bucket refills after the window.
func TestEndpointLimits(t *testing.T) {
	e := newEnv(t)
	limited := func(what string, resp *answer) {
		t.Helper()
		if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") != "600" || str(jsonOf(t, resp), "error") != "too_many_attempts" {
			t.Errorf("%s over the limit: %d %v %s", what, resp.StatusCode, resp.Header, resp.body)
		}
	}
	form := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	token := func() *answer {
		return e.do(t.Context(), t, e.host, http.MethodPost, oauth.TokenPath, form, strings.NewReader("client_id=x"))
	}
	revoke := func() *answer {
		return e.do(t.Context(), t, e.host, http.MethodPost, oauth.RevokePath, form, strings.NewReader("token=whatever&client_id=x"))
	}
	authorize := func() *answer { return e.get(t, oauth.AuthorizePath) }

	for i := range oauth.AuthorizePerIP.Max {
		if resp := authorize(); resp.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("authorize %d: limited too early", i)
		}
	}
	limited("authorize", authorize())

	for i := range oauth.TokenPerIP.Max {
		send := token
		if i%2 == 1 {
			send = revoke
		}
		if resp := send(); resp.StatusCode == http.StatusTooManyRequests {
			t.Fatalf("token or revoke %d: limited too early", i)
		}
	}
	limited("token", token())
	limited("revoke", revoke())

	e.clock.advance(10 * time.Minute)
	if resp := authorize(); resp.StatusCode == http.StatusTooManyRequests {
		t.Error("authorize after the window: still limited")
	}
	if resp := revoke(); resp.StatusCode != http.StatusOK {
		t.Errorf("revoke after the window: %d", resp.StatusCode)
	}
}
