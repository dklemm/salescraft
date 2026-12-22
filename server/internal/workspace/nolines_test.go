package workspace_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/demo"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-2.3: a member with no lines (a newcomer's default, docs/decisions/2026-12-22-sign-in-is-per-workspace-either-passwords-or-one-oidc-provid.md)
// sees the people and organisations every line shares, and no deal, lead or relationship.
func TestMemberWithNoLinesSeesOnlySharedContacts(t *testing.T) {
	d := testutil.NewDB(t)
	st := store.New(d.App)
	ctx := t.Context()
	out, err := workspace.Create(ctx, st, workspace.NoSetPasswordLinks{},
		workspace.CreateInput{Slug: "nolines", Name: "No lines", OwnerEmail: "owner@crm.example", OwnerName: "Olive Owner"})
	if err != nil {
		t.Fatal(err)
	}
	ws := out.Workspace.ID
	logger, _ := testutil.CaptureLogs(t)
	reg := app.Commands(nil)
	plan := demo.New(7, time.Now())
	if _, err = demo.Seed(ctx, &demo.Config{Store: st, Registry: reg, Logger: logger}, ws, &plan); err != nil {
		t.Fatal(err)
	}
	owner, err := workspace.ActorFor(ctx, st, ws, out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	var line uuid.UUID
	err = st.WithTenant(ctx, ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT id FROM business_lines ORDER BY name LIMIT 1").Scan(&line)
	})
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(st, reg)
	if _, err = layer.Run(ctx, owner, "lead.create", lead.CreateLeadInput{
		BusinessLineID: line, Person: &contact.CreatePersonInput{Name: "Lena Lead", Emails: []string{"lena@lead.example"}},
	}, command.Options{}); err != nil {
		t.Fatal(err)
	}

	e := env{db: d, store: st}
	none := e.addMember(t, ws, command.RoleMember, []uuid.UUID{})
	member, err := workspace.ActorFor(ctx, st, ws, none.user)
	if err != nil {
		t.Fatal(err)
	}
	if member.HasAllLines() || len(member.Lines.Lines) != 0 {
		t.Fatalf("the member has %+v", member.Lines)
	}

	contacts, deals, leads := contact.NewReader(st), deal.NewReader(st), lead.NewReader(st)
	for _, c := range []struct {
		who      string
		actor    *command.Actor
		wantDeal bool
	}{{"the owner", owner, true}, {"a member with no lines", member, false}} {
		people, err := contacts.People(ctx, c.actor, &contact.Filter{}, nil, 200)
		if err != nil || len(people) == 0 {
			t.Errorf("%s sees %d people: %v", c.who, len(people), err)
		}
		orgs, err := contacts.Organisations(ctx, c.actor, &contact.Filter{}, nil, 200)
		if err != nil || len(orgs) == 0 {
			t.Errorf("%s sees %d organisations: %v", c.who, len(orgs), err)
		}
		relationships := 0
		for i := range people {
			p, perr := contacts.Person(ctx, c.actor, people[i].ID)
			if perr != nil {
				t.Fatal(perr)
			}
			relationships += len(p.Relationships)
		}
		ds, err := deals.Deals(ctx, c.actor, &deal.Filter{}, nil, 200)
		if err != nil {
			t.Fatal(err)
		}
		ls, err := leads.Leads(ctx, c.actor, &lead.Filter{}, nil, 200)
		if err != nil {
			t.Fatal(err)
		}
		if (len(ds) > 0) != c.wantDeal || (len(ls) > 0) != c.wantDeal || (relationships > 0) != c.wantDeal {
			t.Errorf("%s sees %d deals, %d leads, %d relationships", c.who, len(ds), len(ls), relationships)
		}
	}
}
