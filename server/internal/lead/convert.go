package lead

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// ConvertInput is the input of lead.convert: the deal's fields a lead does not give.
type ConvertInput struct {
	LeadID            uuid.UUID      `json:"leadId"`
	PipelineID        *uuid.UUID     `json:"pipelineId,omitempty" doc:"A pipeline of the lead's line, not archived; absent: the lead's target pipeline, else the line's first"`
	StageID           *uuid.UUID     `json:"stageId,omitempty" doc:"A stage of the pipeline; absent: its first stage"`
	Title             string         `json:"title,omitempty" maxLength:"200" doc:"The deal's title; absent: the lead's"`
	Currency          money.Code     `json:"currency,omitempty" doc:"An ISO 4217 code; absent: the line's default currency"`
	ExpectedCloseDate string         `json:"expectedCloseDate,omitempty" format:"date"`
	Motion            deal.Motion    `json:"motion,omitempty" doc:"The fields of the pipeline's motion type, as deal.create takes them"`
	Custom            contact.Custom `json:"custom,omitempty" doc:"The deal's custom field values by key (the deal fields of the workspace and the line; every required one)"`
}

// Validate refuses a title that breaks its rules; deal.create's rules check the rest.
func (in ConvertInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if in.Title != "" {
		return checkTitle(in.Title)
	}
	return nil
}

// ConvertedLead is the answer of lead.convert: the lead, converted, and the deal it became.
type ConvertedLead struct {
	UpdatedLead
	Deal deal.Deal `json:"deal" doc:"The deal the lead became"`
}

// Convert turns a new or qualified lead into a deal (If-Match: the lead's version; docs/SPEC.md
// R-3.5.4).
var Convert = command.Define(command.Info{
	Name: "lead.convert", Permission: command.PermData,
	Summary: "Convert a lead into a deal",
	Description: "Opens a deal as deal.create does, in the pipeline given, else the lead's target pipeline, else the line's first, with the lead's " +
		"title, owner, person, organisation and tags; gives the person and the organisation a relationship (prospect) with the line when " +
		"they have none; and marks the lead converted, naming the deal. Any status but new and qualified is 409 lead_status_conflict.",
}, convert)

func convert(ctx context.Context, tx command.Tx, actor *command.Actor, in ConvertInput) (ConvertedLead, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	l, err := lockLead(ctx, tx, actor, in.LeadID, false)
	if err != nil {
		return ConvertedLead{}, nil, err
	}
	if _, err = Transition(Status(l.Status), ActionConvert); err != nil {
		return ConvertedLead{}, nil, err
	}
	p, err := conversionPipeline(ctx, tx, actor, &l, in.PipelineID)
	if err != nil {
		return ConvertedLead{}, nil, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = l.Title
	}
	var people []deal.PersonRole
	if l.PersonID != nil {
		people = []deal.PersonRole{{PersonID: *l.PersonID}}
	}
	d, refs, err := deal.Create(ctx, tx, actor, deal.CreateDealInput{
		PipelineID: p, StageID: in.StageID, Title: title, OrganisationID: l.OrganisationID, OwnerID: l.OwnerID,
		Currency: in.Currency, ExpectedCloseDate: in.ExpectedCloseDate, Motion: in.Motion, People: people, Tags: l.Tags, Custom: in.Custom,
	})
	if err != nil {
		return ConvertedLead{}, nil, fmt.Errorf("the lead's deal: %w", err)
	}
	for _, subject := range []struct{ person, org *uuid.UUID }{{person: l.PersonID}, {org: l.OrganisationID}} {
		if subject.person == nil && subject.org == nil {
			continue
		}
		r, created, rerr := contact.EnsureRelationship(ctx, tx, actor, contact.CreateRelationshipInput{
			BusinessLineID: l.BusinessLineID, PersonID: subject.person, OrganisationID: subject.org, Status: contact.StatusProspect,
		})
		if rerr != nil {
			return ConvertedLead{}, nil, fmt.Errorf("the relationship with the line: %w", rerr)
		}
		if created {
			refs = append(refs, contact.RelationshipRefs(&r)...)
		}
	}
	before := l
	if l, err = tx.Q.SetLeadStatus(ctx, db.SetLeadStatusParams{
		WorkspaceID: actor.Workspace, ID: l.ID, Status: string(StatusConverted), ConvertedDealID: &d.ID,
	}); err != nil {
		return ConvertedLead{}, nil, fmt.Errorf("mark the lead converted: %w", err)
	}
	out, leadRefs, err := answer(ctx, tx, actor, &l, statusChanges(&before, &l))
	if err != nil {
		return ConvertedLead{}, nil, err
	}
	return ConvertedLead{UpdatedLead: out, Deal: d}, dedupe(append(leadRefs, refs...)), nil
}

// conversionPipeline is the pipeline a conversion opens the deal in: the one asked for, else the
// lead's target, else its line's first in use (lead_no_pipeline when there is none). It must be of the
// lead's line; deal.Create checks the rest (archived, the stage).
func conversionPipeline(ctx context.Context, tx command.Tx, actor *command.Actor, l *db.Lead, asked *uuid.UUID) (uuid.UUID, error) {
	switch {
	case given(asked):
		if err := pipelineOf(ctx, tx, actor, l.BusinessLineID, *asked); err != nil {
			return uuid.Nil, err
		}
		return *asked, nil
	case l.TargetPipelineID != nil:
		return *l.TargetPipelineID, nil
	}
	p, err := tx.Q.FirstPipelineOfLine(ctx, db.FirstPipelineOfLineParams{WorkspaceID: actor.Workspace, BusinessLineID: l.BusinessLineID})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return uuid.Nil, ErrNoPipeline
	case err != nil:
		return uuid.Nil, fmt.Errorf("read the line's first pipeline: %w", err)
	}
	return p.ID, nil
}

// dedupe is refs without repeats (the same type and id), in their first order.
func dedupe(refs []command.EntityRef) []command.EntityRef {
	type key struct {
		typ string
		id  uuid.UUID
	}
	seen := map[key]bool{}
	out := refs[:0:0]
	for _, r := range refs {
		k := key{r.Type, r.ID}
		if !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	return out
}
