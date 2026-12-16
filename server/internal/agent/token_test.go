package agent_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// A new token is crm_at_ and 43 base64url characters; it parses back to its own hash, and its hint is
// its last 4 characters. Two tokens differ.
func TestNewTokenParses(t *testing.T) {
	token, hash, hint := agent.NewToken()
	if !strings.HasPrefix(token, agent.TokenPrefix) || len(token) != len(agent.TokenPrefix)+43 {
		t.Fatalf("token %q is not crm_at_ and 43 characters", token)
	}
	if hint != token[len(token)-4:] {
		t.Errorf("hint %q of %q", hint, token)
	}
	sum := sha256.Sum256([]byte(token))
	if !bytes.Equal(hash, sum[:]) {
		t.Error("the hash is not the SHA-256 of the token's text")
	}
	if parsed, ok := agent.ParseToken(token); !ok || !bytes.Equal(parsed, hash) {
		t.Errorf("ParseToken(%q) = %x, %v", token, parsed, ok)
	}
	if other, _, _ := agent.NewToken(); other == token {
		t.Error("two tokens are the same")
	}
}

// Only the canonical form is a token: the prefix, then exactly 43 characters of unpadded base64url
// whose last one carries no stray bits. A capture token is no agent token.
func TestParseTokenRefuses(t *testing.T) {
	token, _, _ := agent.NewToken()
	body := token[len(agent.TokenPrefix):]
	for _, s := range []string{
		"", agent.TokenPrefix, body, "crmc_" + body, "CRM_AT_" + body, token + "A", token[:len(token)-1], token + "=",
		agent.TokenPrefix + strings.Repeat("+", 43), agent.TokenPrefix + strings.Repeat("A", 42) + "B",
	} {
		if _, ok := agent.ParseToken(s); ok {
			t.Errorf("ParseToken(%q) accepted it", s)
		}
	}
}

// ParseToken never panics, and what it accepts is exactly what it would issue: the prefix and 43
// characters that decode to 32 bytes, hashed as the text given.
func FuzzParseToken(f *testing.F) {
	token, _, _ := agent.NewToken()
	for _, s := range []string{token, "", agent.TokenPrefix, agent.TokenPrefix + strings.Repeat("A", 43), "crm_at_\x00"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		hash, ok := agent.ParseToken(s)
		if !ok {
			return
		}
		sum := sha256.Sum256([]byte(s))
		if len(s) != len(agent.TokenPrefix)+43 || !strings.HasPrefix(s, agent.TokenPrefix) || !bytes.Equal(hash, sum[:]) {
			t.Fatalf("ParseToken accepted %q", s)
		}
	})
}

// agent_token.create answers the token once: the event and a replay under the idempotency key keep
// the record without it, and the database only its hash and hint. The token expires after the days
// chosen, 90 by default (docs/SPEC.md R-3.13.5; docs/assumptions/agents.md#a8).
func TestCreateTokenShowsItOnce(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	before := time.Now()
	opts := command.Options{IdempotencyKey: "token-1"}
	in := agent.CreateTokenInput{AgentID: a.ID, Name: " Build server ", Scopes: []agent.Scope{agent.ScopeWrite, agent.ScopeRead, agent.ScopeRead}}
	tok := mustRun[agent.CreatedAgentToken](t, e, c.owner, "agent_token.create", in, opts)
	if tok.Name != "Build server" || !slices.Equal(tok.Scopes, []agent.Scope{agent.ScopeRead, agent.ScopeWrite}) || tok.TokenHint != tok.Secret[len(tok.Secret)-4:] {
		t.Errorf("token %+v", tok.AgentToken)
	}
	if days := tok.ExpiresAt.Sub(before).Hours() / 24; days < 89.9 || days > 90.1 {
		t.Errorf("expires in %.2f days, want 90", days)
	}
	replay := mustRun[agent.CreatedAgentToken](t, e, c.owner, "agent_token.create", in, opts)
	if replay.Secret != "" || replay.ID != tok.ID {
		t.Errorf("the replay %+v", replay)
	}
	if n := e.count(t, c.ws, "SELECT count(*) FROM events WHERE command = 'agent_token.create' AND result::text LIKE '%' || $1 || '%'", tok.Secret[len(agent.TokenPrefix):]); n != 0 {
		t.Error("the event holds the token")
	}
	year := mustRun[agent.CreatedAgentToken](t, e, c.owner, "agent_token.create", agent.CreateTokenInput{AgentID: a.ID, Name: "Year", Scopes: []agent.Scope{agent.ScopeRead}, ExpiresInDays: 365})
	if days := year.ExpiresAt.Sub(before).Hours() / 24; days < 364.9 || days > 365.1 {
		t.Errorf("expires in %.2f days, want 365", days)
	}
	for _, bad := range []agent.CreateTokenInput{
		{AgentID: a.ID, Name: "x", Scopes: []agent.Scope{agent.ScopeWrite}},
		{AgentID: a.ID, Name: "x", Scopes: []agent.Scope{agent.ScopeRead, "crm:admin"}},
		{AgentID: a.ID, Name: "x"},
		{AgentID: a.ID, Name: "x", Scopes: []agent.Scope{agent.ScopeRead}, ExpiresInDays: 7},
		{AgentID: a.ID, Name: " ", Scopes: []agent.Scope{agent.ScopeRead}},
	} {
		_, err := e.run(c.owner, "agent_token.create", bad)
		wantError(t, err, invalid)
	}
	_, err := e.run(c.owner, "agent_token.create", agent.CreateTokenInput{AgentID: uuid.Must(uuid.NewV7()), Name: "x", Scopes: []agent.Scope{agent.ScopeRead}})
	wantError(t, err, agent.ErrAgentNotFound)
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.deactivate", agent.AgentInput{AgentID: a.ID})
	_, err = e.run(c.owner, "agent_token.create", agent.CreateTokenInput{AgentID: a.ID, Name: "x", Scopes: []agent.Scope{agent.ScopeRead}})
	wantError(t, err, agent.ErrDeactivated)

	list, err := e.reader.Tokens(t.Context(), c.owner, a.ID)
	if err != nil || len(list) != 2 || list[0].ID != year.ID || list[1].ID != tok.ID {
		t.Fatalf("tokens %+v %v", list, err)
	}
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tok.Secret) {
		t.Error("the list holds the token")
	}
}

// A token authenticates as its agent: kind agent, the member role, the agent's line access and policy
// as they are now, in its own workspace only (docs/SPEC.md R-3.13.5).
func TestVerifyIsTheAgent(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := mustRun[agent.Agent](t, e, c.owner, "agent.create", agent.CreateAgentInput{Name: "Triage", Lines: []uuid.UUID{c.line}})
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.set_policy", agent.SetPolicyInput{AgentID: a.ID, Command: "deal.move", Policy: "auto"})
	tok := e.newToken(t, &c, a.ID, agent.ScopeRead, agent.ScopeWrite)
	actor, err := e.auth.Verify(t.Context(), c.ws, tok.Secret, agent.ScopeWrite)
	if err != nil {
		t.Fatal(err)
	}
	if actor.Kind != command.ActorAgent || actor.ID != a.ID || actor.Workspace != c.ws || actor.Role != command.RoleMember ||
		actor.Lines.All || !slices.Equal(actor.Lines.Lines, []uuid.UUID{c.line}) {
		t.Errorf("actor %+v", actor)
	}
	if actor.Policy == nil || actor.Policy.Agent != "Triage" || actor.Policy.For("deal.move") != command.PolicyAuto || actor.Policy.For("deal.delete") != command.PolicyDeny {
		t.Errorf("policy %+v", actor.Policy)
	}
	// An override the server can no longer apply (a name it no longer has, a read set to propose)
	// governs nothing and never makes the actor invalid.
	err = e.store.WithTenant(t.Context(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, xerr := tx.Exec(t.Context(), `INSERT INTO agent_policies (workspace_id, agent_id, command, policy)
			VALUES ($1, $2, 'gone.command', 'deny'), ($1, $2, 'deals.list', 'propose')`, c.ws, a.ID)
		return xerr
	})
	if err != nil {
		t.Fatal(err)
	}
	if actor, err = e.auth.Verify(t.Context(), c.ws, tok.Secret, agent.ScopeRead); err != nil {
		t.Fatal(err)
	}
	if _, kept := actor.Policy.Overrides["gone.command"]; kept || actor.Policy.For("deals.list") != command.PolicyAuto || len(actor.Policy.Overrides) != 1 {
		t.Errorf("overrides %v", actor.Policy.Overrides)
	}
	// A change applies from the next request.
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.update", agent.UpdateAgentInput{AgentID: a.ID, AllLines: ptr(true)})
	if actor, err = e.auth.Verify(t.Context(), c.ws, tok.Secret, agent.ScopeRead); err != nil || !actor.Lines.All {
		t.Errorf("after the change: %+v %v", actor.Lines, err)
	}
	other := e.newCast(t)
	_, err = e.auth.Verify(t.Context(), other.ws, tok.Secret, agent.ScopeRead)
	wantError(t, err, command.ErrUnauthenticated)
}

// A token without crm:write reads but runs no command: insufficient_scope, not unauthenticated.
func TestVerifyScope(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Reader")
	tok := e.newToken(t, &c, a.ID, agent.ScopeRead)
	if _, err := e.auth.Verify(t.Context(), c.ws, tok.Secret, agent.ScopeRead); err != nil {
		t.Errorf("read: %v", err)
	}
	_, err := e.auth.Verify(t.Context(), c.ws, tok.Secret, agent.ScopeWrite)
	wantError(t, err, agent.ErrInsufficientScope)
}

// A revoked token, an expired one, one of a deactivated agent, an unknown one and one that is no
// token are all the same 401 unauthenticated; reactivating the agent brings its tokens back, but never
// a revoked or expired one (docs/SPEC.md R-3.13.4, R-3.13.5).
func TestVerifyRefuses(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	kept := e.newToken(t, &c, a.ID, agent.ScopeRead)
	revoked := e.newToken(t, &c, a.ID, agent.ScopeRead)
	monthly := mustRun[agent.CreatedAgentToken](t, e, c.owner, "agent_token.create", agent.CreateTokenInput{AgentID: a.ID, Name: "Month", Scopes: []agent.Scope{agent.ScopeRead}, ExpiresInDays: 30})
	r := mustRun[agent.AgentToken](t, e, c.owner, "agent_token.revoke", agent.RevokeTokenInput{TokenID: revoked.ID})
	if r.RevokedAt == nil {
		t.Errorf("revoked %+v", r)
	}
	if again := mustRun[agent.AgentToken](t, e, c.owner, "agent_token.revoke", agent.RevokeTokenInput{TokenID: revoked.ID}); !again.RevokedAt.Equal(*r.RevokedAt) {
		t.Errorf("revoking twice moved revokedAt: %v %v", r.RevokedAt, again.RevokedAt)
	}
	_, err := e.run(c.owner, "agent_token.revoke", agent.RevokeTokenInput{TokenID: uuid.Must(uuid.NewV7())})
	wantError(t, err, agent.ErrTokenNotFound)

	unknown, _, _ := agent.NewToken()
	refused := func(what, token string) {
		t.Helper()
		if _, err := e.auth.Verify(t.Context(), c.ws, token, agent.ScopeRead); !isUnauthenticated(err) {
			t.Errorf("%s: %v", what, err)
		}
	}
	refused("revoked", revoked.Secret)
	refused("unknown", unknown)
	refused("no token", "crm_at_short")
	refused("empty", "")
	if _, err := e.auth.Verify(t.Context(), uuid.Nil, kept.Secret, agent.ScopeRead); !isUnauthenticated(err) {
		t.Errorf("no workspace: %v", err)
	}

	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.deactivate", agent.AgentInput{AgentID: a.ID})
	refused("deactivated", kept.Secret)
	mustRun[agent.UpdatedAgent](t, e, c.owner, "agent.reactivate", agent.AgentInput{AgentID: a.ID})
	if _, err := e.auth.Verify(t.Context(), c.ws, kept.Secret, agent.ScopeRead); err != nil {
		t.Errorf("reactivated: %v", err)
	}
	refused("revoked, reactivated", revoked.Secret)

	e.advance(30*24*time.Hour + time.Minute)
	refused("expired", monthly.Secret)
	if _, err := e.auth.Verify(t.Context(), c.ws, kept.Secret, agent.ScopeRead); err != nil {
		t.Errorf("a 90-day token after 30 days: %v", err)
	}
}

func isUnauthenticated(err error) bool { return errors.Is(err, command.ErrUnauthenticated) }

// A token's last use is written when it authenticates, then at most every 5 minutes.
func TestVerifyRecordsUse(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	tok := e.newToken(t, &c, a.ID, agent.ScopeRead)
	lastUsed := func() *time.Time {
		list, err := e.reader.Tokens(t.Context(), c.owner, a.ID)
		if err != nil || len(list) != 1 {
			t.Fatalf("tokens %v %v", list, err)
		}
		return list[0].LastUsedAt
	}
	if lastUsed() != nil {
		t.Fatal("used before it authenticated")
	}
	verify := func() {
		t.Helper()
		if _, err := e.auth.Verify(t.Context(), c.ws, tok.Secret, agent.ScopeRead); err != nil {
			t.Fatal(err)
		}
	}
	verify()
	first := lastUsed()
	if first == nil || first.Sub(e.now()).Abs() > time.Second {
		t.Fatalf("last used %v, now %v", first, e.now())
	}
	e.advance(4 * time.Minute)
	verify()
	if got := lastUsed(); !got.Equal(*first) {
		t.Errorf("written again within 5 minutes: %v", got)
	}
	e.advance(2 * time.Minute)
	verify()
	if got := lastUsed(); !got.After(*first) {
		t.Errorf("not written after 6 minutes: %v", got)
	}
}

// Any list of scopes is accepted exactly when it holds crm:read and nothing but the two scopes; the
// token then has them in order without repeats.
func TestScopesProperty(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	a := e.newAgent(t, &c, "Triage")
	rapid.Check(t, func(rt *rapid.T) {
		scopes := rapid.SliceOfN(rapid.SampledFrom([]agent.Scope{agent.ScopeRead, agent.ScopeWrite, "crm:admin", ""}), 0, 4).Draw(rt, "scopes")
		in := agent.CreateTokenInput{AgentID: a.ID, Name: "Prop", Scopes: scopes}
		valid := slices.Contains(scopes, agent.ScopeRead) && !slices.ContainsFunc(scopes, func(s agent.Scope) bool { return !slices.Contains(agent.Scopes, s) })
		if err := in.Validate(); (err == nil) != valid {
			rt.Fatalf("Validate(%v) = %v", scopes, err)
		}
		if !valid {
			return
		}
		tok := mustRun[agent.CreatedAgentToken](rt, e, c.owner, "agent_token.create", in)
		want := []agent.Scope{agent.ScopeRead}
		if slices.Contains(scopes, agent.ScopeWrite) {
			want = append(want, agent.ScopeWrite)
		}
		if !slices.Equal(tok.Scopes, want) {
			rt.Fatalf("scopes %v from %v", tok.Scopes, scopes)
		}
	})
}
