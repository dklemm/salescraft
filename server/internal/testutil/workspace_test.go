package testutil_test

import (
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

func TestNewWorkspaceCreatesDistinctWorkspaces(t *testing.T) {
	st := store.New(testutil.NewDB(t).App)
	a, b := testutil.NewWorkspace(t, st), testutil.NewWorkspace(t, st)
	if a == b {
		t.Fatalf("two workspaces share the id %s", a)
	}
	slugs := map[string]bool{}
	for _, id := range []uuid.UUID{a, b} {
		err := st.WithTenant(t.Context(), id, func(q *db.Queries, _ pgx.Tx) error {
			ws, err := q.GetWorkspace(t.Context(), id)
			slugs[ws.Slug] = true
			return err
		})
		if err != nil {
			t.Fatalf("workspace %s: %v", id, err)
		}
	}
	if len(slugs) != 2 {
		t.Errorf("slugs %v, want two distinct", slugs)
	}
}

func TestWorkspaceSlugIsValidAndFresh(t *testing.T) {
	valid := regexp.MustCompile(`^ws-[a-z0-9]{12}$`)
	seen := map[string]bool{}
	for range 100 {
		s := testutil.WorkspaceSlug()
		if !valid.MatchString(s) || seen[s] {
			t.Fatalf("slug %q: valid %v, seen before %v", s, valid.MatchString(s), seen[s])
		}
		seen[s] = true
	}
}
