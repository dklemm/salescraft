package outreach

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// RuleSet is a rule set the CRM ships.
type RuleSet struct {
	Key         string `json:"key"`
	Version     int    `json:"version"`
	Description string `json:"description"`
}

// Rules are the outreach rules in force in a workspace (outreach.rules).
type Rules struct {
	RuleSet RuleSet `json:"ruleSet" doc:"The rule set the workspace uses"`
	Rules   []Rule  `json:"rules" nullable:"false" doc:"The rule set's rules in their order, then the workspace's by key. Each denies; an outreach no rule denies is allowed"`
}

// ChannelEligibility is what the rules say about an outreach on one channel.
type ChannelEligibility struct {
	Channel     command.Channel `json:"channel" enum:"email,phone,linkedin,sms"`
	Outcome     string          `json:"outcome" enum:"allowed,denied"`
	Overridable bool            `json:"overridable" doc:"Whether a person may override every rule that denies it, with a written reason (agents never may); true when allowed"`
	Denials     []Denial        `json:"denials" nullable:"false" doc:"The rules that deny it, each rule and country once; empty when allowed"`
}

// Eligibility is whether the rules let a business line reach a person or an organisation, per
// channel, and the facts they decided on (outreach.eligibility).
type Eligibility struct {
	BusinessLineID uuid.UUID            `json:"businessLineId"`
	PersonID       *uuid.UUID           `json:"personId,omitempty"`
	OrganisationID *uuid.UUID           `json:"organisationId,omitempty"`
	Countries      []string             `json:"countries" nullable:"false" doc:"The jurisdiction candidates (ISO 3166-1 alpha-2); the stricter rule wins. Empty: unknown, which counts as unverified"`
	CountrySource  CountrySource        `json:"countrySource" enum:"record,email_domain,unknown" doc:"record: the person's and their organisations' countries (an organisation's own); email_domain: none is known, so the TLDs of their email addresses (an organisation's web domains); unknown: neither"`
	Standings      []Standing           `json:"standings" nullable:"false" doc:"The contact bases and statuses the rules decided on"`
	Channels       []ChannelEligibility `json:"channels" nullable:"false" doc:"Every channel, in order"`
}

// Reader runs the outreach rules' queries: everyone with data access, agents too, may read them, so
// that agents see what is allowed before they act (§3.14 "Visible before acting").
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errors.New("outreach: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermData) {
		return command.ErrForbidden
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) })
	if err != nil {
		if expected, ok := errors.AsType[*command.Error](err); ok {
			return expected
		}
		return fmt.Errorf("outreach: read: %w", err)
	}
	return nil
}

// Rules are the rules in force in the actor's workspace: its rule set's, then its own.
func (r *Reader) Rules(ctx context.Context, actor *command.Actor) (Rules, error) {
	var out Rules
	err := r.read(ctx, actor, func(q *db.Queries) error {
		set, err := q.OutreachRuleSet(ctx)
		if err != nil {
			return fmt.Errorf("the rule set: %w", err)
		}
		out.RuleSet = RuleSet{Key: set.Key, Version: int(set.Version), Description: set.Description}
		seeded, err := q.ListOutreachRules(ctx, db.ListOutreachRulesParams{RuleSet: set.Key, Version: set.Version})
		if err != nil {
			return fmt.Errorf("the rule set's rules: %w", err)
		}
		own, err := q.ListOutreachWorkspaceRules(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("the workspace's rules: %w", err)
		}
		out.Rules = make([]Rule, 0, len(seeded)+len(own))
		for i := range seeded {
			out.Rules = append(out.Rules, seededRule(&seeded[i]))
		}
		for i := range own {
			out.Rules = append(out.Rules, workspaceRule(&own[i]))
		}
		return nil
	})
	return out, err
}

// VerifiedCountries are the countries the actor's workspace verified, by code.
func (r *Reader) VerifiedCountries(ctx context.Context, actor *command.Actor) ([]VerifiedCountry, error) {
	var out []VerifiedCountry
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListOutreachVerifiedCountries(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("the verified countries: %w", err)
		}
		out = make([]VerifiedCountry, len(rows))
		for i := range rows {
			out[i] = verifiedFrom(&rows[i])
		}
		return nil
	})
	return out, err
}

// EligibilityQuery names whom eligibility is asked about: exactly one of a person and an
// organisation, for a business line.
type EligibilityQuery struct {
	BusinessLine uuid.UUID
	Subject      Subject
}

// Eligibility is what the rules say about the line reaching the subject on every channel. A line the
// actor may not work in is command.ErrLineForbidden, one not of the workspace
// pipeline.ErrBusinessLineNotFound; a subject that is none, or both, command.Invalid; an unknown or
// deleted one contact.ErrPersonNotFound or contact.ErrOrganisationNotFound.
func (r *Reader) Eligibility(ctx context.Context, actor *command.Actor, in EligibilityQuery) (Eligibility, error) {
	if (in.Subject.Person == nil) == (in.Subject.Organisation == nil) {
		return Eligibility{}, command.Invalid(command.CodeInvalidInput, "give exactly one of person and organisation")
	}
	if actor != nil && !actor.CanAccessLine(in.BusinessLine) {
		return Eligibility{}, command.ErrLineForbidden.WithDetail("you have no access to business line " + in.BusinessLine.String())
	}
	var out Eligibility
	err := r.read(ctx, actor, func(q *db.Queries) error {
		exists, err := q.OutreachBusinessLineExists(ctx, db.OutreachBusinessLineExistsParams{WorkspaceID: actor.Workspace, ID: in.BusinessLine})
		if err != nil {
			return fmt.Errorf("the business line: %w", err)
		}
		if !exists {
			return pipeline.ErrBusinessLineNotFound
		}
		out, err = eligibility(ctx, q, actor.Workspace, in.BusinessLine, in.Subject)
		return err
	})
	return out, err
}

// eligibility is what the rules say about the line reaching the subject on every channel.
func eligibility(ctx context.Context, q *db.Queries, workspace, line uuid.UUID, s Subject) (Eligibility, error) {
	out := Eligibility{BusinessLineID: line, PersonID: s.Person, OrganisationID: s.Organisation}
	facts, err := Collect(ctx, q, workspace, line, s)
	if err != nil {
		return Eligibility{}, err
	}
	out.Countries, out.CountrySource, out.Standings = facts.Countries, facts.Source, facts.Standings
	out.Channels = make([]ChannelEligibility, 0, len(command.Channels))
	for _, ch := range command.Channels {
		d, err := Decide(ctx, q, &facts, ch)
		if err != nil {
			return Eligibility{}, err
		}
		out.Channels = append(out.Channels, channelOf(&d))
	}
	return out, nil
}

// channelOf is the decision as the API shows it for its channel.
func channelOf(d *Decision) ChannelEligibility {
	e := ChannelEligibility{Channel: d.Channel, Outcome: string(OutcomeAllowed), Overridable: d.Overridable(), Denials: d.Denials}
	if !d.Allowed() {
		e.Outcome = string(OutcomeDenied)
	}
	return e
}

// gone reports whether err says the subject is unknown or deleted: it has no eligibility.
func gone(err error) bool {
	return errors.Is(err, contact.ErrPersonNotFound) || errors.Is(err, contact.ErrOrganisationNotFound)
}

// InLines is what the rules say about each business line the actor may work in, in use (not
// archived), by name, reaching the subject (R-3.14.5): what a person's or an organisation's page shows
// before anyone acts. A deleted or unknown subject has none (nil).
func (r *Reader) InLines(ctx context.Context, actor *command.Actor, s Subject) ([]Eligibility, error) {
	if (s.Person == nil) == (s.Organisation == nil) {
		return nil, errSubject
	}
	var out []Eligibility
	err := r.read(ctx, actor, func(q *db.Queries) error {
		lines, err := q.ListBusinessLines(ctx, db.ListBusinessLinesParams{WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList()})
		if err != nil {
			return fmt.Errorf("the business lines: %w", err)
		}
		out = make([]Eligibility, 0, len(lines))
		for i := range lines {
			e, err := eligibility(ctx, q, actor.Workspace, lines[i].ID, s)
			if gone(err) {
				out = nil
				return nil
			}
			if err != nil {
				return err
			}
			out = append(out, e)
		}
		return nil
	})
	return out, err
}

// OnChannel is what the rules say about the line reaching each subject on the channel, in the order
// of the subjects (R-3.14.5): what a prospect list's members show. A deleted or unknown subject has
// none (nil). A line the actor may not work in is command.ErrLineForbidden.
func (r *Reader) OnChannel(ctx context.Context, actor *command.Actor, line uuid.UUID, channel command.Channel, subjects []Subject) ([]*ChannelEligibility, error) {
	if actor != nil && !actor.CanAccessLine(line) {
		return nil, command.ErrLineForbidden.WithDetail("you have no access to business line " + line.String())
	}
	out := make([]*ChannelEligibility, len(subjects))
	err := r.read(ctx, actor, func(q *db.Queries) error {
		// The facts of every subject at once; members with the same facts (one organisation's people,
		// often) are decided once.
		all, err := CollectAll(ctx, q, actor.Workspace, line, subjects)
		if err != nil {
			return err
		}
		decided := map[string]*ChannelEligibility{}
		for i, facts := range all {
			if facts == nil {
				continue
			}
			key := factsKey(facts)
			if e, ok := decided[key]; ok {
				out[i] = e
				continue
			}
			d, err := Decide(ctx, q, facts, channel)
			if err != nil {
				return err
			}
			e := channelOf(&d)
			decided[key], out[i] = &e, &e
		}
		return nil
	})
	return out, err
}

// factsKey identifies the facts a decision is made on: the candidates and the standings' bases and
// statuses (whose relationship they are changes no decision).
func factsKey(f *Facts) string {
	var b strings.Builder
	b.WriteString(strings.Join(f.Countries, ","))
	for _, s := range f.Standings {
		b.WriteString("|" + string(s.Basis) + "/" + string(s.Status))
	}
	return b.String()
}
