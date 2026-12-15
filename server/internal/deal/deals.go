package deal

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
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// PersonRole is a person to add to a deal, with their role in it.
type PersonRole struct {
	PersonID uuid.UUID `json:"personId"`
	Role     Role      `json:"role,omitempty" enum:"decision_maker,champion,influencer,user,blocker,other" doc:"Absent: other"`
}

// CreateDealInput is the input of deal.create.
type CreateDealInput struct {
	PipelineID        uuid.UUID      `json:"pipelineId" doc:"A pipeline (not archived) of a business line you may work in; the deal takes its line and motion type"`
	StageID           *uuid.UUID     `json:"stageId,omitempty" doc:"A stage of the pipeline; absent: its first stage"`
	Title             string         `json:"title" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	OrganisationID    *uuid.UUID     `json:"organisationId,omitempty" doc:"An organisation that is not deleted"`
	OwnerID           *uuid.UUID     `json:"ownerId,omitempty" doc:"A member with access to the line (a user id); absent: you, if you are one"`
	Currency          money.Code     `json:"currency,omitempty" doc:"An ISO 4217 code; absent: the line's default currency"`
	ExpectedCloseDate string         `json:"expectedCloseDate,omitempty" format:"date"`
	Motion            Motion         `json:"motion,omitempty" doc:"The fields of the pipeline's motion type; the value is computed from them"`
	People            []PersonRole   `json:"people,omitempty" maxItems:"50" doc:"People (not deleted) of the deal, each once"`
	Tags              []string       `json:"tags,omitempty" maxItems:"50" doc:"Surrounding spaces dropped, repeats (whatever their case) dropped; each 1 to 50 characters"`
	Custom            contact.Custom `json:"custom,omitempty" doc:"Custom field values by key (the deal fields of the workspace and the line; every required one)"`
}

// VersionOf is NoVersion: a new deal has no version to check.
func (CreateDealInput) VersionOf() string { return command.NoVersion }

// Validate refuses a blank title (or one with a control character), a date, tags, people or
// currency that are not ones, and motion
// fields out of their range.
func (in CreateDealInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if err := checkTitle(in.Title); err != nil {
		return err
	}
	if _, err := parseDate(in.ExpectedCloseDate); err != nil {
		return command.Invalid(command.CodeInvalidInput, "expectedCloseDate: "+err.Error())
	}
	if in.Currency != "" {
		if _, err := money.ParseCode(string(in.Currency)); err != nil {
			return errUnknownCurrency
		}
	}
	if _, err := tagsOf(in.Tags); err != nil {
		return err
	}
	if len(in.People) > MaxPeople {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("at most %d people", MaxPeople))
	}
	ids := make([]uuid.UUID, len(in.People))
	for i, p := range in.People {
		if p.Role != "" && !p.Role.Valid() {
			return command.Invalid(command.CodeInvalidInput, "people: not a role")
		}
		ids[i] = p.PersonID
	}
	if err := command.CheckIDList("people", ids); err != nil {
		return fmt.Errorf("check people: %w", err)
	}
	return nil
}

// checkTitle refuses a title that is blank, longer than MaxTitle characters or holds a control
// character.
func checkTitle(title string) error {
	if err := command.CheckName("the title", title, MaxTitle); err != nil {
		return fmt.Errorf("check the title: %w", err)
	}
	if command.HasControl(title) {
		return command.Invalid(command.CodeInvalidInput, "the title holds a control character")
	}
	return nil
}

// errUnknownCurrency is a currency that is not one of §4.4's.
var errUnknownCurrency = command.Invalid(money.CodeUnknownCurrency, "not an ISO 4217 currency of GET /v1/currencies")

// motionRefused is the refusal of motion fields Check refused.
func motionRefused(reasons []string) *command.Error {
	return command.Invalid(command.CodeInvalidInput, strings.Join(reasons, "; "))
}

// CreateDeal adds a deal to a stage of a pipeline, at the top of its column (docs/SPEC.md R-3.6.1).
var CreateDeal = command.Define(command.Info{
	Name: "deal.create", Permission: command.PermData,
	Summary:     "Create a deal",
	Description: "The deal takes the pipeline's line and motion type; its value is computed from the motion fields. It comes first in its stage's column.",
}, createDeal)

func createDeal(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateDealInput) (Deal, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	line, p, err := openPipeline(ctx, tx, actor, in.PipelineID)
	if err != nil {
		return Deal{}, nil, err
	}
	if in.OrganisationID != nil && *in.OrganisationID == uuid.Nil {
		in.OrganisationID = nil
	}
	motion := pipeline.MotionType(p.MotionType)
	if reasons := in.Motion.Check(motion); reasons != nil {
		return Deal{}, nil, motionRefused(reasons)
	}
	stage, err := firstOr(ctx, tx, actor, &p, in.StageID)
	if err != nil {
		return Deal{}, nil, err
	}
	val, err := Value(motion, &in.Motion)
	if err != nil {
		return Deal{}, nil, err
	}
	err = takes(ctx, tx, actor, line.ID, in.OrganisationID, &in.Motion)
	if err != nil {
		return Deal{}, nil, err
	}
	for _, pr := range in.People {
		err = livePerson(ctx, tx, actor, pr.PersonID)
		if err != nil {
			return Deal{}, nil, err
		}
	}
	owner, err := contact.OwnerOf(ctx, tx, actor, in.OwnerID, &line.ID, true)
	if err != nil {
		return Deal{}, nil, err //nolint:wrapcheck // a refusal the caller answers as it is
	}
	vals, err := contact.CustomValues(ctx, tx, actor, customfield.EntityDeal, &line.ID, in.Custom, customfield.ModeCreate)
	if err != nil {
		return Deal{}, nil, err //nolint:wrapcheck // wrapped by contact
	}
	custom, _, err := contact.MergeCustom(contact.Custom{}, vals)
	if err != nil {
		return Deal{}, nil, err //nolint:wrapcheck // wrapped by contact
	}
	tags, err := tagsOf(in.Tags)
	if err != nil {
		return Deal{}, nil, err
	}
	currency := string(in.Currency)
	if currency == "" {
		currency = line.DefaultCurrency
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Deal{}, nil, fmt.Errorf("deal id: %w", err)
	}
	rank, err := place(ctx, tx, actor, stage.ID, id, Position{})
	if err != nil {
		return Deal{}, nil, err
	}
	c := columnsOf(&in.Motion)
	kind, by := contact.Creator(actor)
	d, err := tx.Q.CreateDeal(ctx, db.CreateDealParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: line.ID, PipelineID: p.ID, StageID: stage.ID, MotionType: p.MotionType,
		Title: strings.TrimSpace(in.Title), OrganisationID: in.OrganisationID, OwnerID: owner, ExpectedCloseDate: dateOf(in.ExpectedCloseDate),
		Currency: currency, ValueMinor: val.Value,
		FeeType: c.feeType, FixedFeeMinor: c.fixedFee, RateMinor: c.rate, RateUnit: c.rateUnit, EstimatedUnits: c.estimatedUnits,
		MonthlyFeeMinor: c.monthlyFee, RetainerMonths: c.retainerMonths, ExpectedStart: c.expectedStart,
		ProductID: in.Motion.ProductID, Plan: c.plan, Seats: c.seats, MrrMinor: c.mrr, TermMonths: c.termMonths,
		TrialStart: c.trialStart, TrialEnd: c.trialEnd, AmountMinor: c.amount,
		Tags: tags, Custom: custom, Rank: rank, CreatedByKind: kind, CreatedByID: by,
	})
	if store.ForeignKeyViolation(err, "") {
		return Deal{}, nil, contact.ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return Deal{}, nil, fmt.Errorf("create the deal: %w", err)
	}
	err = stageChange(ctx, tx, actor, nil, stage.ID, d.ID)
	if err != nil {
		return Deal{}, nil, err
	}
	for _, pr := range in.People {
		role := pr.Role
		if role == "" {
			role = RoleOther
		}
		if _, err = tx.Q.UpsertDealPerson(ctx, db.UpsertDealPersonParams{WorkspaceID: actor.Workspace, DealID: d.ID, PersonID: pr.PersonID, Role: string(role)}); err != nil {
			return Deal{}, nil, fmt.Errorf("add a person to the deal: %w", err)
		}
	}
	out, err := load(ctx, tx.Q, actor.Workspace, &d)
	if err != nil {
		return Deal{}, nil, err
	}
	refs := out.refs()
	for _, pr := range in.People {
		refs = append(refs, command.EntityRef{Type: "person", ID: pr.PersonID})
	}
	return out, refs, nil
}

// firstOr is the stage asked for, of the pipeline, or its first stage.
func firstOr(ctx context.Context, tx command.Tx, actor *command.Actor, p *db.Pipeline, asked *uuid.UUID) (db.Stage, error) {
	if asked != nil {
		return stageOf(ctx, tx, actor, p, *asked)
	}
	s, err := tx.Q.FirstStage(ctx, db.FirstStageParams{WorkspaceID: actor.Workspace, PipelineID: p.ID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Stage{}, ErrPipelineHasNoStages
		}
		return db.Stage{}, fmt.Errorf("read the pipeline's first stage: %w", err)
	}
	return s, nil
}

// takes checks the records a deal of the line names: its organisation (not deleted) and its product
// (of the line, not archived).
func takes(ctx context.Context, tx command.Tx, actor *command.Actor, line uuid.UUID, org *uuid.UUID, m *Motion) error {
	if org != nil && *org != uuid.Nil {
		if err := liveOrganisation(ctx, tx, actor, *org); err != nil {
			return err
		}
	}
	if m.ProductID != nil {
		return liveProduct(ctx, tx, actor, *m.ProductID, line)
	}
	return nil
}

// UpdateDealInput is the input of deal.update: the fields given change.
type UpdateDealInput struct {
	DealID            uuid.UUID      `json:"dealId"`
	Title             *string        `json:"title,omitempty" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	OrganisationID    *uuid.UUID     `json:"organisationId,omitempty" doc:"The nil id 00000000-0000-0000-0000-000000000000 removes the organisation"`
	OwnerID           *uuid.UUID     `json:"ownerId,omitempty" doc:"A member with access to the line (a user id); the nil id removes the owner"`
	Currency          money.Code     `json:"currency,omitempty" doc:"An ISO 4217 code: every amount of the deal is in it. To one with another number of digits after the point (EUR to JPY), give motion too, with the amounts in it, when the deal holds amounts"`
	ExpectedCloseDate *string        `json:"expectedCloseDate,omitempty" doc:"YYYY-MM-DD; \"\" clears it"`
	Motion            *Motion        `json:"motion,omitempty" doc:"Every motion field: replaces the deal's (a field left out is cleared); the value is computed again"`
	Tags              []string       `json:"tags,omitempty" maxItems:"50" doc:"Every tag ([] removes them all)"`
	Custom            contact.Custom `json:"custom,omitempty" doc:"The custom values that change, by key; null clears one"`
}

// Validate refuses a blank title, a date, tags or currency that are not ones.
func (in UpdateDealInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if in.Title != nil {
		if err := checkTitle(*in.Title); err != nil {
			return err
		}
	}
	if in.ExpectedCloseDate != nil {
		if _, err := parseDate(*in.ExpectedCloseDate); err != nil {
			return command.Invalid(command.CodeInvalidInput, "expectedCloseDate: "+err.Error())
		}
	}
	if in.Currency != "" {
		if _, err := money.ParseCode(string(in.Currency)); err != nil {
			return errUnknownCurrency
		}
	}
	if _, err := tagsOf(in.Tags); err != nil {
		return err
	}
	return nil
}

// UpdateDeal changes a deal's fields and motion fields, computing its value again (If-Match: the
// deal's version; docs/SPEC.md R-3.6.2).
var UpdateDeal = command.Define(command.Info{
	Name: "deal.update", Permission: command.PermData,
	Summary: "Change a deal's title, organisation, owner, currency, expected close date, motion fields, tags or custom values",
}, updateDeal)

func updateDeal(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateDealInput) (UpdatedDeal, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	d, _, err := lockDeal(ctx, tx, actor, in.DealID, false)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	before, err := load(ctx, tx.Q, actor.Workspace, &d)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	if refused := checkCurrencyChange(d.Currency, in.Currency, in.Motion != nil, &before.Motion); refused != nil {
		return UpdatedDeal{}, nil, refused
	}
	motion := before.Motion
	if in.Motion != nil {
		if reasons := in.Motion.Check(before.MotionType); reasons != nil {
			return UpdatedDeal{}, nil, motionRefused(reasons)
		}
		motion = *in.Motion
	}
	val, err := Value(before.MotionType, &motion)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	next := db.UpdateDealParams{
		WorkspaceID: actor.Workspace, ID: d.ID, Title: d.Title, OrganisationID: d.OrganisationID, OwnerID: d.OwnerID,
		ExpectedCloseDate: d.ExpectedCloseDate, Currency: d.Currency, ValueMinor: val.Value, Tags: d.Tags, Custom: d.Custom,
	}
	changes, err := applyFields(ctx, tx, actor, &d, &in, &next)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	if in.Motion != nil {
		taken := motion
		if taken.ProductID != nil && d.ProductID != nil && *taken.ProductID == *d.ProductID {
			taken.ProductID = nil // the product the deal holds stays, even archived; only a new one is checked (docs/assumptions/crm-core.md#a73)
		}
		err = takes(ctx, tx, actor, d.BusinessLineID, nil, &taken)
		if err != nil {
			return UpdatedDeal{}, nil, err
		}
		changes = append(changes, motionChanges(&before.Motion, &motion)...)
	}
	changes = command.AddChange(changes, "valueMinor", d.ValueMinor, val.Value)
	if next.Custom, changes, err = contact.UpdateCustom(ctx, tx, actor, customfield.EntityDeal, &d.BusinessLineID, d.ID, d.Custom, in.Custom, changes); err != nil {
		return UpdatedDeal{}, nil, err //nolint:wrapcheck // wrapped by contact
	}
	if len(changes) > 0 {
		c := columnsOf(&motion)
		next.FeeType, next.FixedFeeMinor, next.RateMinor, next.RateUnit, next.EstimatedUnits = c.feeType, c.fixedFee, c.rate, c.rateUnit, c.estimatedUnits
		next.MonthlyFeeMinor, next.RetainerMonths, next.ExpectedStart = c.monthlyFee, c.retainerMonths, c.expectedStart
		next.ProductID, next.Plan, next.Seats, next.MrrMinor, next.TermMonths = motion.ProductID, c.plan, c.seats, c.mrr, c.termMonths
		next.TrialStart, next.TrialEnd, next.AmountMinor = c.trialStart, c.trialEnd, c.amount
		d, err = tx.Q.UpdateDeal(ctx, next)
		if store.ForeignKeyViolation(err, "") {
			return UpdatedDeal{}, nil, contact.ErrOwnerNotMember // the owner left the workspace meanwhile
		}
		if err != nil {
			return UpdatedDeal{}, nil, fmt.Errorf("update the deal: %w", err)
		}
	}
	out, err := load(ctx, tx.Q, actor.Workspace, &d)
	if err != nil {
		return UpdatedDeal{}, nil, err
	}
	refs := out.refs()
	if before.OrganisationID != nil && (out.OrganisationID == nil || *out.OrganisationID != *before.OrganisationID) {
		refs = append(refs, command.EntityRef{Type: "organisation", ID: *before.OrganisationID})
	}
	return UpdatedDeal{Deal: out, Changes: nonNil(changes)}, refs, nil
}

// checkCurrencyChange refuses a change of the deal's currency (from, to; "" for none) to one with
// another number of digits after the point while the deal holds amounts, unless the motion fields are
// given with it: the stored minor units would otherwise be read at the other currency's scale (EUR
// 1,000.00 becoming JPY 100,000). The refusal names the amounts held. (An assumption, not confirmed:
// docs/assumptions/crm-core.md#a72.)
func checkCurrencyChange(from string, to money.Code, motionGiven bool, m *Motion) error {
	if to == "" || motionGiven || string(to) == from {
		return nil
	}
	fromExp, _ := money.Code(from).Exponent()
	toExp, _ := to.Exponent()
	if fromExp == toExp {
		return nil
	}
	var held []string
	for _, a := range m.amounts() {
		if a.v != nil {
			held = append(held, "motion."+a.name)
		}
	}
	if len(held) == 0 {
		return nil
	}
	return command.Invalid(command.CodeInvalidInput, fmt.Sprintf(
		"currency: %s and %s have different minor units; give motion with %s in %s", from, to, strings.Join(held, ", "), to))
}

// applyFields sets the deal's own fields the input gives in next, answering what changed.
func applyFields(ctx context.Context, tx command.Tx, actor *command.Actor, d *db.Deal, in *UpdateDealInput, next *db.UpdateDealParams) ([]command.Change, error) {
	var changes []command.Change
	if in.Title != nil {
		next.Title = strings.TrimSpace(*in.Title)
		changes = command.AddChange(changes, "title", d.Title, next.Title)
	}
	if in.OrganisationID != nil {
		next.OrganisationID = nil
		if *in.OrganisationID != uuid.Nil {
			if err := liveOrganisation(ctx, tx, actor, *in.OrganisationID); err != nil {
				return nil, err
			}
			next.OrganisationID = in.OrganisationID
		}
		changes = idChange(changes, "organisationId", d.OrganisationID, next.OrganisationID)
	}
	if in.OwnerID != nil {
		owner, err := contact.OwnerOf(ctx, tx, actor, in.OwnerID, &d.BusinessLineID, false)
		if err != nil {
			return nil, err //nolint:wrapcheck // a refusal the caller answers as it is
		}
		next.OwnerID = owner
		changes = idChange(changes, "ownerId", d.OwnerID, owner)
	}
	if in.Currency != "" {
		next.Currency = string(in.Currency)
		changes = command.AddChange(changes, "currency", d.Currency, next.Currency)
	}
	if in.ExpectedCloseDate != nil {
		next.ExpectedCloseDate = dateOf(*in.ExpectedCloseDate)
		changes = command.AddChange(changes, "expectedCloseDate", dateText(d.ExpectedCloseDate), *in.ExpectedCloseDate)
	}
	if in.Tags != nil {
		tags, err := tagsOf(in.Tags)
		if err != nil {
			return nil, err
		}
		next.Tags = tags
		if old := nonNil(d.Tags); !slices.Equal(old, tags) {
			changes = append(changes, command.Change{Field: "tags", From: old, To: tags})
		}
	}
	return changes, nil
}

// motionChanges are the motion fields whose value changed (motion.<field>), as the API shows them.
func motionChanges(before, after *Motion) []command.Change {
	b, a := motionValues(before), motionValues(after)
	var changes []command.Change
	for _, f := range before.fields() {
		if b[f.name] != a[f.name] {
			changes = append(changes, command.Change{Field: "motion." + f.name, From: b[f.name], To: a[f.name]})
		}
	}
	return changes
}

// motionValues are the motion fields by name, each as a comparable value (nil when not set).
func motionValues(m *Motion) map[string]any {
	opt := func(given bool, v func() any) any {
		if !given {
			return nil
		}
		return v()
	}
	return map[string]any{
		"feeType":         opt(m.FeeType != "", func() any { return string(m.FeeType) }),
		"fixedFeeMinor":   opt(m.FixedFeeMinor != nil, func() any { return *m.FixedFeeMinor }),
		"rateMinor":       opt(m.RateMinor != nil, func() any { return *m.RateMinor }),
		"rateUnit":        opt(m.RateUnit != "", func() any { return string(m.RateUnit) }),
		"estimatedUnits":  opt(m.EstimatedUnits != nil, func() any { return plainDecimal(*m.EstimatedUnits).String() }),
		"monthlyFeeMinor": opt(m.MonthlyFeeMinor != nil, func() any { return *m.MonthlyFeeMinor }),
		"retainerMonths":  opt(m.RetainerMonths != nil, func() any { return *m.RetainerMonths }),
		"expectedStart":   opt(m.ExpectedStart != "", func() any { return m.ExpectedStart }),
		"productId":       opt(m.ProductID != nil, func() any { return *m.ProductID }),
		"plan":            opt(m.Plan != "", func() any { return strings.TrimSpace(m.Plan) }),
		"seats":           opt(m.Seats != nil, func() any { return *m.Seats }),
		"mrrMinor":        opt(m.MRRMinor != nil, func() any { return *m.MRRMinor }),
		"termMonths":      opt(m.TermMonths != nil, func() any { return *m.TermMonths }),
		"trialStart":      opt(m.TrialStart != "", func() any { return m.TrialStart }),
		"trialEnd":        opt(m.TrialEnd != "", func() any { return m.TrialEnd }),
		"amountMinor":     opt(m.AmountMinor != nil, func() any { return *m.AmountMinor }),
	}
}

// idChange appends the change of an id field (null for none), when it changed.
func idChange(changes []command.Change, field string, from, to *uuid.UUID) []command.Change {
	f, t := idOrNil(from), idOrNil(to)
	if f == t {
		return changes
	}
	return append(changes, command.Change{Field: field, From: f, To: t})
}

func idOrNil(id *uuid.UUID) any {
	if id == nil {
		return nil
	}
	return *id
}

// nonNil is s, or an empty slice for nil, so the API never answers null for a list.
func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
