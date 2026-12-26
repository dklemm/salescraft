package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// execGlobal runs one statement in a global transaction (users are not tenant rows).
func execGlobal(t *testing.T, s *store.Store, sql string, args ...any) error {
	t.Helper()
	return s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		_, err := tx.Exec(t.Context(), sql, args...)
		return err
	})
}

// The constraints of migration 3 that only the database enforces (docs/SPEC.md §2, §4.4): users'
// emails are stored lower-cased and trimmed (GetUserByEmail relies on it), locales are the supported
// ones, ids are UUIDv7, business line names are trimmed, non-blank and unique in any case, and a
// membership's chosen lines can never point into another workspace.
func TestMembersConstraints(t *testing.T) {
	s, _ := newStore(t)
	const insertUser = "INSERT INTO users (id, email, locale) VALUES ($1, $2, $3)"

	for _, c := range []struct{ what, email, locale string }{
		{"a mixed-case email", "Ann@example.com", "en-US"},
		{"a space-padded email", " ann@example.com", "en-US"},
		{"a 2-character email", "a@", "en-US"},
		{"a 255-character email", strings.Repeat("a", 243) + "@example.com", "en-US"},
		{"an unknown locale", "ann@example.com", "pt-BR"},
	} {
		wantCode(t, execGlobal(t, s, insertUser, newID(t), c.email, c.locale), "23514", c.what)
	}
	wantCode(t, execGlobal(t, s, insertUser, uuid.New(), "v4@example.com", "en-US"), "23514", "a UUIDv4 user id")
	if err := execGlobal(t, s, insertUser, newID(t), strings.Repeat("a", 242)+"@example.com", "de-CH"); err != nil {
		t.Errorf("a 254-character email in de-CH: %v", err)
	}

	ws := newWorkspace(t, s)
	// Migration 5 added the colour and the default currency (docs/SPEC.md §4.4); catalogue_test.go checks them.
	const insertLine = "INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, $3, 'indigo', 'EUR')"
	for _, c := range []struct{ what, name string }{
		{"a blank name", "   "},
		{"a padded name", " Consulting"},
		{"a 101-character name", strings.Repeat("x", 101)},
	} {
		wantCode(t, execIn(t, s, ws, insertLine, ws, newID(t), c.name), "23514", "business line with "+c.what)
	}
	wantCode(t, execIn(t, s, ws, insertLine, ws, uuid.New(), "V4"), "23514", "a UUIDv4 business line id")
	if err := execIn(t, s, ws, insertLine, ws, newID(t), strings.Repeat("x", 100)); err != nil {
		t.Errorf("a 100-character business line name: %v", err)
	}
	if err := execIn(t, s, ws, insertLine, ws, newID(t), "Consulting"); err != nil {
		t.Fatal(err)
	}
	wantCode(t, execIn(t, s, ws, insertLine, ws, newID(t), "CONSULTING"), "23505", "a case-only duplicate business line name")

	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	const insertMembership = "INSERT INTO memberships (workspace_id, id, user_id, role, all_lines) VALUES ($1, $2, $3, 'member', true)"
	wantCode(t, execIn(t, s, ws, insertMembership, ws, uuid.New(), user), "23514", "a UUIDv4 membership id")
	if err := execIn(t, s, ws, insertMembership, ws, newID(t), user); err != nil {
		t.Fatal(err)
	}
	wantCode(t, execIn(t, s, ws, insertMembership, ws, newID(t), user), "23505", "a second membership of the same user")
}

// A membership in workspace A can not be given a business line of workspace B, even when the
// application's own check is skipped (docs/SPEC.md §4.4: a row can never point into another workspace).
func TestMembershipLinesStayInTheirWorkspace(t *testing.T) {
	s, _ := newStore(t)
	a, b := newWorkspace(t, s), newWorkspace(t, s)
	var lineOfB uuid.UUID
	if err := s.WithTenant(t.Context(), b, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		lineOfB, err = insertBusinessLine(t.Context(), q, b)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	user, err := insertUserID(t, s)
	if err != nil {
		t.Fatal(err)
	}
	err = s.WithTenant(t.Context(), a, func(q *db.Queries, _ pgx.Tx) error {
		m, merr := q.CreateMembership(t.Context(), db.CreateMembershipParams{WorkspaceID: a, ID: newID(t), UserID: user, Role: "member"})
		if merr != nil {
			return merr
		}
		return q.InsertMembershipLines(t.Context(), db.InsertMembershipLinesParams{WorkspaceID: a, MembershipID: m.ID, Lines: []uuid.UUID{lineOfB}})
	})
	wantCode(t, err, "23503", "a membership of A given a business line of B") // foreign_key_violation
}

// A workspace and its users choose from the same locales: both columns use the app_locale domain.
func TestLocalesAreOneList(t *testing.T) {
	s, _ := newStore(t)
	var types []string
	err := s.WithGlobal(t.Context(), func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), `
			SELECT domain_name FROM information_schema.columns
			WHERE (table_name, column_name) IN (('workspaces', 'default_locale'), ('users', 'locale'))`)
		if err != nil {
			return err
		}
		types, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(types) != 2 || types[0] != "app_locale" || types[1] != "app_locale" {
		t.Errorf("the locale columns' domains are %v, want app_locale for both", types)
	}
}

// Locking a workspace to change it (workspace.rename) does not hold up other commands in the
// workspace: their foreign-key checks on workspace_id go on (the decision of 2026-12-14 on workspace
// commands turns down a lock that stalls them).
func TestLockWorkspaceLetsOtherWritesGoOn(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.LockWorkspace(t.Context(), ws); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		return s.WithTenant(ctx, ws, func(q2 *db.Queries, _ pgx.Tx) error {
			_, err := insertBusinessLine(ctx, q2, ws)
			return err
		})
	})
	if err != nil {
		t.Errorf("a business line insert while the workspace is locked: %v", err)
	}
}

// R-4.5.32: the sign-in mode a password command reads is share-locked until it commits, so a switch
// of the mode (LockWorkspace) waits for it, while another password command and other writes in the
// workspace go on. FOR KEY SHARE, or no lock, would let the switch through (the decision of
// 2026-12-22 on password commands re-checking the sign-in mode turns it down for that).
func TestShareWorkspaceSignInModeHoldsUpASwitch(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, err := q.ShareWorkspaceSignInMode(t.Context(), ws); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		err := s.WithTenant(ctx, ws, func(q2 *db.Queries, _ pgx.Tx) error {
			if _, err := q2.ShareWorkspaceSignInMode(ctx, ws); err != nil {
				return err
			}
			_, err := insertBusinessLine(ctx, q2, ws)
			return err
		})
		if err != nil {
			t.Errorf("another password command while the mode is share-locked: %v", err)
		}
		short, cancelShort := context.WithTimeout(t.Context(), 300*time.Millisecond)
		defer cancelShort()
		err = s.WithTenant(short, ws, func(q2 *db.Queries, _ pgx.Tx) error {
			_, lerr := q2.LockWorkspace(short, ws)
			return lerr
		})
		if !pgconn.Timeout(err) {
			t.Errorf("a switch while the mode is share-locked: %v, want it to wait", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// insertUserID inserts a user through a global transaction.
func insertUserID(t *testing.T, s *store.Store) (uuid.UUID, error) {
	t.Helper()
	var id uuid.UUID
	err := s.WithGlobal(t.Context(), func(q *db.Queries, _ pgx.Tx) error {
		var err error
		id, err = insertUser(t.Context(), q)
		return err
	})
	return id, err
}
