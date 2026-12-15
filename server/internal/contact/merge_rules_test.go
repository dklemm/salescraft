package contact_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// R-3.3.8, R-2.6: a member restricted to some lines cannot merge an organisation with a record of
// another line (a relationship, a deal, an activity or note of a deal, a reference from a deal), nor a
// person with an activity or note of a deal of another line; someone with every line can.
func TestMergeRefusesHiddenLinesOfEveryKind(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	mine, _ := e.lineWithPipeline(t, c.owner, "Mine")
	hidden, pHidden := e.lineWithPipeline(t, c.owner, "Hidden")
	member := e.member(t, c.ws, command.RoleMember, mine)
	hiddenDeal := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pHidden, Title: "Hidden"})
	orgKey := "org_ref_" + uuid.NewString()[:8]
	e.refField(t, c.owner, customfield.EntityDeal, &hidden, orgKey, customfield.TypeOrgRef)

	activityOf := func(links activity.Links) {
		links.DealID = &hiddenDeal.ID
		mustRun[activity.Activity](t, e, c.owner, "activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: "Call", DueDate: "2026-12-20"}, Links: links,
		})
	}
	noteOf := func(links activity.Links) {
		links.DealID = &hiddenDeal.ID
		mustRun[activity.Note](t, e, c.owner, "note.create", activity.CreateNoteInput{Body: "Note", Links: links})
	}
	orgCases := map[string]func(m uuid.UUID){
		"relationship": func(m uuid.UUID) {
			mustRun[contact.Relationship](t, e, c.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: hidden, OrganisationID: &m})
		},
		"deal": func(m uuid.UUID) {
			mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pHidden, Title: "Of it", OrganisationID: &m})
		},
		"activity of a deal": func(m uuid.UUID) { activityOf(activity.Links{OrganisationID: &m}) },
		"note of a deal":     func(m uuid.UUID) { noteOf(activity.Links{OrganisationID: &m}) },
		"reference": func(m uuid.UUID) {
			mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: pHidden, Title: "Ref", Custom: contact.Custom{orgKey: refValue(m)}})
		},
	}
	for name, setup := range orgCases {
		t.Run("organisation/"+name, func(t *testing.T) {
			sv := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Survivor " + name}).Organisation
			m := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Merged " + name}).Organisation
			setup(m.ID)
			before := scalar[int64](t, e, c.ws, "SELECT version FROM organisations WHERE id = $1", m.ID)
			_, err := e.run(member, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: m.ID})
			wantError(t, err, command.ErrLineForbidden)
			if v := scalar[int64](t, e, c.ws, "SELECT version FROM organisations WHERE id = $1 AND deleted_at IS NULL", m.ID); v != before {
				t.Errorf("a refused merge changed the merged organisation: version %d, was %d", v, before)
			}
			mustRun[contact.MergedOrganisations](t, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: sv.ID, MergedID: m.ID})
		})
	}
	personCases := map[string]func(m uuid.UUID){
		"activity of a deal": func(m uuid.UUID) { activityOf(activity.Links{PersonID: &m}) },
		"note of a deal":     func(m uuid.UUID) { noteOf(activity.Links{PersonID: &m}) },
	}
	for name, setup := range personCases {
		t.Run("person/"+name, func(t *testing.T) {
			sv := e.newPerson(t, c.owner, "Survivor "+name)
			m := e.newPerson(t, c.owner, "Merged "+name)
			setup(m.ID)
			_, err := e.run(member, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
			wantError(t, err, command.ErrLineForbidden)
			if got := e.person(t, c.owner, m.ID); got.DeletedAt != nil {
				t.Errorf("a refused merge deleted the merged person")
			}
			mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
		})
	}
}

// R-3.3.8: organisation.merge refuses a stale If-Match (the survivor's version), a stale mergedVersion
// and a deleted survivor, and changes nothing.
func TestOrganisationMergeRefusesStaleAndDeleted(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	newOrg := func(name, domain string) contact.Organisation {
		return mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: name, Domains: []string{domain}}).Organisation
	}
	a, b, gone := newOrg("A", "a.example"), newOrg("B", "b.example"), newOrg("Gone", "gone.example")
	mustRun[contact.UpdatedOrganisation](t, e, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: gone.ID})

	_, err := e.run(c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: a.ID, MergedID: b.ID}, a.Version+1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: a.ID, MergedID: b.ID, MergedVersion: ptr(b.Version + 1)})
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: gone.ID, MergedID: b.ID})
	wantError(t, err, contact.ErrOrganisationDeleted)
	for _, o := range []contact.Organisation{a, b} {
		if v := scalar[int64](t, e, c.ws, "SELECT version FROM organisations WHERE id = $1 AND deleted_at IS NULL", o.ID); v != o.Version {
			t.Errorf("a refused merge changed %s: version %d, was %d", o.Name, v, o.Version)
		}
	}
	// The current versions merge them.
	mustRun[contact.MergedOrganisations](t, e, c.owner, "organisation.merge", contact.MergeOrganisationsInput{SurvivorID: a.ID, MergedID: b.ID, MergedVersion: ptr(b.Version)})
}

// mainOrganisation is the organisation of the person's main link (deleted or not), or uuid.Nil.
func mainOrganisation(t *testing.T, e env, ws, person uuid.UUID) uuid.UUID {
	t.Helper()
	return scalar[uuid.UUID](t, e, ws,
		"SELECT coalesce((SELECT organisation_id FROM person_organisations WHERE person_id = $1 AND is_primary), '00000000-0000-0000-0000-000000000000'::uuid)", person)
}

// R-3.3.8: the merged person's main organisation stays main while the survivor has none, also when the
// survivor was linked to it already, and also when the survivor's only main link is to a deleted
// organisation (R-3.3.7: it does not count, assumed a61); a survivor with a main organisation keeps it.
func TestPersonMergeKeepsTheMainOrganisation(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	newOrg := func(name string) uuid.UUID {
		return mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: name}).ID
	}
	link := func(person, org uuid.UUID, primary *bool) {
		mustRun[contact.UpdatedPerson](t, e, c.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: person, OrganisationID: org, Primary: primary})
	}

	t.Run("linked to it already, without a main one", func(t *testing.T) {
		acme, other := newOrg("Acme"), newOrg("Other")
		sv, m := e.newPerson(t, c.owner, "Survivor"), e.newPerson(t, c.owner, "Merged")
		link(sv.ID, other, nil)
		link(sv.ID, acme, ptr(false))
		mustRun[contact.UpdatedPerson](t, e, c.owner, "person.unlink_organisation", contact.UnlinkOrganisationInput{PersonID: sv.ID, OrganisationID: other})
		link(m.ID, acme, nil)
		if got := mainOrganisation(t, e, c.ws, sv.ID); got != uuid.Nil {
			t.Fatalf("the survivor has a main organisation before the merge: %s", got)
		}
		mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
		if got := mainOrganisation(t, e, c.ws, sv.ID); got != acme {
			t.Errorf("main organisation %s, want Acme %s", got, acme)
		}
	})
	t.Run("the survivor's main one deleted", func(t *testing.T) {
		gone, beta := newOrg("Gone"), newOrg("Beta")
		sv, m := e.newPerson(t, c.owner, "Survivor"), e.newPerson(t, c.owner, "Merged")
		link(sv.ID, gone, nil)
		mustRun[contact.UpdatedOrganisation](t, e, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: gone})
		link(m.ID, beta, nil)
		out := mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
		if got := out.Organisations; len(got) != 1 || got[0].OrganisationID != beta || !got[0].Primary {
			t.Errorf("organisations %+v, want Beta as the main one", got)
		}
	})
	t.Run("the survivor has a main one", func(t *testing.T) {
		acme, beta := newOrg("Acme"), newOrg("Beta")
		sv, m := e.newPerson(t, c.owner, "Survivor"), e.newPerson(t, c.owner, "Merged")
		link(sv.ID, acme, nil)
		link(sv.ID, beta, nil)
		link(m.ID, beta, nil)
		mustRun[contact.MergedPeople](t, e, c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
		if got := mainOrganisation(t, e, c.ws, sv.ID); got != acme {
			t.Errorf("main organisation %s, want Acme %s", got, acme)
		}
	})
}

// R-3.3.8: a reference value naming the merged person, written by a command that has checked it but
// not yet committed while the merge runs, names the survivor afterwards: the check share-locks the
// person, so the merge waits for the writer and then rewrites its value.
func TestMergeWaitsForAReferenceBeingWritten(t *testing.T) {
	e := newMergeEnv(t)
	c := e.newCast(t)
	e.refField(t, c.owner, customfield.EntityPerson, nil, "referrer", customfield.TypePersonRef)
	sv, m, holder := e.newPerson(t, c.owner, "Survivor"), e.newPerson(t, c.owner, "Merged"), e.newPerson(t, c.owner, "Holder")

	checked, release, written := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		written <- e.store.WithTenant(context.Background(), c.ws, func(q *db.Queries, tx pgx.Tx) error {
			missing, err := contact.NewRefs(q, c.ws).Missing(context.Background(), customfield.RefPerson, []uuid.UUID{m.ID})
			if err != nil || len(missing) != 0 {
				close(checked)
				return err
			}
			_, err = tx.Exec(context.Background(), "UPDATE people SET custom = jsonb_build_object('referrer', $1::text) WHERE id = $2", m.ID, holder.ID)
			close(checked)
			<-release
			return err
		})
	}()
	<-checked
	merged := make(chan error, 1)
	go func() {
		_, err := e.run(c.owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
		merged <- err
	}()
	var mergeErr error
	select {
	case mergeErr = <-merged:
		t.Errorf("the merge did not wait for the writer (error %v)", mergeErr)
		close(release)
	case <-time.After(300 * time.Millisecond):
		close(release)
		mergeErr = <-merged
	}
	if err := <-written; err != nil {
		t.Fatalf("write the reference: %v", err)
	}
	if mergeErr != nil {
		t.Fatalf("merge: %v", mergeErr)
	}
	if got := string(e.person(t, c.owner, holder.ID).Custom["referrer"]); got != string(refValue(sv.ID)) {
		t.Errorf("the holder's referrer is %s, want the survivor %s", got, refValue(sv.ID))
	}
}
