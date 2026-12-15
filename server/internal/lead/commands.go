package lead

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreateLeadInput is the input of lead.create.
type CreateLeadInput struct {
	BusinessLineID   uuid.UUID                        `json:"businessLineId" doc:"A business line you may work in, not archived: the inbox the lead lands in"`
	PersonID         *uuid.UUID                       `json:"personId,omitempty" doc:"An existing person (not deleted); or give person"`
	Person           *contact.CreatePersonInput       `json:"person,omitempty" doc:"A person to match or create, as person.create does (one with one of the addresses is taken as they are); or give personId"`
	OrganisationID   *uuid.UUID                       `json:"organisationId,omitempty" doc:"An existing organisation (not deleted); or give organisation"`
	Organisation     *contact.CreateOrganisationInput `json:"organisation,omitempty" doc:"An organisation to match or create, as organisation.create does; or give organisationId. A new person is linked to it"`
	Title            string                           `json:"title,omitempty" maxLength:"200" doc:"Absent: the person's name, else the organisation's. Surrounding spaces are dropped"`
	TargetPipelineID *uuid.UUID                       `json:"targetPipelineId,omitempty" doc:"A pipeline of the line, not archived: where a conversion opens the deal by default"`
	OwnerID          *uuid.UUID                       `json:"ownerId,omitempty" doc:"A member with access to the line (a user id); absent: you, if you are one"`
	Tags             []string                         `json:"tags,omitempty" maxItems:"50" doc:"Surrounding spaces dropped, repeats (whatever their case) dropped; each 1 to 50 characters"`
	Custom           contact.Custom                   `json:"custom,omitempty" doc:"Custom field values by key (the lead fields of the workspace and the line; every required one)"`
}

// BusinessLines is the line the lead is created in.
func (in CreateLeadInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	return []uuid.UUID{in.BusinessLineID}
}

// VersionOf is NoVersion: a new lead has no version to check.
func (CreateLeadInput) VersionOf() string { return command.NoVersion }

// Validate refuses a lead without a person or an organisation, one that names a person or an
// organisation twice (an id and a new one), and a title or tags that break their rules.
func (in CreateLeadInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	switch {
	case in.PersonID != nil && in.Person != nil:
		return command.Invalid(command.CodeInvalidInput, "give personId or person, not both")
	case in.OrganisationID != nil && in.Organisation != nil:
		return command.Invalid(command.CodeInvalidInput, "give organisationId or organisation, not both")
	case !given(in.PersonID) && in.Person == nil && !given(in.OrganisationID) && in.Organisation == nil:
		return command.Invalid(command.CodeInvalidInput, "a lead names a person or an organisation (personId, person, organisationId, organisation)")
	}
	if in.Title != "" {
		if err := checkTitle(in.Title); err != nil {
			return err
		}
	}
	if in.Person != nil {
		if err := in.Person.Validate(); err != nil {
			return fmt.Errorf("person: %w", err)
		}
	}
	if in.Organisation != nil {
		if err := in.Organisation.Validate(); err != nil {
			return fmt.Errorf("organisation: %w", err)
		}
	}
	_, err := tagsOf(in.Tags)
	return err
}

func given(id *uuid.UUID) bool { return id != nil && *id != uuid.Nil }

// checkTitle refuses a title that is blank, longer than MaxTitle characters or holds a control
// character.
func checkTitle(title string) error {
	if err := command.CheckLine("the title", title, MaxTitle); err != nil {
		return fmt.Errorf("check the title: %w", err)
	}
	return nil
}

func tagsOf(tags []string) ([]string, error) {
	out, err := contact.NormaliseTags(tags)
	if err != nil {
		return nil, command.Invalid(command.CodeInvalidInput, err.Error())
	}
	return out, nil
}

// CreateLead adds a lead to a line's inbox (docs/SPEC.md R-3.5.1).
var CreateLead = command.Define(command.Info{
	Name: "lead.create", Permission: command.PermData,
	Summary: "Create a lead",
	Description: "Adds a lead to a business line's inbox, status new, for an existing person or organisation or one matched or created " +
		"as person.create and organisation.create do. Its source is agent for an agent, api for an integration, and manual otherwise.",
}, createLead)

func createLead(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateLeadInput) (Lead, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	line := in.BusinessLineID
	if _, err := contact.ShareLine(ctx, tx, actor, line, pipeline.ErrBusinessLineNotFound); err != nil {
		return Lead{}, nil, err //nolint:wrapcheck // the line's refusal, as it is
	}
	org, err := subjectOrganisation(ctx, tx, actor, in.OrganisationID, in.Organisation)
	if err != nil {
		return Lead{}, nil, err
	}
	person, err := subjectPerson(ctx, tx, actor, in.PersonID, in.Person, org)
	if err != nil {
		return Lead{}, nil, err
	}
	if in.TargetPipelineID != nil && *in.TargetPipelineID == uuid.Nil {
		in.TargetPipelineID = nil
	}
	if in.TargetPipelineID != nil {
		if perr := pipelineOf(ctx, tx, actor, line, *in.TargetPipelineID); perr != nil {
			return Lead{}, nil, perr
		}
	}
	owner, err := contact.OwnerOf(ctx, tx, actor, in.OwnerID, &line, true)
	if err != nil {
		return Lead{}, nil, err //nolint:wrapcheck // a refusal the caller answers as it is
	}
	vals, err := contact.CustomValues(ctx, tx, actor, customfield.EntityLead, &line, in.Custom, customfield.ModeCreate)
	if err != nil {
		return Lead{}, nil, err //nolint:wrapcheck // wrapped by contact
	}
	custom, _, err := contact.MergeCustom(contact.Custom{}, vals)
	if err != nil {
		return Lead{}, nil, err //nolint:wrapcheck // wrapped by contact
	}
	tags, err := tagsOf(in.Tags)
	if err != nil {
		return Lead{}, nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		if title, err = defaultTitle(ctx, tx, actor, person, org); err != nil {
			return Lead{}, nil, err
		}
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Lead{}, nil, fmt.Errorf("lead id: %w", err)
	}
	kind, by := contact.Creator(actor)
	l, err := tx.Q.CreateLead(ctx, db.CreateLeadParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: line, Title: title, Source: string(sourceOf(actor)),
		TargetPipelineID: in.TargetPipelineID, PersonID: person, OrganisationID: org, OwnerID: owner, Attribution: []byte("{}"),
		Tags: tags, Custom: custom, CreatedByKind: kind, CreatedByID: by,
	})
	if store.ForeignKeyViolation(err, "") {
		return Lead{}, nil, contact.ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return Lead{}, nil, fmt.Errorf("create the lead: %w", err)
	}
	out, err := loadOne(ctx, tx.Q, actor.Workspace, &l)
	if err != nil {
		return Lead{}, nil, err
	}
	refs := out.refs()
	return out, refs, nil
}

// subjectOrganisation is the lead's organisation: the one named (not deleted), the one matched or
// created from new, or none.
func subjectOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, id *uuid.UUID, fresh *contact.CreateOrganisationInput) (*uuid.UUID, error) {
	switch {
	case fresh != nil:
		o, _, err := contact.MatchOrCreateOrganisation(ctx, tx, actor, *fresh)
		if err != nil {
			return nil, fmt.Errorf("organisation: %w", err)
		}
		return &o.ID, nil
	case given(id):
		if err := deal.LiveOrganisation(ctx, tx, actor, *id); err != nil {
			return nil, err //nolint:wrapcheck // the organisation's refusal, as it is
		}
		return id, nil
	}
	return nil, nil //nolint:nilnil // no organisation is a valid answer
}

// subjectPerson is the lead's person: the one named (not deleted), the one matched or created from
// new (a new one linked to org when it names no organisation of its own), or none.
func subjectPerson(ctx context.Context, tx command.Tx, actor *command.Actor, id *uuid.UUID, fresh *contact.CreatePersonInput, org *uuid.UUID) (*uuid.UUID, error) {
	switch {
	case fresh != nil:
		in := *fresh
		if in.OrganisationID == nil {
			in.OrganisationID = org
		}
		p, _, err := contact.MatchOrCreatePerson(ctx, tx, actor, in)
		if err != nil {
			return nil, fmt.Errorf("person: %w", err)
		}
		return &p.ID, nil
	case given(id):
		if err := deal.LivePerson(ctx, tx, actor, *id); err != nil {
			return nil, err //nolint:wrapcheck // the person's refusal, as it is
		}
		return id, nil
	}
	return nil, nil //nolint:nilnil // no person is a valid answer
}

// defaultTitle is the title of a lead created without one: its person's name, else its
// organisation's.
func defaultTitle(ctx context.Context, tx command.Tx, actor *command.Actor, person, org *uuid.UUID) (string, error) {
	p, o := []uuid.UUID{}, []uuid.UUID{}
	if person != nil {
		p = append(p, *person)
	}
	if org != nil {
		o = append(o, *org)
	}
	rows, err := tx.Q.LeadContacts(ctx, db.LeadContactsParams{WorkspaceID: actor.Workspace, People: p, Organisations: o})
	if err != nil {
		return "", fmt.Errorf("read the lead's names: %w", err)
	}
	slices.SortStableFunc(rows, func(a, b db.LeadContactsRow) int { return strings.Compare(b.Type, a.Type) }) // person before organisation
	for _, r := range rows {
		if t := strings.TrimSpace(r.Name); t != "" {
			return t, nil
		}
	}
	return "", errors.New("lead: no name for its title") // people and organisations always have a name
}

// pipelineOf is a pipeline of the line, not archived: another line's is lead_pipeline_other_line, one
// the actor may not see or none pipeline_not_found.
func pipelineOf(ctx context.Context, tx command.Tx, actor *command.Actor, line, id uuid.UUID) error {
	return PipelineOfLine(ctx, tx, actor, line, id, ErrPipelineOtherLine)
}

// PipelineOfLine refuses a pipeline that is not one of the line's, not archived: another line's is
// otherLine, one the actor may not see or none pipeline_not_found, an archived one pipeline_archived.
func PipelineOfLine(ctx context.Context, tx command.Tx, actor *command.Actor, line, id uuid.UUID, otherLine *command.Error) error {
	p, err := tx.Q.GetPipeline(ctx, db.GetPipelineParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(p.BusinessLineID)):
		return pipeline.ErrPipelineNotFound
	case err != nil:
		return fmt.Errorf("read the pipeline: %w", err)
	case p.BusinessLineID != line:
		return otherLine
	case p.ArchivedAt != nil:
		return pipeline.ErrPipelineArchived
	}
	return nil
}

// UpdateLeadInput is the input of lead.update: the fields given change.
type UpdateLeadInput struct {
	LeadID           uuid.UUID      `json:"leadId"`
	Title            *string        `json:"title,omitempty" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	TargetPipelineID *uuid.UUID     `json:"targetPipelineId,omitempty" doc:"A pipeline of the lead's line, not archived; the nil id 00000000-0000-0000-0000-000000000000 removes it"`
	OwnerID          *uuid.UUID     `json:"ownerId,omitempty" doc:"A member with access to the line (a user id); the nil id removes the owner"`
	Tags             []string       `json:"tags,omitempty" maxItems:"50" doc:"Every tag ([] removes them all)"`
	Custom           contact.Custom `json:"custom,omitempty" doc:"The custom values that change, by key; null clears one"`
}

// Validate refuses a title or tags that break their rules.
func (in UpdateLeadInput) Validate() error {
	if in.Title != nil {
		if err := checkTitle(*in.Title); err != nil {
			return err
		}
	}
	_, err := tagsOf(in.Tags)
	return err
}

// UpdatedLead is the answer of the commands that change a lead: the lead and what changed.
type UpdatedLead struct {
	Lead
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateLead changes a lead's title, target pipeline, owner, tags or custom values (If-Match: the
// lead's version; docs/SPEC.md R-3.5.2).
var UpdateLead = command.Define(command.Info{
	Name: "lead.update", Permission: command.PermData,
	Summary: "Change a lead's title, target pipeline, owner, tags or custom values",
}, updateLead)

func updateLead(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateLeadInput) (UpdatedLead, []command.EntityRef, error) {
	l, err := lockLead(ctx, tx, actor, in.LeadID, false)
	if err != nil {
		return UpdatedLead{}, nil, err
	}
	next := db.UpdateLeadParams{
		WorkspaceID: actor.Workspace, ID: l.ID, Title: l.Title, TargetPipelineID: l.TargetPipelineID, OwnerID: l.OwnerID, Tags: l.Tags, Custom: l.Custom,
	}
	changes := []command.Change{}
	if in.Title != nil {
		next.Title = strings.TrimSpace(*in.Title)
		changes = command.AddChange(changes, "title", l.Title, next.Title)
	}
	if in.TargetPipelineID != nil {
		next.TargetPipelineID = nil
		if *in.TargetPipelineID != uuid.Nil {
			if perr := pipelineOf(ctx, tx, actor, l.BusinessLineID, *in.TargetPipelineID); perr != nil {
				return UpdatedLead{}, nil, perr
			}
			next.TargetPipelineID = in.TargetPipelineID
		}
		changes = command.AddIDChange(changes, "targetPipelineId", l.TargetPipelineID, next.TargetPipelineID)
	}
	if in.OwnerID != nil {
		if next.OwnerID, err = contact.OwnerOf(ctx, tx, actor, in.OwnerID, &l.BusinessLineID, false); err != nil {
			return UpdatedLead{}, nil, err //nolint:wrapcheck // a refusal the caller answers as it is
		}
		changes = command.AddIDChange(changes, "ownerId", l.OwnerID, next.OwnerID)
	}
	if in.Tags != nil {
		if next.Tags, err = tagsOf(in.Tags); err != nil {
			return UpdatedLead{}, nil, err
		}
		if old := command.NonNil(l.Tags); !slices.Equal(old, next.Tags) {
			changes = append(changes, command.Change{Field: "tags", From: old, To: next.Tags})
		}
	}
	if next.Custom, changes, err = contact.UpdateCustom(ctx, tx, actor, customfield.EntityLead, &l.BusinessLineID, l.ID, l.Custom, in.Custom, changes); err != nil {
		return UpdatedLead{}, nil, err //nolint:wrapcheck // wrapped by contact
	}
	if len(changes) > 0 {
		l, err = tx.Q.UpdateLead(ctx, next)
		if store.ForeignKeyViolation(err, "") {
			return UpdatedLead{}, nil, contact.ErrOwnerNotMember // the owner left the workspace meanwhile
		}
		if err != nil {
			return UpdatedLead{}, nil, fmt.Errorf("update the lead: %w", err)
		}
	}
	return answer(ctx, tx, actor, &l, changes)
}

// answer is the lead as it is now, with the changes, and the event's references.
func answer(ctx context.Context, tx command.Tx, actor *command.Actor, l *db.Lead, changes []command.Change) (UpdatedLead, []command.EntityRef, error) {
	out, err := loadOne(ctx, tx.Q, actor.Workspace, l)
	if err != nil {
		return UpdatedLead{}, nil, err
	}
	return UpdatedLead{Lead: out, Changes: command.NonNil(changes)}, out.refs(), nil
}

// SetScoreInput is the input of lead.set_score.
type SetScoreInput struct {
	LeadID uuid.UUID `json:"leadId"`
	Score  *int      `json:"score,omitempty" minimum:"0" maximum:"100" doc:"0 to 100; absent: clears the score"`
}

// Validate refuses a score out of 0 to 100.
func (in SetScoreInput) Validate() error {
	if in.Score != nil && (*in.Score < 0 || *in.Score > MaxScore) {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("score: 0 to %d", MaxScore))
	}
	return nil
}

// SetScore sets or clears a lead's score, recording who set it (If-Match: the lead's version;
// docs/SPEC.md R-3.5.2).
var SetScore = command.Define(command.Info{
	Name: "lead.set_score", Permission: command.PermData,
	Summary:     "Set or clear a lead's score",
	Description: "A score of 0 to 100 set by a person or an agent, with who set it; PQL rules score leads on their own (pqlScore).",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in SetScoreInput) (UpdatedLead, []command.EntityRef, error) {
	l, err := lockLead(ctx, tx, actor, in.LeadID, false)
	if err != nil {
		return UpdatedLead{}, nil, err
	}
	before, after := intOf(l.Score), in.Score
	if (before == nil && after == nil) || (before != nil && after != nil && *before == *after) {
		return answer(ctx, tx, actor, &l, nil)
	}
	p := db.SetLeadScoreParams{WorkspaceID: actor.Workspace, ID: l.ID}
	if after != nil {
		s := int16(*after)
		kind, by := contact.Creator(actor)
		p.Score, p.ScoreByKind, p.ScoreByID = &s, &kind, by
	}
	if l, err = tx.Q.SetLeadScore(ctx, p); err != nil {
		return UpdatedLead{}, nil, fmt.Errorf("set the lead's score: %w", err)
	}
	return answer(ctx, tx, actor, &l, []command.Change{{Field: "score", From: anyInt(before), To: anyInt(after)}})
})

func anyInt(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

// LeadTarget names the lead a command changes.
type LeadTarget struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is
	LeadID uuid.UUID `json:"leadId"`
}

// Qualify moves a new lead to qualified (If-Match; docs/SPEC.md R-3.5.3).
var Qualify = command.Define(command.Info{
	Name: "lead.qualify", Permission: command.PermData,
	Summary:     "Qualify a lead",
	Description: "A new lead becomes qualified; any other status is 409 lead_status_conflict.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in LeadTarget) (UpdatedLead, []command.EntityRef, error) {
	return move(ctx, tx, actor, in.LeadID, ActionQualify, nil, "")
})

// DisqualifyInput is the input of lead.disqualify.
type DisqualifyInput struct {
	LeadID uuid.UUID `json:"leadId"`
	Reason Reason    `json:"reason" enum:"not_a_fit,no_budget,no_response,competitor,duplicate,spam,other" doc:"Why the lead is disqualified"`
	Note   string    `json:"note,omitempty" maxLength:"1000" doc:"Anything the reason leaves out; surrounding spaces are dropped"`
}

// Validate refuses a reason that is not one and a note that breaks its rules.
func (in DisqualifyInput) Validate() error {
	if !in.Reason.Valid() {
		return command.Invalid(command.CodeInvalidInput, "reason: not a disqualification reason")
	}
	if err := command.CheckText("the note", in.Note, MaxNote); err != nil {
		return fmt.Errorf("check the note: %w", err)
	}
	return nil
}

// Disqualify moves a new or qualified lead to disqualified with a reason and a note (If-Match;
// docs/SPEC.md R-3.5.3).
var Disqualify = command.Define(command.Info{
	Name: "lead.disqualify", Permission: command.PermData,
	Summary:     "Disqualify a lead",
	Description: "A new or qualified lead becomes disqualified, with a reason and an optional note; any other status is 409 lead_status_conflict.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in DisqualifyInput) (UpdatedLead, []command.EntityRef, error) {
	reason := in.Reason
	return move(ctx, tx, actor, in.LeadID, ActionDisqualify, &reason, strings.TrimSpace(in.Note))
})

// Reopen moves a disqualified lead back to new, clearing its reason and note (If-Match; docs/SPEC.md
// R-3.5.3).
var Reopen = command.Define(command.Info{
	Name: "lead.reopen", Permission: command.PermData,
	Summary:     "Reopen a disqualified lead",
	Description: "A disqualified lead becomes new again, without its reason and note; any other status is 409 lead_status_conflict.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in LeadTarget) (UpdatedLead, []command.EntityRef, error) {
	return move(ctx, tx, actor, in.LeadID, ActionReopen, nil, "")
})

// move applies a triage action that changes only the status (and a disqualification's reason and note).
func move(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, a Action, reason *Reason, note string) (UpdatedLead, []command.EntityRef, error) {
	l, err := lockLead(ctx, tx, actor, id, false)
	if err != nil {
		return UpdatedLead{}, nil, err
	}
	to, err := Transition(Status(l.Status), a)
	if err != nil {
		return UpdatedLead{}, nil, err
	}
	before := l
	p := db.SetLeadStatusParams{WorkspaceID: actor.Workspace, ID: l.ID, Status: string(to), DisqualifyNote: note}
	if reason != nil {
		r := string(*reason)
		p.DisqualifyReason = &r
	}
	if l, err = tx.Q.SetLeadStatus(ctx, p); err != nil {
		return UpdatedLead{}, nil, fmt.Errorf("set the lead's status: %w", err)
	}
	return answer(ctx, tx, actor, &l, statusChanges(&before, &l))
}

// statusChanges are the changes of a status move: the status, a disqualification's reason and note,
// the deal a conversion opened.
func statusChanges(before, after *db.Lead) []command.Change {
	changes := command.AddChange([]command.Change{}, "status", before.Status, after.Status)
	changes = command.AddChange(changes, "disqualifyReason", deref(before.DisqualifyReason), deref(after.DisqualifyReason))
	changes = command.AddChange(changes, "disqualifyNote", before.DisqualifyNote, after.DisqualifyNote)
	return command.AddIDChange(changes, "convertedDealId", before.ConvertedDealID, after.ConvertedDealID)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// DeleteLead deletes a lead softly: it leaves the inbox, and its page still shows it (If-Match;
// docs/SPEC.md R-3.5.5). A deleted lead is left as it is.
var DeleteLead = command.Define(command.Info{
	Name: "lead.delete", Permission: command.PermData,
	Summary: "Delete a lead",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in LeadTarget) (UpdatedLead, []command.EntityRef, error) {
	return setDeleted(ctx, tx, actor, in.LeadID, true)
})

// RestoreLead brings a deleted lead back (If-Match; docs/SPEC.md R-3.5.5); one in use is left as it is.
var RestoreLead = command.Define(command.Info{
	Name: "lead.restore", Permission: command.PermData,
	Summary: "Restore a deleted lead",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in LeadTarget) (UpdatedLead, []command.EntityRef, error) {
	return setDeleted(ctx, tx, actor, in.LeadID, false)
})

func setDeleted(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, deleted bool) (UpdatedLead, []command.EntityRef, error) {
	l, err := lockLead(ctx, tx, actor, id, true)
	if err != nil {
		return UpdatedLead{}, nil, err
	}
	if (l.DeletedAt != nil) == deleted {
		return answer(ctx, tx, actor, &l, nil)
	}
	before := l.DeletedAt
	l, err = tx.Q.SetLeadDeleted(ctx, db.SetLeadDeletedParams{WorkspaceID: actor.Workspace, ID: l.ID, Deleted: deleted})
	switch {
	case store.UniqueViolation(err, "leads_person_product"):
		return UpdatedLead{}, nil, ErrLeadExists
	case err != nil:
		return UpdatedLead{}, nil, fmt.Errorf("delete or restore the lead: %w", err)
	}
	return answer(ctx, tx, actor, &l, contact.DeletedChange(before, l.DeletedAt))
}

// lockLead locks a lead the actor may see (lead_not_found otherwise, R-2.6), of a line not archived
// (which stays so until the transaction ends), at the version the caller read; a deleted lead is
// lead_deleted unless deleted is true.
func lockLead(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, deleted bool) (db.Lead, error) {
	g, err := tx.Q.GetLead(ctx, db.GetLeadParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(g.BusinessLineID)):
		return db.Lead{}, ErrLeadNotFound
	case err != nil:
		return db.Lead{}, fmt.Errorf("read the lead: %w", err)
	}
	if _, err = contact.ShareLine(ctx, tx, actor, g.BusinessLineID, ErrLeadNotFound); err != nil {
		return db.Lead{}, fmt.Errorf("lead %s: %w", id, err)
	}
	l, err := tx.Q.LockLead(ctx, db.LockLeadParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case err != nil:
		return db.Lead{}, fmt.Errorf("lock the lead: %w", err)
	case !deleted && l.DeletedAt != nil:
		return db.Lead{}, ErrLeadDeleted
	}
	if err = tx.CheckExpectedVersion(l.Version); err != nil {
		return db.Lead{}, fmt.Errorf("lead %s: %w", id, err)
	}
	return l, nil
}
