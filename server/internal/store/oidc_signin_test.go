package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// wantUnique fails the test unless err is a unique_violation (SQLSTATE 23505) raised by this constraint.
func wantUnique(t *testing.T, err error, constraint, what string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" || pgErr.ConstraintName != constraint {
		t.Errorf("%s: got %v, want SQLSTATE 23505 from %s", what, err, constraint)
	}
}

// The constraints of migration 32 that only the database enforces (docs/SPEC.md R-4.5.27, R-4.5.29;
// task auth/02): a session is made with a password or the provider, and a provider's session (only
// that) has a fixed end its sliding expiry never passes; an identity's issuer is 1 to 2048 characters
// and its subject 1 to 255, an identity is one user's and a user has one identity per issuer (the auth
// package tells these two apart by name); the app role never changes or deletes an identity.
func TestOIDCSignInConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	other, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	day := now.Add(24 * time.Hour)
	session := func(method string, expires time.Time, end *time.Time) error {
		return execGlobal(t, s, `INSERT INTO sessions (id, token_hash, user_id, workspace_id, created_at, last_seen, expires_at, method, absolute_expires_at)
			VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8)`, newID(t), tokenHash(32), user, ws, now, expires, method, end)
	}
	wantConstraint(t, session("oidc", day, nil), "sessions_absolute_end", "a provider's session without a fixed end")
	wantConstraint(t, session("password", day, &day), "sessions_absolute_end", "a password session with a fixed end")
	wantConstraint(t, session("oidc", day.Add(time.Second), &day), "sessions_absolute_end", "a sliding expiry past the fixed end")
	wantConstraint(t, session("saml", day, nil), "sessions_method_check", "an unknown method")
	if err := session("oidc", day, &day); err != nil {
		t.Errorf("a provider's session: %v", err)
	}
	if err := session("password", day, nil); err != nil {
		t.Errorf("a password session: %v", err)
	}

	const issuer = "https://idp.example/realms/acme"
	identity := func(issuer, subject string, user uuid.UUID) error {
		return execGlobal(t, s, `INSERT INTO user_identities (issuer, subject, user_id, created_at) VALUES ($1, $2, $3, $4)`, issuer, subject, user, now)
	}
	wantConstraint(t, identity(issuer, "", user), "user_identities_subject_check", "an empty subject")
	wantConstraint(t, identity(issuer, strings.Repeat("s", 256), user), "user_identities_subject_check", "a subject of 256 characters")
	wantConstraint(t, identity("", "sub", user), "user_identities_issuer_check", "an empty issuer")
	wantConstraint(t, identity("https://"+strings.Repeat("i", 2041), "sub", user), "user_identities_issuer_check", "an issuer of 2049 characters")
	if err := identity(issuer, strings.Repeat("s", 255), user); err != nil {
		t.Fatalf("an identity at the limits: %v", err)
	}
	if err := identity("https://"+strings.Repeat("i", 2040), "sub", user); err != nil {
		t.Errorf("an issuer of 2048 characters: %v", err)
	}
	wantUnique(t, identity(issuer, strings.Repeat("s", 255), other), "user_identities_pkey", "an identity of two users")
	wantUnique(t, identity(issuer, "another", user), "user_identities_user_issuer", "a second identity at the issuer")
	for _, sql := range []string{
		"UPDATE user_identities SET user_id = $1 WHERE user_id = $2",
		"DELETE FROM user_identities WHERE user_id = $2 AND $1::uuid IS NOT NULL",
	} {
		wantCode(t, execGlobal(t, s, sql, other, user), "42501", sql) // insufficient_privilege
	}
}

// R-4.5.27 (docs/assumptions/auth.md#a16): GetOpenInviteByEmail, which sets the role and lines of
// someone who joins on their first sign-in, finds the newest invite of the workspace for the email
// (whatever its case) that can still be accepted: never a revoked, expired or accepted one, nor another
// workspace's. With none of those, none.
func TestGetOpenInviteByEmail(t *testing.T) {
	s, _ := newStore(t)
	ws, elsewhere := newWorkspace(t, s), newWorkspace(t, s)
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	type invite struct {
		ws                uuid.UUID
		email, role       string
		age               time.Duration
		expired           bool
		revoked, accepted bool
	}
	insert := func(in invite) uuid.UUID {
		t.Helper()
		id := newID(t)
		created := now.Add(-in.age)
		expires := now.Add(7 * 24 * time.Hour)
		if in.expired {
			expires = now.Add(-time.Minute)
		}
		var revoked, accepted *time.Time
		var acceptedBy *uuid.UUID
		if in.revoked {
			revoked = &now
		}
		if in.accepted {
			accepted, acceptedBy = &now, &user
		}
		err := execIn(t, s, in.ws, `INSERT INTO invites (workspace_id, id, email, role, all_lines, token_hash, invited_by, created_at, expires_at,
			accepted_at, accepted_by, revoked_at) VALUES ($1, $2, $3, $4, true, $5, $6, $7, $8, $9, $10, $11)`,
			in.ws, id, in.email, in.role, tokenHash(32), user, created, expires, accepted, acceptedBy, revoked)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	find := func(email string) (uuid.UUID, error) {
		t.Helper()
		var id uuid.UUID
		err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
			inv, qerr := q.GetOpenInviteByEmail(t.Context(), db.GetOpenInviteByEmailParams{WorkspaceID: ws, Email: email, Now: now})
			id = inv.ID
			return qerr
		})
		return id, err
	}

	insert(invite{ws: ws, email: "ann@example.com", role: "member", age: 3 * time.Hour})
	newest := insert(invite{ws: ws, email: "ann@example.com", role: "member", age: 2 * time.Hour})
	insert(invite{ws: ws, email: "ann@example.com", role: "admin", age: time.Hour, revoked: true})
	insert(invite{ws: ws, email: "ann@example.com", role: "admin", age: 30 * time.Minute, expired: true})
	insert(invite{ws: ws, email: "ann@example.com", role: "admin", age: 10 * time.Minute, accepted: true})
	insert(invite{ws: elsewhere, email: "ann@example.com", role: "admin", age: time.Minute})
	for _, email := range []string{"ann@example.com", "Ann@Example.COM"} {
		if got, err := find(email); err != nil || got != newest {
			t.Errorf("%s: %s %v, want the newest open invite %s", email, got, err, newest)
		}
	}

	insert(invite{ws: ws, email: "bob@example.com", role: "admin", age: time.Hour, revoked: true})
	insert(invite{ws: ws, email: "bob@example.com", role: "admin", age: time.Hour, expired: true})
	insert(invite{ws: ws, email: "bob@example.com", role: "admin", age: time.Hour, accepted: true})
	insert(invite{ws: elsewhere, email: "bob@example.com", role: "admin", age: time.Hour})
	if got, err := find("bob@example.com"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("only invites that cannot be accepted here: %s %v, want none", got, err)
	}
}

// R-4.5.31, R-4.5.29: a switch to oidc ends the workspace's password sessions but those of the user
// who keeps theirs (the owner switching; uuid.Nil, crmd itself, keeps none). A session made with the
// provider goes on, and so does a password session in another workspace.
func TestDeleteWorkspacePasswordSessions(t *testing.T) {
	s, _ := newStore(t)
	ws, other := newWorkspace(t, s), newWorkspace(t, s)
	owner, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	member, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	day := now.Add(24 * time.Hour)
	session := func(ws, user uuid.UUID, method string, end *time.Time) uuid.UUID {
		t.Helper()
		id := newID(t)
		err := execGlobal(t, s, `INSERT INTO sessions (id, token_hash, user_id, workspace_id, created_at, last_seen, expires_at, method, absolute_expires_at)
			VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8)`, id, tokenHash(32), user, ws, now, day, method, end)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	ownerPassword := session(ws, owner, "password", nil)
	memberPassword := session(ws, member, "password", nil)
	memberProvider := session(ws, member, "oidc", &day)
	ownerProvider := session(ws, owner, "oidc", &day)
	elsewhere := session(other, member, "password", nil)
	deleteKeeping := func(keep uuid.UUID) int64 {
		t.Helper()
		var n int64
		err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
			var err error
			n, err = q.DeleteWorkspacePasswordSessions(t.Context(), db.DeleteWorkspacePasswordSessionsParams{WorkspaceID: ws, KeepUserID: keep})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	left := func() map[uuid.UUID]bool {
		t.Helper()
		ids := map[uuid.UUID]bool{}
		err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
			rows, err := tx.Query(t.Context(), "SELECT id FROM sessions WHERE user_id = ANY($1)", []uuid.UUID{owner, member})
			if err != nil {
				return err
			}
			got, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
			for _, id := range got {
				ids[id] = true
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}

	if n := deleteKeeping(owner); n != 1 {
		t.Errorf("keeping the owner's: %d ended, want the member's password session", n)
	}
	if got := left(); len(got) != 4 || got[memberPassword] || !got[ownerPassword] || !got[memberProvider] || !got[ownerProvider] || !got[elsewhere] {
		t.Errorf("keeping the owner's, left %v", got)
	}
	if n := deleteKeeping(uuid.Nil); n != 1 {
		t.Errorf("keeping no one's: %d ended, want the owner's password session", n)
	}
	if got := left(); len(got) != 3 || got[ownerPassword] || !got[memberProvider] || !got[ownerProvider] || !got[elsewhere] {
		t.Errorf("keeping no one's, left %v", got)
	}
}
