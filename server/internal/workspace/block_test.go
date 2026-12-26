package workspace_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// signInWithProvider switches the workspace to oidc mode directly, past workspace.set_sign_in_mode's
// checks (its own tests are in package oidc).
func (e env) signInWithProvider(t *testing.T, ws uuid.UUID) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE workspaces SET sign_in_mode = 'oidc' WHERE id = $1", ws)
		return err
	})
	if err != nil {
		t.Fatalf("set the mode: %v", err)
	}
}

// blocked is the people blocked in the actor's workspace.
func (e env) blocked(t *testing.T, actor *command.Actor) []workspace.BlockedMember {
	t.Helper()
	b, err := e.reader.Blocked(t.Context(), actor)
	if err != nil {
		t.Fatalf("blocked: %v", err)
	}
	return b
}

// R-2.4, R-4.5.34: membership.remove blocks the person only where the provider decides who gets in
// (oidc mode), in its own transaction, recording who removed them, when, and the reason they gave
// (trimmed); with passwords nothing is blocked and the reason is not kept. crmd itself removing someone
// blocks them with no one named.
func TestRemoveBlocksInOIDCModeOnly(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	gone := e.addMember(t, r.ws, command.RoleMember, nil)
	out := mustRun[workspace.RemoveMembershipOutput](t, e, r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: gone.membership, Reason: "left"})
	if out.Blocked || out.Removed.UserID != gone.user {
		t.Fatalf("removed in password mode: %+v", out)
	}
	if b := e.blocked(t, r.owner); len(b) != 0 {
		t.Fatalf("blocked in password mode: %+v", b)
	}

	e.signInWithProvider(t, r.ws)
	removed := e.addMember(t, r.ws, command.RoleMember, nil)
	before := time.Now()
	out = mustRun[workspace.RemoveMembershipOutput](t, e, r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: removed.membership, Reason: "  moved to a competitor \n"})
	if !out.Blocked || out.Removed.UserID != removed.user {
		t.Fatalf("removed in oidc mode: %+v", out)
	}
	if _, ok := e.membership(t, r.owner, removed.membership); ok {
		t.Fatal("the membership is still there")
	}
	b := e.blocked(t, r.owner)
	if len(b) != 1 || b[0].User.ID != removed.user || !strings.HasPrefix(b[0].User.Email, "u-") ||
		b[0].BlockedBy == nil || b[0].BlockedBy.ID != r.admin.ID || b[0].Reason == nil || *b[0].Reason != "moved to a competitor" ||
		b[0].BlockedAt.Before(before.Add(-time.Second)) || b[0].BlockedAt.After(time.Now().Add(time.Second)) {
		t.Fatalf("blocked %+v", b)
	}
	events := e.events(t, r.ws)
	last := events[len(events)-1]
	var result workspace.RemoveMembershipOutput
	if err := json.Unmarshal(last.Result, &result); err != nil {
		t.Fatal(err)
	}
	if last.Command != "membership.remove" || !result.Blocked || !strings.Contains(string(last.Entities), removed.user.String()) {
		t.Errorf("the event: %s %s %s", last.Command, last.Result, last.Entities)
	}

	bySystem := e.addMember(t, r.ws, command.RoleMember, nil)
	system := &command.Actor{Kind: command.ActorSystem, Workspace: r.ws}
	if out := mustRun[workspace.RemoveMembershipOutput](t, e, system, "membership.remove", workspace.RemoveMembershipInput{MembershipID: bySystem.membership}); !out.Blocked {
		t.Fatalf("removed by crmd: %+v", out)
	}
	b = e.blocked(t, r.owner)
	if len(b) != 2 || b[0].User.ID != bySystem.user || b[0].BlockedBy != nil || b[0].Reason != nil {
		t.Errorf("blocked by crmd, the latest first: %+v", b)
	}

	_, err := e.run(r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: r.membM, Reason: strings.Repeat("r", workspace.MaxBlockReason+1)})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	if _, ok := e.membership(t, r.owner, r.membM); !ok {
		t.Error("a refused removal removed the member")
	}
	if len(e.blocked(t, r.owner)) != 2 {
		t.Error("a refused removal blocked someone")
	}
}

// R-4.5.34: membership.unblock lets a blocked person back in and answers the block as it was; someone
// not blocked (let in already, or never blocked) is 404 member_not_blocked. A member is never blocked:
// joining lifts a block.
func TestUnblock(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	e.signInWithProvider(t, r.ws)
	removed := e.addMember(t, r.ws, command.RoleMember, nil)
	mustRun[workspace.RemoveMembershipOutput](t, e, r.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: removed.membership, Reason: "by mistake"})

	out := mustRun[workspace.UnblockOutput](t, e, r.admin, "membership.unblock", workspace.UnblockInput{UserID: removed.user})
	if out.Unblocked.User.ID != removed.user || out.Unblocked.BlockedBy == nil || out.Unblocked.BlockedBy.ID != r.owner.ID ||
		out.Unblocked.BlockedBy.Name != "Olive Owner" || out.Unblocked.Reason == nil || *out.Unblocked.Reason != "by mistake" {
		t.Fatalf("unblocked %+v", out)
	}
	if b := e.blocked(t, r.owner); len(b) != 0 {
		t.Fatalf("still blocked: %+v", b)
	}
	events := e.events(t, r.ws)
	if last := events[len(events)-1]; last.Command != "membership.unblock" || !strings.Contains(string(last.Entities), removed.user.String()) {
		t.Errorf("the event: %s %s", last.Command, last.Entities)
	}
	_, err := e.run(r.admin, "membership.unblock", workspace.UnblockInput{UserID: removed.user})
	wantError(t, err, workspace.ErrMemberNotBlocked)
	_, err = e.run(r.admin, "membership.unblock", workspace.UnblockInput{UserID: uuid.Must(uuid.NewV7())})
	wantError(t, err, workspace.ErrMemberNotBlocked)

	// Joining (an old invite accepted with a password, say) lifts the block.
	again := e.addMember(t, r.ws, command.RoleMember, nil)
	mustRun[workspace.RemoveMembershipOutput](t, e, r.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: again.membership})
	if _, err := e.join(t, r.ws, again.user, command.RoleMember, workspace.Access{AllLines: true}); err != nil {
		t.Fatal(err)
	}
	if b := e.blocked(t, r.owner); len(b) != 0 {
		t.Errorf("a member is blocked: %+v", b)
	}
}

// R-2.1, R-4.5.34: unblocking needs the members permission: members and agents, whatever their role,
// are refused and change nothing. GET /v1/members/blocked is for owners and admins too.
func TestBlockingIsForOwnersAndAdmins(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	e.signInWithProvider(t, r.ws)
	removed := e.addMember(t, r.ws, command.RoleMember, nil)
	mustRun[workspace.RemoveMembershipOutput](t, e, r.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: removed.membership})
	for name, actor := range map[string]*command.Actor{
		"member": r.member, "agent with the owner role": asAgent(r.owner), "agent with the admin role": asAgent(r.admin),
	} {
		_, err := e.run(actor, "membership.unblock", workspace.UnblockInput{UserID: removed.user})
		if !errors.Is(err, command.ErrForbidden) {
			t.Errorf("unblock by %s: %v", name, err)
		}
	}
	if b := e.blocked(t, r.owner); len(b) != 1 {
		t.Fatalf("a refused unblock let them in: %+v", b)
	}

	logger, _ := testutil.CaptureLogs(t)
	router := chi.NewRouter()
	httpapi.MountQueries(router, app.Queries(e.store, nil), func(req *http.Request) (command.Actor, error) {
		a, err := workspace.ActorFor(req.Context(), e.store, r.ws, uuid.MustParse(req.Header.Get(userHeader)))
		if err != nil {
			return command.Actor{}, command.ErrUnauthenticated
		}
		return *a, nil
	}, logger)
	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)
	get := func(actor *command.Actor) (int, map[string]any) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/v1/members/blocked", http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set(userHeader, actor.ID.String())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var body map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, body
	}
	status, body := get(r.admin)
	list, _ := body["blocked"].([]any)
	if status != http.StatusOK || len(list) != 1 {
		t.Fatalf("admin: %d %v", status, body)
	}
	entry, _ := list[0].(map[string]any)
	user, _ := entry["user"].(map[string]any)
	by, _ := entry["blockedBy"].(map[string]any)
	if user["id"] != removed.user.String() || by["id"] != r.owner.ID.String() || entry["blockedAt"] == nil || entry["reason"] != nil {
		t.Errorf("the entry %v", entry)
	}
	if status, body := get(r.member); status != http.StatusForbidden || body["code"] != "forbidden" {
		t.Errorf("member: %d %v", status, body)
	}
}

// Tenancy: a block belongs to its workspace. Workspace B sees none of A's blocks and cannot lift
// them; a person blocked in A still joins B, and is blocked in B only by a removal there.
func TestBlocksStayInTheirWorkspace(t *testing.T) {
	e := newEnv(t)
	a := newRoles(t, e)
	b := newRoles(t, e)
	e.signInWithProvider(t, a.ws)
	removed := e.addMember(t, a.ws, command.RoleMember, nil)
	mustRun[workspace.RemoveMembershipOutput](t, e, a.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: removed.membership})

	if got := e.blocked(t, b.owner); len(got) != 0 {
		t.Fatalf("B sees A's blocks: %+v", got)
	}
	_, err := e.run(b.owner, "membership.unblock", workspace.UnblockInput{UserID: removed.user})
	wantError(t, err, workspace.ErrMemberNotBlocked)
	if got := e.blocked(t, a.owner); len(got) != 1 {
		t.Fatalf("B lifted A's block: %+v", got)
	}

	m, err := e.join(t, b.ws, removed.user, command.RoleMember, workspace.Access{AllLines: true})
	if err != nil {
		t.Fatalf("joining B: %v", err)
	}
	if got := e.blocked(t, a.owner); len(got) != 1 || got[0].User.ID != removed.user {
		t.Errorf("joining B lifted A's block: %+v", got)
	}
	if _, ok := e.membership(t, b.owner, m.ID); !ok {
		t.Error("no membership in B")
	}
	// B signs in with passwords: removing them there blocks nothing.
	out := mustRun[workspace.RemoveMembershipOutput](t, e, b.owner, "membership.remove", workspace.RemoveMembershipInput{MembershipID: m.ID})
	if out.Blocked || len(e.blocked(t, b.owner)) != 0 {
		t.Errorf("removed from B: %+v", out)
	}

	// The store's own cross-tenant test covers every table (internal/store TestTenantIsolation); this
	// is the same rule through a transaction scoped to B.
	var n int
	err = e.store.WithTenant(context.Background(), b.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM blocked_members").Scan(&n)
	})
	if err != nil || n != 0 {
		t.Errorf("B's transaction sees %d blocks, %v", n, err)
	}
}

// R-4.5.34, E9: a removal reason holding a control character (other than a tab or a line break) is
// 422 invalid_input in either mode, and the member is neither removed nor blocked.
// Regression: a NUL got past the check, and Postgres refused it as a server error.
func TestRemoveRefusesAControlCharacterInTheReason(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	for _, mode := range []string{"password", "oidc"} {
		if mode == "oidc" {
			e.signInWithProvider(t, r.ws)
		}
		for _, reason := range []string{"left\x00", "\x07ring", "\x1b[31mred", "bad \xff utf-8"} {
			_, err := e.run(r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: r.membM, Reason: reason})
			wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
			if _, ok := e.membership(t, r.owner, r.membM); !ok {
				t.Fatalf("%s mode: a refused removal (%q) removed the member", mode, reason)
			}
			if b := e.blocked(t, r.owner); len(b) != 0 {
				t.Fatalf("%s mode: a refused removal (%q) blocked someone: %+v", mode, reason, b)
			}
		}
	}
}

// R-4.5.34: whatever reason a removal in oidc mode is given, it is either kept with the block exactly
// as given less its surrounding spaces (none when blank), or refused with invalid_input, leaving the
// member in place; never anything else.
func TestRemoveKeepsAnyValidReason(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	e.signInWithProvider(t, r.ws)
	rapid.Check(t, func(rt *rapid.T) {
		reason := rapid.OneOf(rapid.String(), rapid.StringN(0, workspace.MaxBlockReason+2, -1),
			rapid.Map(rapid.SliceOf(rapid.Byte()), func(b []byte) string { return string(b) })).Draw(rt, "reason")
		gone := e.addMember(rt, r.ws, command.RoleMember, nil)
		_, err := e.run(r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: gone.membership, Reason: reason})
		blocked, berr := e.reader.Blocked(context.Background(), r.owner)
		if berr != nil {
			rt.Fatalf("blocked: %v", berr)
		}
		var block *workspace.BlockedMember
		for i := range blocked {
			if blocked[i].User.ID == gone.user {
				block = &blocked[i]
			}
		}
		if err != nil {
			wantError(rt, err, command.Invalid(command.CodeInvalidInput, ""))
			if block != nil {
				rt.Fatalf("a refused removal blocked them: %+v", block)
			}
			return
		}
		want := strings.TrimSpace(reason)
		switch {
		case block == nil:
			rt.Fatal("removed without a block")
		case want == "" && block.Reason != nil:
			rt.Fatalf("a blank reason kept as %q", *block.Reason)
		case want != "" && (block.Reason == nil || *block.Reason != want):
			rt.Fatalf("the reason %q kept as %v", want, block.Reason)
		}
	})
}

// R-4.5.34: the removal reason is kept only with the block, so the event log never holds it, in
// either mode: with passwords it is ignored, and in oidc mode it goes when membership.unblock lifts
// the block.
func TestRemovalKeepsTheReasonOffTheEventLog(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	check := func(mode string) {
		t.Helper()
		gone := e.addMember(t, r.ws, command.RoleMember, nil)
		mustRun[workspace.RemoveMembershipOutput](t, e, r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: gone.membership, Reason: "let go for misconduct"})
		events := e.events(t, r.ws)
		last := events[len(events)-1]
		var args map[string]any
		if err := json.Unmarshal(last.Arguments, &args); err != nil {
			t.Fatal(err)
		}
		if last.Command != "membership.remove" || len(args) != 1 || args["membershipId"] != gone.membership.String() ||
			strings.Contains(string(last.Arguments), "misconduct") {
			t.Errorf("%s mode: the event's arguments %s", mode, last.Arguments)
		}
	}
	check("password")
	e.signInWithProvider(t, r.ws)
	check("oidc")
}

// R-4.5.34: membership.unblock answers the reason, but neither its event nor its idempotency result
// keeps it, so the reason goes when the block does.
func TestUnblockKeepsTheReasonOffTheEventLog(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	e.signInWithProvider(t, r.ws)
	gone := e.addMember(t, r.ws, command.RoleMember, nil)
	mustRun[workspace.RemoveMembershipOutput](t, e, r.admin, "membership.remove", workspace.RemoveMembershipInput{MembershipID: gone.membership, Reason: "let go for misconduct"})

	res, err := e.layer.Run(context.Background(), r.owner, "membership.unblock", workspace.UnblockInput{UserID: gone.user},
		command.Options{IdempotencyKey: "unblock-" + gone.user.String()})
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := res.Output.(workspace.UnblockOutput); !ok || out.Unblocked.Reason == nil || *out.Unblocked.Reason != "let go for misconduct" {
		t.Fatalf("the answer %+v", res.Output)
	}
	events := e.events(t, r.ws)
	last := events[len(events)-1]
	var result struct {
		Unblocked map[string]any `json:"unblocked"`
	}
	if uerr := json.Unmarshal(last.Result, &result); uerr != nil {
		t.Fatal(uerr)
	}
	if last.Command != "membership.unblock" || result.Unblocked["user"] == nil || strings.Contains(string(last.Result), "misconduct") {
		t.Errorf("the event's result %s", last.Result)
	}
	err = e.store.WithTenant(context.Background(), r.ws, func(_ *db.Queries, tx pgx.Tx) error {
		var kept string
		if qerr := tx.QueryRow(context.Background(), "SELECT coalesce(string_agg(k::text, E'\\n'), '') FROM idempotency_keys k").Scan(&kept); qerr != nil {
			return qerr
		}
		if !strings.Contains(kept, "membership.unblock") || strings.Contains(kept, "misconduct") {
			t.Errorf("the idempotency records %s", kept)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// switchToOIDC runs workspace.set_sign_in_mode's own steps in the transaction: the workspace locked,
// then its mode set to oidc (the command itself is tested in package oidc).
func switchToOIDC(ctx context.Context, q *db.Queries, ws uuid.UUID) error {
	if _, err := q.LockWorkspace(ctx, ws); err != nil {
		return err
	}
	_, err := q.SetWorkspaceSignInMode(ctx, db.SetWorkspaceSignInModeParams{ID: ws, SignInMode: "oidc"})
	return err
}

// backendPID is the database backend the transaction runs on.
func backendPID(ctx context.Context, tx pgx.Tx) (int, error) {
	var pid int
	err := tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&pid)
	return pid, err
}

// removed is what a membership.remove run in the background answered.
type removed struct {
	out workspace.RemoveMembershipOutput
	err error
}

// removeInBackground runs membership.remove in a goroutine and answers where its outcome arrives.
func (e env) removeInBackground(ctx context.Context, actor *command.Actor, membership uuid.UUID) <-chan removed {
	done := make(chan removed, 1)
	go func() {
		res, err := e.layer.Run(ctx, actor, "membership.remove", workspace.RemoveMembershipInput{MembershipID: membership}, command.Options{})
		out, _ := res.Output.(workspace.RemoveMembershipOutput)
		done <- removed{out, err}
	}()
	return done
}

// waitFor is what arrives on the channel, failing the test after 30 seconds.
func waitFor[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(30 * time.Second):
		t.Fatalf("%s did not finish", what)
	}
	var zero T
	return zero
}

// R-4.5.34: a removal reads the sign-in mode share-locked, before the membership lock, and holds it to
// its commit, so a switch to oidc that starts meanwhile waits for it: the removal happened before the
// switch, in password mode, and blocks no one.
func TestSwitchWaitsForARemoval(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	ctx := t.Context()
	var done <-chan removed
	switched := make(chan error, 1)
	// The memberships lock, held here, stops the removal after it has read the mode.
	err := e.store.WithTenant(ctx, r.ws, func(q *db.Queries, tx pgx.Tx) error {
		if err := q.LockMemberships(ctx, r.ws); err != nil {
			return err
		}
		pid, err := backendPID(ctx, tx)
		if err != nil {
			return err
		}
		done = e.removeInBackground(ctx, r.admin, r.membM)
		if err := testutil.WaitBlocked(ctx, e.db.App, pid, 1); err != nil {
			return fmt.Errorf("the removal did not wait for the memberships lock: %w", err)
		}
		go func() {
			switched <- e.store.WithTenant(ctx, r.ws, func(q *db.Queries, _ pgx.Tx) error { return switchToOIDC(ctx, q, r.ws) })
		}()
		// The switch waits for the removal's share lock on the workspace, which waits for this one.
		if err := waitWaiting(ctx, e.db.App, 2); err != nil {
			return fmt.Errorf("the switch did not wait for the removal: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res := waitFor(t, done, "the removal"); res.err != nil || res.out.Blocked {
		t.Errorf("the removal before the switch: %+v %v, want removed unblocked", res.out, res.err)
	}
	if err := waitFor(t, switched, "the switch"); err != nil {
		t.Fatalf("the switch: %v", err)
	}
	if b := e.blocked(t, r.owner); len(b) != 0 {
		t.Errorf("blocked by a removal before the switch: %+v", b)
	}
}

// R-4.5.34: a removal that starts while a switch to oidc holds the workspace waits for the switch, then
// reads oidc and blocks the person.
func TestRemovalWaitsForASwitch(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	ctx := t.Context()
	gone := e.addMember(t, r.ws, command.RoleMember, nil)
	var done <-chan removed
	err := e.store.WithTenant(ctx, r.ws, func(q *db.Queries, tx pgx.Tx) error {
		if err := switchToOIDC(ctx, q, r.ws); err != nil {
			return err
		}
		pid, err := backendPID(ctx, tx)
		if err != nil {
			return err
		}
		done = e.removeInBackground(ctx, r.admin, gone.membership)
		if err := testutil.WaitBlocked(ctx, e.db.App, pid, 1); err != nil {
			return fmt.Errorf("the removal did not wait for the switch: %w", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if res := waitFor(t, done, "the removal"); res.err != nil || !res.out.Blocked {
		t.Errorf("the removal after the switch: %+v %v, want blocked", res.out, res.err)
	}
	if b := e.blocked(t, r.owner); len(b) != 1 || b[0].User.ID != gone.user {
		t.Errorf("blocked after the switch: %+v", b)
	}
}

// waitWaiting waits until n sessions of the pool's database wait for a lock, giving up after 20
// seconds or when ctx ends.
func waitWaiting(ctx context.Context, pool *pgxpool.Pool, n int) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	for {
		var waiting int
		if err := pool.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND cardinality(pg_blocking_pids(pid)) > 0").Scan(&waiting); err != nil {
			return fmt.Errorf("count the waiting sessions: %w", err)
		}
		if waiting >= n {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%d sessions wait for a lock, want %d: %w", waiting, n, ctx.Err())
		case <-time.After(10 * time.Millisecond):
		}
	}
}
