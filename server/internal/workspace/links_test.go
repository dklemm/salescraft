package workspace_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// errNoLink is failingLinks' failure.
var errNoLink = errors.New("the token store is down")

// failingLinks writes through the creating transaction, as a token store will, and then fails.
type failingLinks struct{}

func (failingLinks) SetPasswordLink(ctx context.Context, tx command.Tx, w *workspace.Workspace, _ *workspace.User) (string, error) {
	if _, err := tx.Q.CreateBusinessLine(ctx, db.CreateBusinessLineParams{WorkspaceID: w.ID, ID: uuid.Must(uuid.NewV7()), Name: "Written by the links", Colour: "teal", DefaultCurrency: "EUR"}); err != nil {
		return "", err
	}
	return "", errNoLink
}

// When the set-password link cannot be issued, nothing of the workspace is left: not the workspace,
// the owner's user, the membership, the event, nor what the links wrote (SetPasswordLinks: a link
// exists only for a workspace that does).
func TestCreateRollsBackWhenTheLinkFails(t *testing.T) {
	e := newEnv(t)
	slug := "fail-" + strings.ToLower(uuid.Must(uuid.NewV7()).String()[:8])
	email := newEmail()
	_, err := workspace.Create(t.Context(), e.store, failingLinks{}, workspace.CreateInput{Slug: slug, Name: "Fail", OwnerEmail: email})
	if !errors.Is(err, errNoLink) {
		t.Fatalf("Create = %v, want the links' error", err)
	}
	super := e.db.Superuser(t)
	for _, q := range []struct{ what, sql string }{
		{"workspaces", "SELECT count(*) FROM workspaces WHERE slug = '" + slug + "'"},
		{"users", "SELECT count(*) FROM users WHERE email = '" + email + "'"},
		{"memberships", "SELECT count(*) FROM memberships"},
		{"business lines", "SELECT count(*) FROM business_lines"},
		{"events", "SELECT count(*) FROM events"},
	} {
		var n int
		if err := super.QueryRow(t.Context(), q.sql).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q.sql, err)
		}
		if n != 0 {
			t.Errorf("%d %s left after the failed create", n, q.what)
		}
	}
}
