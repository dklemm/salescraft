package contact_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// inTx runs fn in a command transaction of the workspace that commits, as another feature's command
// calls the entry points (docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md).
func (e env) inTx(t fataler, ws uuid.UUID, fn func(tx command.Tx) error) error {
	t.Helper()
	return e.store.WithTenant(context.Background(), ws, func(q *db.Queries, tx pgx.Tx) error {
		return fn(command.Tx{Q: q, SQL: tx})
	})
}

// The entry points other commands call inside their transaction follow the commands' rules: a person
// or an organisation is matched by address or domain, else created; invalid input is refused; a
// relationship is created only when the subject has none in use with the line, else the one it has is
// answered unchanged.
func TestEntryPoints(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	ctx := context.Background()
	line := e.newLine(t, c.owner, "Partners")

	var first, again contact.PersonCreated
	var org contact.OrganisationCreated
	err := e.inTx(t, c.ws, func(tx command.Tx) error {
		var ierr error
		if first, _, ierr = contact.MatchOrCreatePerson(ctx, tx, c.owner, contact.CreatePersonInput{Name: "Anna", Emails: []string{"anna@acme.example"}}); ierr != nil {
			return ierr
		}
		if again, _, ierr = contact.MatchOrCreatePerson(ctx, tx, c.owner, contact.CreatePersonInput{Name: "A.", Emails: []string{"ANNA@acme.example"}}); ierr != nil {
			return ierr
		}
		org, _, ierr = contact.MatchOrCreateOrganisation(ctx, tx, c.owner, contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.example"}})
		return ierr
	})
	if err != nil || !first.Created || again.Created || again.ID != first.ID || again.Name != "Anna" || !org.Created {
		t.Fatalf("matched or created: %+v %+v %+v %v", first, again, org, err)
	}
	err = e.inTx(t, c.ws, func(tx command.Tx) error {
		_, _, ierr := contact.MatchOrCreatePerson(ctx, tx, c.owner, contact.CreatePersonInput{Name: " "})
		return ierr
	})
	if !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
		t.Errorf("a blank name: %v", err)
	}

	var made, kept contact.Relationship
	var created, createdAgain bool
	err = e.inTx(t, c.ws, func(tx command.Tx) error {
		var ierr error
		in := contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &first.ID, Status: contact.StatusProspect}
		if made, created, ierr = contact.EnsureRelationship(ctx, tx, c.owner, in); ierr != nil {
			return ierr
		}
		in.Status = contact.StatusCustomer
		kept, createdAgain, ierr = contact.EnsureRelationship(ctx, tx, c.owner, in)
		return ierr
	})
	if err != nil || !created || createdAgain || kept.ID != made.ID || kept.Status != contact.StatusProspect || len(contact.RelationshipRefs(&made)) != 2 {
		t.Errorf("ensured: %+v %v, %+v %v, %v", made, created, kept, createdAgain, err)
	}
	err = e.inTx(t, c.ws, func(tx command.Tx) error {
		_, _, ierr := contact.EnsureRelationship(ctx, tx, c.owner, contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &first.ID, OrganisationID: &org.ID})
		return ierr
	})
	if !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
		t.Errorf("two subjects: %v", err)
	}
	if n := e.count(t, c.ws, "events"); n != 1 {
		t.Errorf("%d events, want business_line.create's alone: the entry points write none of their own", n)
	}
}

// Two transactions that ensure the same subject's relationship with a line at once (two conversions of
// leads of one organisation, say) both succeed: the second waits for the first and answers the
// relationship it created, not 409 relationship_exists (review finding server-crm behaviour,
// 2026-12-15).
func TestEnsureRelationshipConcurrently(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	ctx := context.Background()
	line := e.newLine(t, c.owner, "Partners")
	anna := e.newPerson(t, c.owner, "Anna")
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"})
	for name, in := range map[string]contact.CreateRelationshipInput{
		"a person":        {BusinessLineID: line, PersonID: &anna.ID},
		"an organisation": {BusinessLineID: line, OrganisationID: &acme.ID},
	} {
		var first contact.Relationship
		type result struct {
			r       contact.Relationship
			created bool
			err     error
		}
		second := make(chan result, 1)
		done := make(chan error, 1)
		err := e.inTx(t, c.ws, func(tx command.Tx) error {
			var created bool
			var ierr error
			if first, created, ierr = contact.EnsureRelationship(ctx, tx, c.owner, in); ierr != nil || !created {
				return errors.Join(ierr, errors.New("the first did not create the relationship"))
			}
			go func() {
				var res result
				res.err = e.store.WithTenant(ctx, c.ws, func(q *db.Queries, sql pgx.Tx) error {
					var serr error
					res.r, res.created, serr = contact.EnsureRelationship(ctx, command.Tx{Q: q, SQL: sql}, c.owner, in)
					return serr
				})
				second <- res
				done <- res.err
			}()
			e.waitForLockWaits(ctx, t, c.ws, 1, done)
			return nil
		})
		if err != nil {
			t.Fatalf("%s: the first: %v", name, err)
		}
		if got := <-second; got.err != nil || got.created || got.r.ID != first.ID {
			t.Errorf("%s: the second answered %+v created %v (%v), want the first's %s", name, got.r, got.created, got.err, first.ID)
		}
	}
}
