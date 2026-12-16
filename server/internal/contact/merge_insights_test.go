package contact_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// A merge moves the agents' insights about the merged person, organisation or folded product lead to
// the survivor, as every other reference (docs/SPEC.md R-3.3.8, R-3.13.8; assumed 2026-12-16, not
// confirmed; listed in docs/assumptions/agents.md), a new version each; insights about other records
// stay where they are.

// newInsight stores an agent's insight about the record and returns its id.
func (e env) newInsight(t fataler, ws, agent uuid.UUID, scope string, id uuid.UUID) uuid.UUID {
	t.Helper()
	out := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		return q.InsertInsight(context.Background(), db.InsertInsightParams{
			WorkspaceID: ws, ID: out, AgentID: agent, Title: "About " + scope, ScopeType: scope, ScopeID: &id,
			BusinessLines: []uuid.UUID{}, Severity: "info", Suggestions: []byte("[]"),
		})
	})
	if err != nil {
		t.Fatalf("store an insight: %v", err)
	}
	return out
}

// newAgentIn stores an agent of every line in the workspace and returns its id.
func (e env) newAgentIn(t fataler, ws uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	err := e.store.WithTenant(context.Background(), ws, func(q *db.Queries, _ pgx.Tx) error {
		_, cerr := q.CreateAgent(context.Background(), db.CreateAgentParams{WorkspaceID: ws, ID: id, Name: "Analyst", AllLines: true, CreatedByKind: "system"})
		return cerr
	})
	if err != nil {
		t.Fatalf("store an agent: %v", err)
	}
	return id
}

// insightScope is the insight's scope record and version.
func (e env) insightScope(t fataler, ws, id uuid.UUID) (scope uuid.UUID, version int64) {
	t.Helper()
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT scope_id, version FROM insights WHERE id = $1", id).Scan(&scope, &version)
	})
	if err != nil {
		t.Fatalf("read the insight: %v", err)
	}
	return scope, version
}

func TestPersonMergeMovesInsights(t *testing.T) {
	e := newInboundMergeEnv(t)
	c := e.newCast(t)
	line, _ := e.lineWithPipeline(t, c.owner, "Product")
	sv := e.newPerson(t, c.owner, "Anna Example", "anna@acme.example")
	m := e.newPerson(t, c.owner, "Anna Exampel", "anna.e@beta.example")
	app, appKey := e.newProduct(t, c.ws, line, "App")
	svApp := e.newProductLead(t, c.ws, line, app, appKey, sv.ID, "sv-app")
	mApp := e.newProductLead(t, c.ws, line, app, appKey, m.ID, "m-app")
	agent := e.newAgentIn(t, c.ws)
	aboutMerged := e.newInsight(t, c.ws, agent, "person", m.ID)
	aboutSurvivor := e.newInsight(t, c.ws, agent, "person", sv.ID)
	aboutFolded := e.newInsight(t, c.ws, agent, "lead", mApp.lead)
	aboutKept := e.newInsight(t, c.ws, agent, "lead", svApp.lead)

	mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID}, sv.Version)

	for _, w := range []struct {
		what      string
		id, scope uuid.UUID
		moved     bool
	}{
		{"the merged person's", aboutMerged, sv.ID, true},
		{"the survivor's", aboutSurvivor, sv.ID, false},
		{"the folded lead's", aboutFolded, svApp.lead, true},
		{"the survivor's lead's", aboutKept, svApp.lead, false},
	} {
		scope, version := e.insightScope(t, c.ws, w.id)
		if scope != w.scope {
			t.Errorf("%s insight is about %s, want %s", w.what, scope, w.scope)
		}
		if want := map[bool]int64{true: 2, false: 1}[w.moved]; version != want {
			t.Errorf("%s insight: version %d, want %d", w.what, version, want)
		}
	}
}

func TestOrganisationMergeMovesInsights(t *testing.T) {
	e := newInboundMergeEnv(t)
	c := e.newCast(t)
	sv := e.newOrganisation(t, c.owner, "Acme")
	m := e.newOrganisation(t, c.owner, "Acme Ltd")
	other := e.newPerson(t, c.owner, "Ben")
	agent := e.newAgentIn(t, c.ws)
	aboutMerged := e.newInsight(t, c.ws, agent, "organisation", m.ID)
	aboutPerson := e.newInsight(t, c.ws, agent, "person", other.ID)

	mustRun[contact.MergedOrganisations](t, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: m.ID})

	if scope, version := e.insightScope(t, c.ws, aboutMerged); scope != sv.ID || version != 2 {
		t.Errorf("the merged organisation's insight is about %s at version %d, want the survivor %s at 2", scope, version, sv.ID)
	}
	if scope, version := e.insightScope(t, c.ws, aboutPerson); scope != other.ID || version != 1 {
		t.Errorf("a person's insight is about %s at version %d, want unchanged", scope, version)
	}
}
