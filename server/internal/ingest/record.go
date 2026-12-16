package ingest

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/pql"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// RecordCommand is the command each event of a signed batch runs as (permission ingest): it records the
// event for the key's product (docs/SPEC.md §3.10). It needs the permission ingest, which no role and
// no agent holds, so no REST command route exposes it: it runs from the ingest endpoint only, as the
// key's integration actor, whose scope is this command alone.
const RecordCommand = "ingest.record"

// RecordInput is the input of ingest.record: one event, for the product of the key that signed it.
type RecordInput struct {
	ProductID      uuid.UUID    `json:"productId"`
	BusinessLineID uuid.UUID    `json:"businessLineId" doc:"The product's business line"`
	Event          ProductEvent `json:"event"`
}

// BusinessLines is the product's line: the command layer refuses an actor without access to it.
func (in RecordInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return []uuid.UUID{in.BusinessLineID}
}

// Validate checks the event's rules (the endpoint decoded it with them already; a run from elsewhere
// is checked here).
func (in RecordInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return in.Event.Validate()
}

// RecordOutput is the answer of ingest.record: the person the event is about and the lead it went to.
type RecordOutput struct {
	PersonID uuid.UUID `json:"personId"`
	LeadID   uuid.UUID `json:"leadId"`
	SignalID uuid.UUID `json:"signalId"`
}

// MaxSignalsShown is how many of a lead's signals its query answers, newest first.
const MaxSignalsShown = 50

// leadTitleSeparator joins a new lead's person and product in its title.
const leadTitleSeparator = " · "

// Record records one product event (docs/SPEC.md R-3.10.6).
var Record = command.Define(command.Info{
	Name: RecordCommand, Permission: command.PermIngest,
	Summary: "Record a product's event",
	Description: "Finds the person by the product's user id, else by email, else creates them; the organisation the event names by its domain " +
		"(or, without one, among the person's by name), else creates it; gives both a relationship with the product's line (inbound when new; " +
		"subscribed makes it customer, cancelled former, never changing do_not_contact); records the signal; and attaches it to the person's lead " +
		"for the product, whatever its status, or opens one; then evaluates that lead with the product's PQL rules. An event id the product sent before is a duplicate and changes nothing.",
}, record)

// recording is what ingest.record has found or made so far, and the event's references.
type recording struct {
	line    uuid.UUID
	product db.GetRecordProductRow
	person  db.Person
	org     *uuid.UUID
	refs    []command.EntityRef
}

func record(ctx context.Context, tx command.Tx, actor *command.Actor, in RecordInput) (RecordOutput, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	ev := &in.Event
	if _, err := contact.ShareLine(ctx, tx, actor, in.BusinessLineID, pipeline.ErrBusinessLineNotFound); err != nil {
		return RecordOutput{}, nil, err //nolint:wrapcheck // the line's refusal, as it is
	}
	product, err := tx.Q.GetRecordProduct(ctx, db.GetRecordProductParams{WorkspaceID: actor.Workspace, ID: in.ProductID})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && product.BusinessLineID != in.BusinessLineID):
		return RecordOutput{}, nil, pipeline.ErrProductNotFound
	case err != nil:
		return RecordOutput{}, nil, fmt.Errorf("read the product: %w", err)
	}
	// No rule of the product changes until this event is recorded and its lead evaluated (pql.Share).
	err = pql.Share(ctx, tx, actor.Workspace, product.ID)
	if err != nil {
		return RecordOutput{}, nil, err //nolint:wrapcheck // pql says what failed
	}
	// The events of one product user take turns from here, so the duplicate check below sees an event
	// with the same id that another request recorded meanwhile.
	if err = tx.Q.LockProductUser(ctx, db.LockProductUserParams{WorkspaceID: actor.Workspace, ProductID: product.ID, ExternalUserID: ev.User.ExternalID}); err != nil {
		return RecordOutput{}, nil, fmt.Errorf("lock the product user: %w", err)
	}
	seen, err := tx.Q.SignalExists(ctx, db.SignalExistsParams{WorkspaceID: actor.Workspace, ProductID: product.ID, ExternalEventID: ev.ID})
	if err != nil {
		return RecordOutput{}, nil, fmt.Errorf("look for the event: %w", err)
	}
	if seen {
		return RecordOutput{}, nil, ErrDuplicateEvent
	}
	r := &recording{line: in.BusinessLineID, product: product}
	err = r.contacts(ctx, tx, actor, ev)
	if err != nil {
		return RecordOutput{}, nil, err
	}
	l, err := r.attachLead(ctx, tx, actor)
	if err != nil {
		return RecordOutput{}, nil, err
	}
	sig, err := r.insertSignal(ctx, tx, actor, ev, l.ID)
	if err != nil {
		return RecordOutput{}, nil, err
	}
	// The lead's PQL flag is what this evaluation says, whatever the lead's status (docs/SPEC.md R-3.10.9).
	if _, err = pql.EvaluateLead(ctx, tx, actor.Workspace, product.ID, l.ID, r.person.ID, pql.ResultOf(l.PqlRuleIds, l.PqlScore)); err != nil {
		return RecordOutput{}, nil, err //nolint:wrapcheck // pql says what failed
	}
	refs := append([]command.EntityRef{command.InLine("lead", l.ID, r.line), command.InLine("product", product.ID, r.line)}, r.refs...)
	return RecordOutput{PersonID: r.person.ID, LeadID: l.ID, SignalID: sig.ID}, command.DedupeRefs(refs), nil
}

// contacts finds or creates the event's person and organisation, and their relationships with the line.
func (r *recording) contacts(ctx context.Context, tx command.Tx, actor *command.Actor, ev *ProductEvent) error {
	if err := r.findPerson(ctx, tx, actor, ev); err != nil {
		return err
	}
	if err := r.findOrganisation(ctx, tx, actor, ev.Organisation); err != nil {
		return err
	}
	return r.relate(ctx, tx, actor, ev.Type)
}

// findPerson finds the event's person by the product's user id; else matches them by email or
// creates them (as person.create does) and records the product user.
func (r *recording) findPerson(ctx context.Context, tx command.Tx, actor *command.Actor, ev *ProductEvent) error {
	pu, err := tx.Q.GetProductUser(ctx, db.GetProductUserParams{WorkspaceID: actor.Workspace, ProductID: r.product.ID, ExternalUserID: ev.User.ExternalID})
	switch {
	case err == nil:
		return r.followPerson(ctx, tx, actor, &pu)
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("read the product user: %w", err)
	}
	made, refs, err := contact.MatchOrCreatePerson(ctx, tx, actor, contact.CreatePersonInput{Name: PersonName(ev.User), Emails: []string{ev.User.Email}}, contact.FromMachine())
	if err != nil {
		return fmt.Errorf("person: %w", err)
	}
	p, err := tx.Q.GetPerson(ctx, db.GetPersonParams{WorkspaceID: actor.Workspace, ID: made.ID})
	if err != nil {
		return fmt.Errorf("read the person: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("product user id: %w", err)
	}
	if _, err = tx.Q.CreateProductUser(ctx, db.CreateProductUserParams{
		WorkspaceID: actor.Workspace, ID: id, ProductID: r.product.ID, ExternalUserID: ev.User.ExternalID, PersonID: p.ID,
	}); err != nil {
		return fmt.Errorf("record the product user: %w", err)
	}
	r.person, r.refs = p, append(r.refs, refs...)
	return nil
}

// maxMergeHops bounds how many merges are followed from a product user's person to the survivor.
const maxMergeHops = 16

// followPerson is the product user's person: the survivor when they were merged away, and the product
// user moves to the survivor. A person deleted otherwise is refused (409 person_deleted), as
// person.create refuses one whose address it matches.
func (r *recording) followPerson(ctx context.Context, tx command.Tx, actor *command.Actor, pu *db.ProductUser) error {
	id := pu.PersonID
	for range maxMergeHops {
		p, err := tx.Q.GetPerson(ctx, db.GetPersonParams{WorkspaceID: actor.Workspace, ID: id})
		if err != nil {
			return fmt.Errorf("read the product user's person: %w", err)
		}
		switch {
		case p.DeletedAt == nil:
			if p.ID != pu.PersonID {
				if err := tx.Q.SetProductUserPerson(ctx, db.SetProductUserPersonParams{WorkspaceID: actor.Workspace, ID: pu.ID, PersonID: p.ID}); err != nil {
					return fmt.Errorf("move the product user to the merge's survivor: %w", err)
				}
			}
			r.person = p
			r.refs = append(r.refs, command.EntityRef{Type: "person", ID: p.ID})
			return nil
		case p.MergedInto == nil:
			return contact.ErrPersonDeleted.WithDetail("the person " + p.ID.String() + " this product user is is deleted; restore them")
		}
		id = *p.MergedInto
	}
	return fmt.Errorf("the product user's person %s: more than %d merges to follow", pu.PersonID, maxMergeHops)
}

// findOrganisation is the event's organisation, if it names one (docs/assumptions/inbound.md#a8): the
// one with its domain, else one of the person's with its name, else a new one (as
// organisation.create makes it); the person is linked to it when they are not.
func (r *recording) findOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, o *ProductOrganisation) error {
	if o == nil {
		return nil
	}
	name := strings.TrimSpace(o.Name)
	if o.Domain == "" {
		id, err := tx.Q.FindPersonOrganisationByName(ctx, db.FindPersonOrganisationByNameParams{WorkspaceID: actor.Workspace, PersonID: r.person.ID, Name: name})
		switch {
		case err == nil:
			r.org = &id
			r.refs = append(r.refs, command.EntityRef{Type: "organisation", ID: id})
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("look for the person's organisation: %w", err)
		}
	}
	in := contact.CreateOrganisationInput{Name: name, Country: o.Country}
	if o.Domain != "" {
		in.Domains = []string{o.Domain}
		if name == "" {
			in.Name = o.Domain
		}
	}
	org, refs, err := contact.MatchOrCreateOrganisation(ctx, tx, actor, in, contact.FromMachine())
	if err != nil {
		return fmt.Errorf("organisation: %w", err)
	}
	r.org = &org.ID
	r.refs = append(r.refs, refs...)
	return r.link(ctx, tx, actor)
}

// link links the person to the organisation unless they are: as their main one when they have none.
func (r *recording) link(ctx context.Context, tx command.Tx, actor *command.Actor) error {
	_, err := tx.Q.GetPersonOrganisation(ctx, db.GetPersonOrganisationParams{WorkspaceID: actor.Workspace, PersonID: r.person.ID, OrganisationID: *r.org})
	switch {
	case err == nil:
		return nil
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("read the link to the organisation: %w", err)
	}
	if _, err = tx.Q.LockPerson(ctx, db.LockPersonParams{WorkspaceID: actor.Workspace, ID: r.person.ID}); err != nil {
		return fmt.Errorf("lock the person: %w", err)
	}
	n, err := tx.Q.CountPersonOrganisations(ctx, db.CountPersonOrganisationsParams{WorkspaceID: actor.Workspace, PersonID: r.person.ID})
	if err != nil {
		return fmt.Errorf("count the person's organisations: %w", err)
	}
	if _, err = tx.Q.UpsertPersonOrganisation(ctx, db.UpsertPersonOrganisationParams{
		WorkspaceID: actor.Workspace, PersonID: r.person.ID, OrganisationID: *r.org, IsPrimary: n == 0,
	}); err != nil {
		return fmt.Errorf("link the organisation: %w", err)
	}
	r.refs = append(r.refs, command.EntityRef{Type: "person", ID: r.person.ID}, command.EntityRef{Type: "organisation", ID: *r.org})
	return nil
}

// relate gives the person and the organisation each the relationship with the product's line that
// RelationshipAfter says (capture.Relate: no owner, an existing one changed under its lock).
func (r *recording) relate(ctx context.Context, tx command.Tx, actor *command.Actor, eventType string) error {
	next := func(st capture.Standing) (contact.Status, contact.Basis, bool) {
		return RelationshipAfter(eventType, st)
	}
	subs := []capture.Subject{{PersonID: &r.person.ID, Next: next}}
	if r.org != nil {
		subs = append(subs, capture.Subject{OrganisationID: r.org, Next: next})
	}
	refs, err := capture.Relate(ctx, tx, actor, r.line, nil, subs)
	if err != nil {
		return fmt.Errorf("relate: %w", err)
	}
	r.refs = append(r.refs, refs...)
	return nil
}

// attachLead is the person's lead in use for the product, whatever its status
// (docs/assumptions/inbound.md#a7), given the event's organisation when it has none; else a new lead.
func (r *recording) attachLead(ctx context.Context, tx command.Tx, actor *command.Actor) (db.Lead, error) {
	person := r.person.ID
	product := r.product.ID
	l, err := tx.Q.FindProductLead(ctx, db.FindProductLeadParams{WorkspaceID: actor.Workspace, PersonID: &person, ProductID: &product})
	switch {
	case err == nil:
		if l.OrganisationID != nil || r.org == nil {
			return l, nil
		}
		l, err = tx.Q.SetLeadOrganisation(ctx, db.SetLeadOrganisationParams{WorkspaceID: actor.Workspace, ID: l.ID, OrganisationID: r.org})
		if err != nil {
			return db.Lead{}, fmt.Errorf("give the lead its organisation: %w", err)
		}
		return l, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return db.Lead{}, fmt.Errorf("look up the product's lead: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return db.Lead{}, fmt.Errorf("lead id: %w", err)
	}
	kind, by := contact.Creator(actor)
	l, err = tx.Q.CreateIngestLead(ctx, db.CreateIngestLeadParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: r.line, Title: LeadTitle(r.person.Name, r.product.Name),
		PersonID: &person, OrganisationID: r.org, ProductID: &product, CreatedByKind: kind, CreatedByID: by,
	})
	if err != nil {
		return db.Lead{}, fmt.Errorf("open the product's lead: %w", err)
	}
	return l, nil
}

// insertSignal records the event. Another request recording the same event id at the same moment
// (for another product user) makes it a duplicate.
func (r *recording) insertSignal(ctx context.Context, tx command.Tx, actor *command.Actor, ev *ProductEvent, leadID uuid.UUID) (db.Signal, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return db.Signal{}, fmt.Errorf("signal id: %w", err)
	}
	props := []byte(ev.Properties)
	if len(props) == 0 {
		props = []byte("{}")
	}
	sig, err := tx.Q.InsertSignal(ctx, db.InsertSignalParams{
		WorkspaceID: actor.Workspace, ID: id, ProductID: r.product.ID, PersonID: r.person.ID, LeadID: leadID, Type: ev.Type,
		ExternalEventID: ev.ID, Properties: props, OccurredAt: ev.OccurredAt, IngestKeyID: actor.ID,
	})
	switch {
	case store.UniqueViolation(err, "signals_workspace_id_product_id_external_event_id_key"):
		return db.Signal{}, ErrDuplicateEvent
	case store.ForeignKeyViolation(err, "signals_workspace_id_ingest_key_id_fkey"):
		return db.Signal{}, command.ErrForbidden // the integration is no ingest key of this workspace
	case store.CheckViolation(err, "signals_properties_check") || store.InvalidValue(err):
		// Validate refuses what jsonb cannot store; should it miss a case, the client's input is still
		// refused as such, not answered as a failure of the server (E9).
		return db.Signal{}, command.Invalid(command.CodeInvalidInput, "properties: not storable as a JSON object of at most 16 KiB")
	case err != nil:
		return db.Signal{}, fmt.Errorf("record the signal: %w", err)
	}
	return sig, nil
}

// PersonName is the name a new person gets from a product's user: their name, else their email
// address, cut to contact's longest name.
func PersonName(u ProductUser) string {
	if n := strings.TrimSpace(u.Name); n != "" {
		return cut(n, maxPersonName)
	}
	return cut(u.Email, maxPersonName)
}

// maxPersonName is the longest name of a person, in characters (person.create's).
const maxPersonName = 200

// LeadTitle is the title of a lead ingest opens: the person's name and the product's, within the
// longest title a lead has (lead.MaxTitle), the person's name cut to make room.
func LeadTitle(person, product string) string {
	person, product = strings.TrimSpace(person), strings.TrimSpace(product)
	switch {
	case product == "":
		return cut(person, lead.MaxTitle)
	case person == "":
		return cut(product, lead.MaxTitle)
	}
	room := lead.MaxTitle - utf8.RuneCountInString(leadTitleSeparator) - utf8.RuneCountInString(product)
	if room < 1 {
		return cut(product, lead.MaxTitle)
	}
	return cut(person, room) + leadTitleSeparator + product
}

// cut is s cut to at most n characters, without surrounding spaces.
func cut(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

// statusOf is the relationship status an event type moves the relationship to: subscribed makes a
// customer, cancelled a former one (docs/assumptions/inbound.md#a9); "" for the other types.
func statusOf(eventType string) contact.Status {
	switch eventType {
	case TypeSubscribed:
		return contact.StatusCustomer
	case TypeCancelled:
		return contact.StatusFormer
	}
	return ""
}

// RelationshipAfter is the status and contact basis an event of the type gives a relationship with the
// product's line, and whether that changes it (docs/SPEC.md R-3.10.6). A new one is a prospect, or
// what statusOf says, with the basis inbound (docs/assumptions/inbound.md#a5). An existing one whose
// status is do_not_contact never changes; otherwise its basis is raised from cold to inbound, never
// weakened (capture.MergeBasis without consent), and its status becomes what statusOf says, if
// anything.
func RelationshipAfter(eventType string, s capture.Standing) (status contact.Status, basis contact.Basis, changed bool) {
	to := statusOf(eventType)
	if !s.Exists {
		if to == "" {
			to = contact.StatusProspect
		}
		return to, contact.BasisInbound, true
	}
	if s.Status == contact.StatusDoNotContact {
		return s.Status, s.Basis, false
	}
	basis, changed = capture.MergeBasis(s, false, false)
	status = s.Status
	if to != "" && to != s.Status {
		status, changed = to, true
	}
	return status, basis, changed
}
