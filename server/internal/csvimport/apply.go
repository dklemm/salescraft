package csvimport

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// applier applies row plans in the command's transaction, in the rows' order. New people and
// organisations are created through crm-core's in-transaction entry points (contact.MatchOrCreate*),
// with the same rules as person.create and organisation.create; their relationships through
// contact.EnsureRelationship.
type applier struct {
	tx    command.Tx
	actor *command.Actor
	opts  *Options
	// orgs are the organisations of the rows applied, by row index: a later row of the same
	// organisation (ImportRecordPlan.rec.earlier) is linked to it.
	orgs map[int]uuid.UUID
	refs []command.EntityRef
	// owner is a new lead's owner: the importer when they are a member with access to the line.
	owner    *uuid.UUID
	ownerSet bool
	// defs are the custom fields the plans were checked against: a lead's values are validated with
	// them, as contact.CustomValues validates a write's, without reading them again for every row.
	defs []customfield.Def
}

// apply applies the plans and answers the references of every record created or changed.
func apply(ctx context.Context, tx command.Tx, actor *command.Actor, opts *Options, pr *prepared) ([]command.EntityRef, error) {
	a := &applier{tx: tx, actor: actor, opts: opts, orgs: map[int]uuid.UUID{}, defs: pr.defs}
	plans := pr.plans
	for i := range plans {
		pl := &plans[i]
		if pl.Action == ActionSkip || pl.Action == ActionError {
			continue
		}
		if err := a.row(ctx, i, pl); err != nil {
			return nil, fmt.Errorf("row on line %d: %w", pl.Row, err)
		}
	}
	return a.refs, nil
}

func (a *applier) row(ctx context.Context, index int, pl *ImportRowPlan) error {
	var org, person *uuid.UUID
	if pl.Organisation != nil {
		id, err := a.organisation(ctx, pl.Organisation)
		if err != nil {
			return err
		}
		a.orgs[index], org = id, &id
	}
	if pl.Person != nil {
		id, err := a.person(ctx, pl.Person, org)
		if err != nil {
			return err
		}
		person = &id
	}
	if person != nil {
		if err := a.relationship(ctx, &pl.Person.rec.rel, pl.Person.Relationship, person, nil); err != nil {
			return err
		}
	}
	if org != nil {
		if err := a.relationship(ctx, &pl.Organisation.rec.rel, pl.Organisation.Relationship, nil, org); err != nil {
			return err
		}
	}
	if pl.Lead != nil && pl.Lead.Action == ActionCreate {
		return a.lead(ctx, pl.Lead, person, org)
	}
	return nil
}

func (a *applier) organisation(ctx context.Context, rp *ImportRecordPlan) (uuid.UUID, error) {
	d := &rp.rec
	switch {
	case d.earlier >= 0:
		id, ok := a.orgs[d.earlier]
		if !ok {
			return uuid.Nil, errors.New("the organisation of the row it repeats was not applied")
		}
		return id, nil
	case rp.Action == ActionCreate:
		in := contact.CreateOrganisationInput{Name: d.name, Country: d.country, Custom: d.custom}
		if d.domain != "" {
			in.Domains = []string{d.domain}
		}
		o, refs, err := contact.MatchOrCreateOrganisation(ctx, a.tx, a.actor, in)
		if err != nil {
			return uuid.Nil, fmt.Errorf("organisation: %w", err)
		}
		a.refs = append(a.refs, refs...)
		return o.ID, nil
	case rp.Action == ActionUpdate:
		return *rp.ID, a.updateOrganisation(ctx, *rp.ID, d)
	}
	return *rp.ID, nil
}

// updateOrganisation writes the fields the plan fills or overwrites to the organisation, as
// organisation.update does (contact.ChangeOrganisation).
func (a *applier) updateOrganisation(ctx context.Context, id uuid.UUID, d *recordData) error {
	in := contact.UpdateOrganisationInput{OrganisationID: id, Custom: d.custom}
	if d.name != "" {
		in.Name = &d.name
	}
	if d.country != "" {
		in.Country = &d.country
	}
	refs, err := contact.ChangeOrganisation(ctx, a.tx, a.actor, in)
	if err != nil {
		return fmt.Errorf("update the organisation: %w", err)
	}
	a.refs = append(a.refs, refs...)
	return nil
}

func (a *applier) person(ctx context.Context, rp *ImportRecordPlan, org *uuid.UUID) (uuid.UUID, error) {
	d := &rp.rec
	switch rp.Action {
	case ActionCreate:
		in := contact.CreatePersonInput{Name: d.name, Title: d.title, Country: d.country, Custom: d.custom}
		if d.email != "" {
			in.Emails = []string{d.email}
		}
		if d.phone != "" {
			in.Phones = []contact.Phone{{Number: d.phone}}
		}
		if d.link {
			in.OrganisationID = org
		}
		p, refs, err := contact.MatchOrCreatePerson(ctx, a.tx, a.actor, in)
		if err != nil {
			return uuid.Nil, fmt.Errorf("person: %w", err)
		}
		a.refs = append(a.refs, refs...)
		return p.ID, nil
	case ActionUpdate:
		return *rp.ID, a.updatePerson(ctx, *rp.ID, d, org)
	case ActionUnchanged, ActionSkip, ActionError:
	}
	return *rp.ID, nil
}

// updatePerson writes the fields the plan fills or overwrites to the person in one pass through
// crm-core (contact.ApplyPersonChange), with person.update's and person.link_organisation's rules:
// name, title, country and custom values; a phone number added after theirs; the row's organisation
// linked, as their main one when they have none. The person is locked once and written at most once.
func (a *applier) updatePerson(ctx context.Context, id uuid.UUID, d *recordData, org *uuid.UUID) error {
	in := contact.PersonChange{UpdatePersonInput: contact.UpdatePersonInput{PersonID: id, Custom: d.custom}, AddPhone: d.phone}
	if d.name != "" {
		in.Name = &d.name
	}
	if d.title != "" {
		in.Title = &d.title
	}
	if d.country != "" {
		in.Country = &d.country
	}
	if d.link {
		in.Link = org
	}
	refs, err := contact.ApplyPersonChange(ctx, a.tx, a.actor, &in)
	if err != nil {
		return fmt.Errorf("update the person: %w", err)
	}
	a.refs = append(a.refs, refs...)
	return nil
}

// relationship creates the record's relationship with the line, or adds the plan's tags to the one it
// has; nothing without a line.
func (a *applier) relationship(ctx context.Context, d *relationshipData, act Action, person, org *uuid.UUID) error {
	line := a.opts.Line
	switch {
	case line == nil:
		return nil
	case act == ActionCreate:
		r, created, err := contact.EnsureRelationship(ctx, a.tx, a.actor, contact.CreateRelationshipInput{
			BusinessLineID: *line, PersonID: person, OrganisationID: org, Status: d.status, ContactBasis: d.basis, Tags: d.tags,
		})
		if err != nil {
			return fmt.Errorf("the relationship with the line: %w", err)
		}
		if !created {
			return a.addTags(ctx, r.ID, d.tags)
		}
		a.refs = append(a.refs, contact.RelationshipRefs(&r)...)
	case act == ActionUpdate:
		return a.addTags(ctx, d.id, d.tags)
	}
	return nil
}

// addTags adds tags to a relationship in use, read again under its lock; one deleted meanwhile is left.
func (a *applier) addTags(ctx context.Context, id uuid.UUID, tags []string) error {
	r, err := a.tx.Q.LockRelationship(ctx, db.LockRelationshipParams{WorkspaceID: a.actor.Workspace, ID: id})
	if err != nil {
		return fmt.Errorf("lock the relationship: %w", err)
	}
	merged := contact.UniteTags(r.Tags, tags) // at most contact.MaxTags
	if r.DeletedAt != nil || len(merged) == len(r.Tags) {
		return nil
	}
	_, err = a.tx.Q.SetRelationshipTags(ctx, db.SetRelationshipTagsParams{WorkspaceID: a.actor.Workspace, ID: id, Tags: merged})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("add the tags: %w", err)
	}
	ref := command.InLine("relationship", r.ID, r.BusinessLineID)
	a.refs = append(a.refs, ref)
	if r.PersonID != nil {
		a.refs = append(a.refs, command.EntityRef{Type: "person", ID: *r.PersonID})
	} else if r.OrganisationID != nil {
		a.refs = append(a.refs, command.EntityRef{Type: "organisation", ID: *r.OrganisationID})
	}
	return nil
}

// lead opens a leads import's lead in the line, source import, owned by the importer when they may be.
func (a *applier) lead(ctx context.Context, lp *ImportLeadPlan, person, org *uuid.UUID) error {
	line := *a.opts.Line
	if !a.ownerSet {
		owner, err := contact.OwnerOf(ctx, a.tx, a.actor, nil, &line, true)
		if err != nil {
			return err //nolint:wrapcheck // the owner's refusal, as it is
		}
		a.owner, a.ownerSet = owner, true
	}
	vals, err := customfield.Validate(ctx, a.defs, customfield.Record{EntityType: customfield.EntityLead, BusinessLine: &line}, lp.custom, customfield.ModeCreate, nil)
	if refused, ok := errors.AsType[*customfield.InvalidValuesError](err); ok {
		return fmt.Errorf("the lead's custom values: %w", refused.Command())
	}
	if err != nil {
		return fmt.Errorf("the lead's custom values: %w", err)
	}
	custom, _, err := contact.MergeCustom(contact.Custom{}, vals)
	if err != nil {
		return err //nolint:wrapcheck // wrapped by contact
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("lead id: %w", err)
	}
	kind, by := contact.Creator(a.actor)
	p := db.CreateImportedLeadParams{
		WorkspaceID: a.actor.Workspace, ID: id, BusinessLineID: line, Title: lp.Title, PersonID: person, OrganisationID: org,
		OwnerID: a.owner, Tags: command.NonNil(lp.tags), Custom: custom, CreatedByKind: kind, CreatedByID: by,
	}
	if lp.Score != nil {
		s := int16(*lp.Score) //nolint:gosec // G115: readScore keeps it within 0 to 100
		p.Score, p.ScoreByKind, p.ScoreByID = &s, &kind, by
	}
	if _, err := a.tx.Q.CreateImportedLead(ctx, p); err != nil {
		return fmt.Errorf("create the lead: %w", err)
	}
	a.refs = append(a.refs, command.InLine("lead", id, line))
	return nil
}
