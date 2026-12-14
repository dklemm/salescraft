package store_test

import (
	"cmp"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// wantConstraint fails the test unless err is a check_violation (SQLSTATE 23514) raised by this
// constraint.
func wantConstraint(t *testing.T, err error, constraint, what string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != constraint {
		t.Errorf("%s: got %v, want SQLSTATE 23514 from %s", what, err, constraint)
	}
}

// tokenHash is a random token hash of the given length.
func tokenHash(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b) // crypto/rand does not fail on supported platforms
	return b
}

// inviteRow is a row of invites, valid as given by validInvite.
type inviteRow struct {
	email, role       string
	allLines          bool
	token             []byte
	accepted, revoked *time.Time
	acceptedBy        *uuid.UUID
}

func validInvite() inviteRow {
	return inviteRow{email: "ann@example.com", role: "member", allLines: true, token: tokenHash(32)}
}

// insertInviteRow inserts the invite into the workspace and returns its id.
func insertInviteRow(t *testing.T, s *store.Store, ws uuid.UUID, in *inviteRow) (uuid.UUID, error) {
	t.Helper()
	id, now := newID(t), time.Now()
	return id, execIn(t, s, ws, `INSERT INTO invites (workspace_id, id, email, role, all_lines, token_hash, invited_by,
		created_at, expires_at, accepted_at, accepted_by, revoked_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		ws, id, in.email, in.role, in.allLines, in.token, newID(t), now, now.Add(7*24*time.Hour), in.accepted, in.acceptedBy, in.revoked)
}

// The constraints of migration 4 that only the database enforces (docs/SPEC.md §4.5): an invite's
// email is stored lower-cased and trimmed, owners and admins are invited with all lines, an invite is
// accepted or revoked but never both, it names who accepted it exactly when it was accepted, tokens are
// stored as 32-byte hashes, a user's password version never goes below zero, and an invite's chosen
// lines can never point into another workspace.
func TestAuthConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws, other := newWorkspace(t, s), newWorkspace(t, s)
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, c := range []struct {
		what, constraint string
		change           func(*inviteRow)
	}{
		{"a mixed-case email", "invites_email_check", func(r *inviteRow) { r.email = "Ann@example.com" }},
		{"a space-padded email", "invites_email_check", func(r *inviteRow) { r.email = " ann@example.com" }},
		{"an admin with chosen lines", "invites_owners_and_admins_have_all_lines", func(r *inviteRow) { r.role, r.allLines = "admin", false }},
		{"an owner with chosen lines", "invites_owners_and_admins_have_all_lines", func(r *inviteRow) { r.role, r.allLines = "owner", false }},
		{"accepted and revoked", "invites_accepted_or_revoked", func(r *inviteRow) { r.accepted, r.acceptedBy, r.revoked = &now, &user, &now }},
		{"accepted by nobody", "invites_accepted_by", func(r *inviteRow) { r.accepted = &now }},
		{"accepted by someone but not accepted", "invites_accepted_by", func(r *inviteRow) { r.acceptedBy = &user }},
		{"a 31-byte token hash", "invites_token_hash_check", func(r *inviteRow) { r.token = tokenHash(31) }},
		{"a 33-byte token hash", "invites_token_hash_check", func(r *inviteRow) { r.token = tokenHash(33) }},
	} {
		in := validInvite()
		c.change(&in)
		_, ierr := insertInviteRow(t, s, ws, &in)
		wantConstraint(t, ierr, c.constraint, c.what)
	}
	accepted := validInvite()
	accepted.accepted, accepted.acceptedBy = &now, &user
	if _, err = insertInviteRow(t, s, ws, &accepted); err != nil {
		t.Errorf("an accepted invite: %v", err)
	}
	chosen := validInvite()
	chosen.allLines = false
	invite, err := insertInviteRow(t, s, ws, &chosen)
	if err != nil {
		t.Fatal(err)
	}

	err = execGlobal(t, s, `UPDATE users SET password_version = -1 WHERE id = $1`, user)
	wantConstraint(t, err, "users_password_version_check", "a negative password version")
	err = execIn(t, s, ws, `INSERT INTO password_tokens (workspace_id, id, user_id, purpose, token_hash, created_at, expires_at,
		password_version) VALUES ($1, $2, $3, 'reset', $4, $5, $6, 0)`, ws, newID(t), user, tokenHash(16), now, now.Add(time.Hour))
	wantConstraint(t, err, "password_tokens_token_hash_check", "a password link with a 16-byte token hash")

	// The application checks that the lines are the workspace's; the database holds even without it.
	var lineOfOther uuid.UUID
	if err = s.WithTenant(t.Context(), other, func(q *db.Queries, _ pgx.Tx) error {
		var lerr error
		lineOfOther, lerr = insertBusinessLine(t.Context(), q, other)
		return lerr
	}); err != nil {
		t.Fatal(err)
	}
	err = s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		return q.InsertInviteLines(t.Context(), db.InsertInviteLinesParams{WorkspaceID: ws, InviteID: invite, Lines: []uuid.UUID{lineOfOther}})
	})
	wantCode(t, err, "23503", "an invite of one workspace given a business line of another") // foreign_key_violation
}

// The constraints of migration 4 on sessions, the one global table holding credentials (R-4.5.3): only
// the token's 32-byte SHA-256 is stored, ids are UUIDv7, and a session expires after it was last seen.
func TestSessionConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	insert := func(id uuid.UUID, token []byte, expires time.Time) error {
		return execGlobal(t, s, `INSERT INTO sessions (id, token_hash, user_id, workspace_id, created_at, last_seen, expires_at)
			VALUES ($1, $2, $3, $4, $5, $5, $6)`, id, token, user, ws, now, expires)
	}
	later := now.Add(time.Hour)
	wantConstraint(t, insert(newID(t), tokenHash(31), later), "sessions_token_hash_check", "a 31-byte token hash")
	wantConstraint(t, insert(newID(t), tokenHash(33), later), "sessions_token_hash_check", "a 33-byte token hash")
	wantConstraint(t, insert(uuid.New(), tokenHash(32), later), "sessions_id_check", "a UUIDv4 id")
	wantConstraint(t, insert(newID(t), tokenHash(32), now), "sessions_expires_at_check", "expiring when last seen")
	wantConstraint(t, insert(newID(t), tokenHash(32), now.Add(-time.Second)), "sessions_expires_at_check", "expiring before last seen")
	if err := insert(newID(t), tokenHash(32), later); err != nil {
		t.Errorf("a valid session: %v", err)
	}
}

// An invite turns into a user and a membership on acceptance, so its email, role and line access are
// checked by the same rules as theirs: each pair of constraints calls the one function that holds the
// rule, so the copies cannot drift apart.
func TestInviteRulesAreTheMembershipRules(t *testing.T) {
	s, _ := newStore(t)
	defs := map[string]string{}
	err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `
			SELECT conname, pg_get_constraintdef(oid) FROM pg_constraint
			WHERE conname IN ('users_email_check', 'invites_email_check', 'memberships_role_check', 'invites_role_check',
				'memberships_owners_and_admins_have_all_lines', 'invites_owners_and_admins_have_all_lines')`)
		if err != nil {
			return err
		}
		for rows.Next() {
			var name, def string
			if err := rows.Scan(&name, &def); err != nil {
				return err
			}
			defs[name] = def
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ a, b, want string }{
		{"users_email_check", "invites_email_check", "CHECK (app_email_ok(email))"},
		{"memberships_role_check", "invites_role_check", "CHECK (app_role_ok(role))"},
		{"memberships_owners_and_admins_have_all_lines", "invites_owners_and_admins_have_all_lines", "CHECK (app_role_lines_ok(role, all_lines))"},
	} {
		if defs[c.a] != c.want || defs[c.b] != c.want {
			t.Errorf("%s is %q and %s is %q, want %q for both", c.a, defs[c.a], c.b, defs[c.b], c.want)
		}
	}
	// The rules themselves, as the tables apply them.
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	ws := newWorkspace(t, s)
	err = execGlobal(t, s, `UPDATE users SET email = 'Upper@example.com' WHERE id = $1`, user)
	wantConstraint(t, err, "users_email_check", "a mixed-case user email")
	for _, c := range []struct {
		what, constraint string
		change           func(*inviteRow)
	}{
		{"a 2-character email", "invites_email_check", func(r *inviteRow) { r.email = "a@" }},
		{"a 255-character email", "invites_email_check", func(r *inviteRow) { r.email = strings.Repeat("a", 243) + "@example.com" }},
		{"an unknown role", "invites_role_check", func(r *inviteRow) { r.role = "viewer" }},
	} {
		in := validInvite()
		c.change(&in)
		_, ierr := insertInviteRow(t, s, ws, &in)
		wantConstraint(t, ierr, c.constraint, c.what)
	}
	err = execIn(t, s, ws, `INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'viewer', true)`, ws, newID(t), user)
	wantConstraint(t, err, "memberships_role_check", "a membership with an unknown role")
	err = execIn(t, s, ws, `INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'admin', false)`, ws, newID(t), user)
	wantConstraint(t, err, "memberships_owners_and_admins_have_all_lines", "an admin membership with chosen lines")
	in := validInvite()
	in.email = strings.Repeat("a", 242) + "@example.com" // 254 characters
	if _, err := insertInviteRow(t, s, ws, &in); err != nil {
		t.Errorf("a 254-character email: %v", err)
	}
}

// Migration 4 fills the workspace directory with the workspaces that exist before it, so they go on
// resolving by their host after the upgrade.
func TestWorkspaceDirectoryBackfill(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	if _, err := store.MigrateTo(t.Context(), d.OwnerURL, 3); err != nil {
		t.Fatalf("migrate to 3: %v", err)
	}
	s := store.New(d.App)
	type entry struct {
		slug string
		id   uuid.UUID
	}
	var want []entry
	for range 2 {
		id := newWorkspace(t, s)
		w, err := getWorkspace(t, s, id)
		if err != nil {
			t.Fatal(err)
		}
		want = append(want, entry{w.Slug, id})
	}
	if _, err := store.Migrate(t.Context(), d.OwnerURL); err != nil {
		t.Fatalf("migrate up: %v", err)
	}
	rows, err := d.Superuser(t).Query(t.Context(), `SELECT slug, workspace_id FROM workspace_slugs`)
	if err != nil {
		t.Fatal(err)
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var e entry
		return e, r.Scan(&e.slug, &e.id)
	})
	if err != nil {
		t.Fatal(err)
	}
	bySlug := func(a, b entry) int { return cmp.Compare(a.slug, b.slug) }
	slices.SortFunc(want, bySlug)
	slices.SortFunc(got, bySlug)
	if !slices.Equal(got, want) {
		t.Errorf("workspace_slugs %v, want %v", got, want)
	}
}
