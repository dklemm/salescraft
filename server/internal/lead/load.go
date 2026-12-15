package lead

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// load is the leads as the API shows them, each with its person and organisation, read in one
// statement for all of them.
func load(ctx context.Context, q *db.Queries, workspace uuid.UUID, rows []db.Lead) ([]Lead, error) {
	out := make([]Lead, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	people, orgs := []uuid.UUID{}, []uuid.UUID{}
	for i := range rows {
		if rows[i].PersonID != nil {
			people = append(people, *rows[i].PersonID)
		}
		if rows[i].OrganisationID != nil {
			orgs = append(orgs, *rows[i].OrganisationID)
		}
	}
	found, err := q.LeadContacts(ctx, db.LeadContactsParams{WorkspaceID: workspace, People: people, Organisations: orgs})
	if err != nil {
		return nil, fmt.Errorf("read the leads' people and organisations: %w", err)
	}
	c := contacts{people: map[uuid.UUID]LeadContact{}, organisations: map[uuid.UUID]LeadContact{}}
	for _, r := range found {
		lc := LeadContact{ID: r.ID, Name: r.Name, Deleted: r.Deleted}
		if r.Type == "person" {
			lc.Email = r.Detail
			c.people[r.ID] = lc
			continue
		}
		lc.Domain = r.Detail
		c.organisations[r.ID] = lc
	}
	for i := range rows {
		if out[i], err = leadFrom(&rows[i], &c); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// loadOne is the lead as the API shows it.
func loadOne(ctx context.Context, q *db.Queries, workspace uuid.UUID, row *db.Lead) (Lead, error) {
	out, err := load(ctx, q, workspace, []db.Lead{*row})
	if err != nil {
		return Lead{}, err
	}
	return out[0], nil
}
