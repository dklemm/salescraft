package ingest_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// keyActor is the integration actor of the key, as the endpoint runs ingest.record.
func keyActor(tn tenant, key uuid.UUID) *command.Actor {
	return &command.Actor{
		Kind: command.ActorIntegration, ID: key, Workspace: tn.ws,
		Lines: command.OnlyLines(tn.line), Scope: []string{ingest.RecordCommand},
	}
}

// productEvent is an event of the user, with no organisation and no properties.
func productEvent(id, typ, externalID, email string) ingest.ProductEvent {
	return ingest.ProductEvent{
		ID: id, Type: typ, OccurredAt: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC),
		User: ingest.ProductUser{ExternalID: externalID, Email: email},
	}
}

// recordEvent runs ingest.record for the tenant's product as the key.
func (e *env) recordEvent(tn tenant, key uuid.UUID, ev *ingest.ProductEvent) (ingest.RecordOutput, error) {
	res, err := e.run(keyActor(tn, key), ingest.RecordCommand, ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: *ev})
	if err != nil {
		return ingest.RecordOutput{}, err
	}
	out, _ := res.Output.(ingest.RecordOutput)
	return out, nil
}

func (e *env) mustRecord(t *testing.T, tn tenant, key uuid.UUID, ev *ingest.ProductEvent) ingest.RecordOutput {
	t.Helper()
	out, err := e.recordEvent(tn, key, ev)
	if err != nil {
		t.Fatalf("ingest.record %s: %v", ev.ID, err)
	}
	return out
}

// scan runs one row of SQL in the workspace and scans it into dest.
func (e *env) scan(t *testing.T, ws uuid.UUID, sql string, args []any, dest ...any) {
	t.Helper()
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), sql, args...).Scan(dest...)
	})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *env) count(t *testing.T, ws uuid.UUID, sql string, args ...any) int {
	t.Helper()
	var n int
	e.scan(t, ws, sql, args, &n)
	return n
}

// leadRow reads the lead.
func (e *env) leadRow(t *testing.T, ws, id uuid.UUID) db.Lead {
	t.Helper()
	var l db.Lead
	err := e.store.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
		var err error
		l, err = q.GetLead(t.Context(), db.GetLeadParams{WorkspaceID: ws, ID: id})
		return err
	})
	if err != nil {
		t.Fatalf("read the lead: %v", err)
	}
	return l
}

// relationshipOf reads the status and basis of the person's (or organisation's) relationship in use
// with the line.
func (e *env) relationshipOf(t *testing.T, tn tenant, column string, id uuid.UUID) (status, basis string) {
	t.Helper()
	e.scan(t, tn.ws, "SELECT status, contact_basis FROM relationships WHERE business_line_id = $1 AND "+column+" = $2 AND deleted_at IS NULL",
		[]any{tn.line, id}, &status, &basis)
	return status, basis
}

// docs/SPEC.md R-3.10.6, end to end through the endpoint: a signed event of a new user creates the
// person (named, with the address), the organisation (by its domain, the person's main one), their
// relationships with the product's line (prospect, inbound), the product user, a new lead of the
// product (source ingest, titled by the person and the product, created by the key) and the signal,
// in one event of ingest.record; the lead's signals answer it.
func TestRecordCreatesEverything(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)

	resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("evt_1")))
	results := resultsOf(t, resp)
	if resp.status != http.StatusOK || len(results) != 1 || results[0]["status"] != ingest.StatusCreated {
		t.Fatalf("status %d: %s", resp.status, resp.raw)
	}
	personID, perr := uuid.Parse(fmt.Sprint(results[0]["personId"]))
	leadID, lerr := uuid.Parse(fmt.Sprint(results[0]["leadId"]))
	if perr != nil || lerr != nil {
		t.Fatalf("result %v", results[0])
	}

	var name, email string
	e.scan(t, tn.ws, "SELECT p.name, pe.email FROM people p JOIN person_emails pe ON pe.person_id = p.id WHERE p.id = $1", []any{personID}, &name, &email)
	if name != "Ada" || email != "ada@example.com" {
		t.Errorf("person %q <%s>", name, email)
	}
	var orgID uuid.UUID
	var orgName, country string
	var primary bool
	e.scan(t, tn.ws, `SELECT o.id, o.name, o.country, po.is_primary FROM organisations o
		JOIN organisation_domains d ON d.organisation_id = o.id
		JOIN person_organisations po ON po.organisation_id = o.id AND po.person_id = $1
		WHERE d.domain = 'example.com'`, []any{personID}, &orgID, &orgName, &country, &primary)
	if orgName != "Example" || country != "CH" || !primary {
		t.Errorf("organisation %q %q, main %v", orgName, country, primary)
	}
	for column, id := range map[string]uuid.UUID{"person_id": personID, "organisation_id": orgID} {
		if status, basis := e.relationshipOf(t, tn, column, id); status != "prospect" || basis != "inbound" {
			t.Errorf("%s relationship %s / %s, want prospect / inbound", column, status, basis)
		}
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM product_users WHERE product_id = $1 AND external_user_id = 'u_1' AND person_id = $2", tn.product, personID); n != 1 {
		t.Errorf("%d product users", n)
	}

	l := e.leadRow(t, tn.ws, leadID)
	if l.Source != "ingest" || l.Status != "new" || l.Title != "Ada · App" || *l.ProductID != tn.product || *l.PersonID != personID ||
		*l.OrganisationID != orgID || l.BusinessLineID != tn.line || l.CreatedByKind != "integration" || *l.CreatedByID != k.ID || l.OwnerID != nil {
		t.Errorf("lead %+v", l)
	}

	var typ, eventID string
	var props []byte
	var keyID, signalLead uuid.UUID
	e.scan(t, tn.ws, "SELECT type, external_event_id, properties, ingest_key_id, lead_id FROM signals WHERE person_id = $1", []any{personID},
		&typ, &eventID, &props, &keyID, &signalLead)
	var p map[string]any
	if err := json.Unmarshal(props, &p); err != nil || typ != "signup" || eventID != "evt_1" || keyID != k.ID || signalLead != leadID || p["plan"] != "pro" || p["seats"] != 3.0 {
		t.Errorf("signal %s %s %s key %s lead %s (%v)", typ, eventID, props, keyID, signalLead, err)
	}

	// One event of ingest.record, as the key, naming the lead in its line, the person and the organisation.
	var entities []byte
	e.scan(t, tn.ws, "SELECT entities FROM events WHERE command = 'ingest.record' AND actor_kind = 'integration' AND actor_id = $1", []any{k.ID}, &entities)
	for _, want := range []string{leadID.String(), personID.String(), orgID.String(), tn.product.String()} {
		if !strings.Contains(string(entities), want) {
			t.Errorf("the event's entities %s do not name %s", entities, want)
		}
	}

	signals, err := ingest.NewReader(e.store).Signals(t.Context(), tn.owner, leadID)
	if err != nil || len(signals) != 1 || signals[0].EventID != "evt_1" || signals[0].Type != "signup" || signals[0].PersonID != personID ||
		!strings.Contains(string(signals[0].Properties), `"seats": 3`) {
		t.Errorf("signals %+v, %v", signals, err)
	}
}

// The product's user id finds the person again, even after their email address changed: a later event
// goes to the same person and lead, and creates no one (docs/proposals/inbound.md §3).
func TestRecordFindsTheProductUser(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	first := productEvent("e1", "signup", "u_42", "grace@example.com")
	a := e.mustRecord(t, tn, k.ID, &first)
	moved := productEvent("e2", "activated", "u_42", "grace@navy.example")
	b := e.mustRecord(t, tn, k.ID, &moved)
	if a.PersonID != b.PersonID || a.LeadID != b.LeadID || a.SignalID == b.SignalID {
		t.Errorf("first %+v, second %+v", a, b)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM people"); n != 1 {
		t.Errorf("%d people, want 1", n)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals WHERE lead_id = $1", a.LeadID); n != 2 {
		t.Errorf("%d signals on the lead", n)
	}
	// The person keeps their name and address: an event changes neither.
	if n := e.count(t, tn.ws, "SELECT count(*) FROM person_emails WHERE person_id = $1 AND email = 'grace@example.com'", a.PersonID); n != 1 {
		t.Error("the person's address changed")
	}
}

// A new product user whose address a person has is that person (crm-core's match), and becomes the
// product user; an event names no organisation, so none is created.
func TestRecordMatchesThePersonByEmail(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	known := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Ada Lovelace", Emails: []string{"Ada@Example.com"}})
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	ev.User.Name = "Someone Else"
	out := e.mustRecord(t, tn, k.ID, &ev)
	if out.PersonID != known.ID {
		t.Fatalf("person %s, want %s", out.PersonID, known.ID)
	}
	if l := e.leadRow(t, tn.ws, out.LeadID); l.Title != "Ada Lovelace · App" || l.OrganisationID != nil {
		t.Errorf("lead %q, organisation %v", l.Title, l.OrganisationID)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM organisations"); n != 0 {
		t.Errorf("%d organisations", n)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM product_users WHERE person_id = $1", known.ID); n != 1 {
		t.Errorf("%d product users", n)
	}
}

// docs/assumptions/inbound.md#a7: one lead per person and product, whatever its status: a later
// event goes to the disqualified lead; a deleted lead is not in use, so the next event opens a new
// one; another product of the line has a lead of its own.
func TestOneLeadPerPersonAndProduct(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	first := e.mustRecord(t, tn, k.ID, &ev)

	version := e.leadRow(t, tn.ws, first.LeadID).Version
	if _, err := e.run(tn.owner, "lead.disqualify", lead.DisqualifyInput{LeadID: first.LeadID, Reason: lead.ReasonNoBudget}, command.Options{ExpectedVersion: &version}); err != nil {
		t.Fatal(err)
	}
	ev = productEvent("e2", "usage", "u_1", "ada@example.com")
	if again := e.mustRecord(t, tn, k.ID, &ev); again.LeadID != first.LeadID {
		t.Errorf("an event after disqualification opened lead %s, want %s", again.LeadID, first.LeadID)
	}
	if l := e.leadRow(t, tn.ws, first.LeadID); l.Status != "disqualified" {
		t.Errorf("the lead's status became %s", l.Status)
	}

	version = e.leadRow(t, tn.ws, first.LeadID).Version
	if _, err := e.run(tn.owner, "lead.delete", lead.LeadTarget{LeadID: first.LeadID}, command.Options{ExpectedVersion: &version}); err != nil {
		t.Fatal(err)
	}
	ev = productEvent("e3", "usage", "u_1", "ada@example.com")
	fresh := e.mustRecord(t, tn, k.ID, &ev)
	if fresh.LeadID == first.LeadID || fresh.PersonID != first.PersonID {
		t.Errorf("after deleting the lead: %+v", fresh)
	}

	other := mustRun[pipeline.Product](t, e, tn.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: tn.line, Name: "Other"}).ID
	otherKey := mustRun[ingest.CreatedSigningKey](t, e, tn.owner, "ingest_key.create", ingest.CreateKeyInput{ProductID: other, Name: "K"})
	tn2 := tn
	tn2.product = other
	ev = productEvent("e1", "signup", "u_1", "ada@example.com") // ids are per product
	second := e.mustRecord(t, tn2, otherKey.ID, &ev)
	if second.LeadID == fresh.LeadID || second.PersonID != first.PersonID {
		t.Errorf("another product: %+v", second)
	}
	if l := e.leadRow(t, tn.ws, second.LeadID); l.Title != "ada@example.com · Other" {
		t.Errorf("title %q", l.Title)
	}
}

// docs/assumptions/inbound.md#a9, #a5: subscribed makes the person's and the organisation's
// relationship customer, cancelled former; a cold basis is raised to inbound, a consent one kept; a
// relationship whose status is do_not_contact never changes.
func TestRecordMovesTheRelationship(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	withOrg := func(ev ingest.ProductEvent) *ingest.ProductEvent {
		ev.Organisation = &ingest.ProductOrganisation{Name: "Analytical", Domain: "analytical.example"}
		return &ev
	}
	out := e.mustRecord(t, tn, k.ID, withOrg(productEvent("e1", "subscribed", "u_1", "ada@example.com")))
	var org uuid.UUID
	e.scan(t, tn.ws, "SELECT organisation_id FROM leads WHERE id = $1", []any{out.LeadID}, &org)
	for column, id := range map[string]uuid.UUID{"person_id": out.PersonID, "organisation_id": org} {
		if status, basis := e.relationshipOf(t, tn, column, id); status != "customer" || basis != "inbound" {
			t.Errorf("after subscribed, %s: %s / %s", column, status, basis)
		}
	}
	e.mustRecord(t, tn, k.ID, withOrg(productEvent("e2", "cancelled", "u_1", "ada@example.com")))
	for column, id := range map[string]uuid.UUID{"person_id": out.PersonID, "organisation_id": org} {
		if status, _ := e.relationshipOf(t, tn, column, id); status != "former" {
			t.Errorf("after cancelled, %s: %s", column, status)
		}
	}

	// A person a member added cold: raised to inbound, status kept.
	cold := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Cold", Emails: []string{"cold@example.com"}})
	mustRun[contact.Relationship](t, e, tn.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: tn.line, PersonID: &cold.ID, Status: contact.StatusActive})
	ev := productEvent("e3", "usage", "u_cold", "cold@example.com")
	e.mustRecord(t, tn, k.ID, &ev)
	if status, basis := e.relationshipOf(t, tn, "person_id", cold.ID); status != "active" || basis != "inbound" {
		t.Errorf("cold person after usage: %s / %s", status, basis)
	}

	// do_not_contact: untouched by subscribed.
	dnc := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "No", Emails: []string{"no@example.com"}})
	mustRun[contact.Relationship](t, e, tn.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: tn.line, PersonID: &dnc.ID, Status: contact.StatusDoNotContact, ContactBasis: contact.BasisConsent,
	})
	ev = productEvent("e4", "subscribed", "u_no", "no@example.com")
	e.mustRecord(t, tn, k.ID, &ev)
	if status, basis := e.relationshipOf(t, tn, "person_id", dnc.ID); status != "do_not_contact" || basis != "consent" {
		t.Errorf("do_not_contact person after subscribed: %s / %s", status, basis)
	}
}

// docs/assumptions/inbound.md#a8: the organisation comes from the event only: without a domain, by name
// among the person's own organisations, else created once; a lead without an organisation gets the one
// a later event names.
func TestRecordOrganisationByName(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	first := e.mustRecord(t, tn, k.ID, &ev)
	if l := e.leadRow(t, tn.ws, first.LeadID); l.OrganisationID != nil {
		t.Fatalf("a lead without an organisation in the event has %v", l.OrganisationID)
	}
	for _, id := range []string{"e2", "e3"} {
		ev = productEvent(id, "usage", "u_1", "ada@example.com")
		ev.Organisation = &ingest.ProductOrganisation{Name: "Engines Ltd"}
		e.mustRecord(t, tn, k.ID, &ev)
	}
	var org uuid.UUID
	e.scan(t, tn.ws, "SELECT id FROM organisations WHERE lower(name) = 'engines ltd'", nil, &org)
	if n := e.count(t, tn.ws, "SELECT count(*) FROM organisations"); n != 1 {
		t.Errorf("%d organisations, want the one", n)
	}
	l := e.leadRow(t, tn.ws, first.LeadID)
	if l.OrganisationID == nil || *l.OrganisationID != org || l.Version != 2 {
		t.Errorf("lead's organisation %v (version %d), want %s", l.OrganisationID, l.Version, org)
	}
	// The same name in another case is the same organisation; another name is another one.
	ev = productEvent("e4", "usage", "u_1", "ada@example.com")
	ev.Organisation = &ingest.ProductOrganisation{Name: "ENGINES LTD"}
	e.mustRecord(t, tn, k.ID, &ev)
	ev = productEvent("e5", "usage", "u_1", "ada@example.com")
	ev.Organisation = &ingest.ProductOrganisation{Name: "Other Co"}
	e.mustRecord(t, tn, k.ID, &ev)
	if n := e.count(t, tn.ws, "SELECT count(*) FROM organisations"); n != 2 {
		t.Errorf("%d organisations, want 2", n)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM person_organisations WHERE person_id = $1 AND is_primary", first.PersonID); n != 1 {
		t.Errorf("%d main organisations", n)
	}
	if l := e.leadRow(t, tn.ws, first.LeadID); *l.OrganisationID != org {
		t.Error("a later organisation replaced the lead's")
	}
}

// A product user whose person was merged away is the survivor, and moves to them; one whose person was
// deleted is refused (409 person_deleted), recording nothing.
func TestRecordFollowsMergesAndRefusesDeletedPeople(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	first := e.mustRecord(t, tn, k.ID, &ev)
	survivor := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Ada L.", Emails: []string{"lovelace@example.com"}})
	if _, err := e.run(tn.owner, "person.merge", contact.MergePeopleInput{SurvivorID: survivor.ID, MergedID: first.PersonID}); err != nil {
		t.Fatal(err)
	}
	ev = productEvent("e2", "usage", "u_1", "ada@example.com")
	after := e.mustRecord(t, tn, k.ID, &ev)
	if after.PersonID != survivor.ID {
		t.Errorf("person %s, want the survivor %s", after.PersonID, survivor.ID)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM product_users WHERE external_user_id = 'u_1' AND person_id = $1", survivor.ID); n != 1 {
		t.Error("the product user did not move to the survivor")
	}
	// The merge moved the merged person's signal to the survivor (assumed 2026-12-15, not confirmed;
	// docs/assumptions/inbound.md#a95).
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals WHERE external_event_id = 'e1' AND person_id = $1", survivor.ID); n != 1 {
		t.Error("the merged person's signal did not move to the survivor")
	}

	if _, err := e.run(tn.owner, "person.delete", contact.PersonInput{PersonID: survivor.ID}); err != nil {
		t.Fatal(err)
	}
	before := e.count(t, tn.ws, "SELECT count(*) FROM signals")
	ev = productEvent("e3", "usage", "u_1", "ada@example.com")
	_, err := e.recordEvent(tn, k.ID, &ev)
	wantCode(t, err, "person_deleted")
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals"); n != before {
		t.Errorf("a refused event recorded a signal")
	}
}

// ingest.record runs only for the ingest permission: no role and no agent holds it, and a capture
// token's scope does not include it; the key's product must be of the line the input names.
func TestRecordRefusals(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	in := ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: ev}
	if _, err := e.run(tn.owner, ingest.RecordCommand, in); err == nil {
		t.Error("an owner recorded a product event")
	}
	token := keyActor(tn, k.ID)
	token.Scope = []string{capture.SubmitCommand}
	if _, err := e.run(token, ingest.RecordCommand, in); err == nil {
		t.Error("an integration without ingest.record in its scope recorded an event")
	}
	other := mustRun[workspace.BusinessLine](t, e, tn.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Other"}).ID
	otherTenant := tn
	otherTenant.line = other
	_, err := e.recordEvent(otherTenant, k.ID, &ev)
	wantCode(t, err, "product_not_found")
	// An integration that is no ingest key of the workspace records nothing.
	_, err = e.recordEvent(tn, uuid.Must(uuid.NewV7()), &ev)
	wantCode(t, err, "forbidden")
	bad := ev
	bad.User.Email = "not an address"
	_, err = e.recordEvent(tn, k.ID, &bad)
	wantCode(t, err, command.CodeInvalidInput)
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals"); n != 0 {
		t.Errorf("%d signals after refusals", n)
	}
}

// docs/SPEC.md R-3.10.7: a lead's signals are read as the lead is, by those who may see its line
// (R-2.6); another line's lead, or none, is 404 lead_not_found.
func TestSignalsFollowLineAccess(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	out := e.mustRecord(t, tn, k.ID, &ev)
	reader := ingest.NewReader(e.store)
	other := mustRun[workspace.BusinessLine](t, e, tn.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Other"}).ID
	member := &command.Actor{Kind: command.ActorUser, ID: uuid.Must(uuid.NewV7()), Workspace: tn.ws, Role: command.RoleMember, Lines: command.OnlyLines(other)}
	_, err := reader.Signals(t.Context(), member, out.LeadID)
	wantCode(t, err, "lead_not_found")
	_, err = reader.Signals(t.Context(), tn.owner, uuid.Must(uuid.NewV7()))
	wantCode(t, err, "lead_not_found")
	if s, err := reader.Signals(t.Context(), tn.owner, out.LeadID); err != nil || len(s) != 1 {
		t.Errorf("owner: %v, %v", s, err)
	}
}

// The relationship rule (docs/SPEC.md R-3.10.6) as a property: a new relationship is inbound, a
// prospect unless the event says customer or former; an existing one whose status is do_not_contact
// never changes; no basis is ever weakened, and only cold changes (to inbound); the status changes
// only for subscribed and cancelled.
func TestRelationshipAfterProperties(t *testing.T) {
	types := []string{"signup", "activated", "usage", "trial_started", "trial_ending", "subscribed", "cancelled", "custom.thing"}
	bases := []contact.Basis{contact.BasisCold, contact.BasisInbound, contact.BasisConsent, contact.BasisReferral, contact.BasisExistingCustomer}
	rapid.Check(t, func(t *rapid.T) {
		typ := rapid.SampledFrom(types).Draw(t, "type")
		s := capture.Standing{
			Exists: rapid.Bool().Draw(t, "exists"),
			Basis:  rapid.SampledFrom(bases).Draw(t, "basis"),
			Status: rapid.SampledFrom(contact.Statuses).Draw(t, "status"),
		}
		status, basis, changed := ingest.RelationshipAfter(typ, s)
		want := map[string]contact.Status{"subscribed": contact.StatusCustomer, "cancelled": contact.StatusFormer}[typ]
		if !s.Exists {
			if want == "" {
				want = contact.StatusProspect
			}
			if status != want || basis != contact.BasisInbound || !changed {
				t.Fatalf("new: %s / %s / %v", status, basis, changed)
			}
			return
		}
		if s.Status == contact.StatusDoNotContact {
			if status != s.Status || basis != s.Basis || changed {
				t.Fatalf("do_not_contact changed: %s / %s / %v", status, basis, changed)
			}
			return
		}
		wantBasis := s.Basis
		if s.Basis == contact.BasisCold {
			wantBasis = contact.BasisInbound
		}
		if want == "" {
			want = s.Status
		}
		if basis != wantBasis || status != want || changed != (basis != s.Basis || status != s.Status) {
			t.Fatalf("%+v after %s: %s / %s / %v", s, typ, status, basis, changed)
		}
	})
}

// A new lead's title fits a lead (1–200 characters, no surrounding spaces), ends with the product's
// name when that leaves room for the person's, and starts with the person's name when it fits whole.
func TestLeadTitleProperties(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		person := rapid.StringMatching(`[ A-Za-zÄéß]{0,250}`).Draw(t, "person")
		product := rapid.StringMatching(`[A-Za-z][ A-Za-z0-9]{0,199}`).Draw(t, "product")
		title := ingest.LeadTitle(person, product)
		n := utf8.RuneCountInString(title)
		if n < 1 || n > lead.MaxTitle || strings.TrimSpace(title) != title {
			t.Fatalf("title %q (%d characters)", title, n)
		}
		p, prod := strings.TrimSpace(person), strings.TrimSpace(product)
		if !strings.HasSuffix(title, prod) {
			t.Fatalf("title %q does not end with the product %q", title, prod)
		}
		if p != "" && utf8.RuneCountInString(p)+3+utf8.RuneCountInString(prod) <= lead.MaxTitle && title != p+" · "+prod {
			t.Fatalf("title %q, want %q", title, p+" · "+prod)
		}
	})
	if got := ingest.LeadTitle("Ada", ""); got != "Ada" {
		t.Errorf("without a product: %q", got)
	}
}

// A new person's name is the user's name, else their address, within a person's 200 characters.
func TestPersonName(t *testing.T) {
	for _, tt := range []struct {
		user ingest.ProductUser
		want string
	}{
		{ingest.ProductUser{Name: "  Ada  ", Email: "ada@example.com"}, "Ada"},
		{ingest.ProductUser{Email: "ada@example.com"}, "ada@example.com"},
		{ingest.ProductUser{Name: "   ", Email: "ada@example.com"}, "ada@example.com"},
		{ingest.ProductUser{Email: strings.Repeat("a", 240) + "@example.com"}, strings.Repeat("a", 200)},
	} {
		if got := ingest.PersonName(tt.user); got != tt.want {
			t.Errorf("PersonName(%+v) = %q, want %q", tt.user, got, tt.want)
		}
	}
}

// Properties jsonb cannot store are the client's invalid input, not a failure of the server (review
// finding server-store#1, docs/SPEC.md R-3.10.4, E9): exponents that written out in full break the
// column's size bound, \u0000, an unpaired surrogate. Each is refused on its own, with no error
// logged, and the next event of the batch is recorded.
func TestUnstorablePropertiesAreInvalid(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	for i, props := range []string{
		`{"a":[` + strings.TrimSuffix(strings.Repeat("1e1000,", 40), ",") + `]}`,
		`{"a":"x\u0000y"}`,
		`{"\u0000":1}`,
		`{"a":"\ud800"}`,
	} {
		bad := strings.Replace(validEvent, `"properties":{"plan":"pro","seats":3}`, `"properties":`+props, 1)
		bad = strings.Replace(bad, `"id":"evt_1"`, fmt.Sprintf(`"id":"bad_%d"`, i), 1)
		good := string(batch(fmt.Sprintf("good_%d", i)))
		body := []byte(`{"events":[` + bad + `,` + good[len(`{"events":[`):len(good)-2] + `]}`)
		resp := e.send(t, e.signed(tn, k.ID, k.Secret, body))
		results := resultsOf(t, resp)
		if resp.status != http.StatusOK || len(results) != 2 {
			t.Fatalf("%s: status %d: %s", props, resp.status, resp.raw)
		}
		problem, _ := results[0]["problem"].(map[string]any)
		if results[0]["status"] != ingest.StatusInvalid || problem["code"] != command.CodeInvalidInput ||
			!strings.Contains(fmt.Sprint(problem["detail"]), "properties") {
			t.Errorf("%s: result %v, want invalid_input naming properties", props, results[0])
		}
		if results[1]["status"] != ingest.StatusCreated {
			t.Errorf("%s: the next event %v, want created", props, results[1])
		}
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals WHERE external_event_id LIKE 'bad_%'"); n != 0 {
		t.Errorf("%d unstorable events recorded", n)
	}
}

// docs/SPEC.md R-3.10.7 (review findings server-store#3, server-core#2): a lead's signals are the
// MaxSignalsShown newest by occurredAt, not by arrival, ties broken by the newer signal id.
func TestSignalsAreTheNewestByOccurredAt(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	type sent struct {
		id uuid.UUID
		at time.Time
	}
	base := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	n := ingest.MaxSignalsShown + 2
	var all []sent
	var leadID uuid.UUID
	for i := range n {
		minute := (i * 37) % n // out of arrival order
		if i >= n-2 {
			minute = n // the last two share the newest time
		}
		ev := productEvent(fmt.Sprintf("e%d", i), "usage", "u_1", "ada@example.com")
		ev.OccurredAt = base.Add(time.Duration(minute) * time.Minute)
		out := e.mustRecord(t, tn, k.ID, &ev)
		leadID = out.LeadID
		all = append(all, sent{id: out.SignalID, at: ev.OccurredAt})
	}
	slices.SortFunc(all, func(a, b sent) int {
		if c := b.at.Compare(a.at); c != 0 {
			return c
		}
		return bytes.Compare(b.id[:], a.id[:])
	})
	got, err := ingest.NewReader(e.store).Signals(t.Context(), tn.owner, leadID)
	if err != nil || len(got) != ingest.MaxSignalsShown {
		t.Fatalf("%d signals, %v; want %d", len(got), err, ingest.MaxSignalsShown)
	}
	for i, s := range got {
		if s.ID != all[i].id || !s.OccurredAt.Equal(all[i].at) {
			t.Fatalf("signal %d is %s at %s, want %s at %s", i, s.ID, s.OccurredAt, all[i].id, all[i].at)
		}
	}
}

// docs/SPEC.md R-3.10.6 on the real command (review finding server-inbound#3): an archived product
// still records (docs/assumptions/inbound.md#a25); an archived line is 409 business_line_archived and
// records nothing.
func TestRecordArchivedProductAndLine(t *testing.T) {
	e := newRecordEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	if _, err := e.run(tn.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: tn.product}); err != nil {
		t.Fatal(err)
	}
	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	e.mustRecord(t, tn, k.ID, &ev)
	if _, err := e.run(tn.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: tn.line}); err != nil {
		t.Fatal(err)
	}
	ev = productEvent("e2", "usage", "u_1", "ada@example.com")
	_, err := e.recordEvent(tn, k.ID, &ev)
	wantCode(t, err, "business_line_archived")
	if n := e.count(t, tn.ws, "SELECT count(*) FROM signals"); n != 1 {
		t.Errorf("%d signals, want the one recorded before the line was archived", n)
	}
}
