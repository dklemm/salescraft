package contact

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// refs checks person_ref and org_ref values against the people and organisations of a workspace, in
// the transaction q runs in.
type refs struct {
	q         *db.Queries
	workspace uuid.UUID
}

// NewRefs is the lookup the custom field validator checks reference values with (customfield.Refs):
// a reference must name a person or organisation of the workspace that is not deleted (docs/SPEC.md
// R-3.8.6). q is the command's transaction.
func NewRefs(q *db.Queries, workspace uuid.UUID) customfield.Refs {
	return refs{q: q, workspace: workspace}
}

// Missing returns those of ids that are not a live record of the kind, each once.
func (r refs) Missing(ctx context.Context, kind customfield.RefKind, ids []uuid.UUID) ([]uuid.UUID, error) {
	var (
		live []uuid.UUID
		err  error
	)
	switch kind {
	case customfield.RefPerson:
		live, err = r.q.LivePeople(ctx, db.LivePeopleParams{WorkspaceID: r.workspace, Ids: ids})
	case customfield.RefOrganisation:
		live, err = r.q.LiveOrganisations(ctx, db.LiveOrganisationsParams{WorkspaceID: r.workspace, Ids: ids})
	default:
		return nil, fmt.Errorf("contact: no references of kind %q", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("contact: look up %s references: %w", kind, err)
	}
	var missing []uuid.UUID
	for _, id := range ids {
		if !slices.Contains(live, id) && !slices.Contains(missing, id) {
			missing = append(missing, id)
		}
	}
	return missing, nil
}
