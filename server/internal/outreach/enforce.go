package outreach

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
)

// Enforcer is the outreach rules' in-transaction check (docs/SPEC.md R-3.14.4, R-3.12.1): it decides on
// every target of an outreach command (an input implementing command.OutreachScoped) in the command's
// transaction, before its handler, for people and agents alike, and on the propose path and at
// approval too, as every in-transaction check runs there.
type Enforcer struct {
	decisions metric.Int64Counter
}

// NewEnforcer counts its decisions in crm_outreach_decisions_total{rule, outcome, actor_kind} through
// mp (nil: no meter). Rule keys are data the CRM and the admins named, never personal data.
func NewEnforcer(mp metric.MeterProvider) *Enforcer {
	if mp == nil {
		mp = metricnoop.NewMeterProvider()
	}
	meter := mp.Meter("github.com/chaordic-io/crm/server/internal/outreach")
	// The instrument's name is a constant: creating it cannot fail, and a no-op one is kept if it did.
	decisions, _ := meter.Int64Counter("crm_outreach_decisions_total",
		metric.WithDescription("Outreach rule decisions on outreach commands' targets, by rule (none when allowed), outcome (allowed, overridden, denied) and actor kind"))
	return &Enforcer{decisions: decisions}
}

// Check is the command.TxCheck (command.WithTxChecks(e.Check)). For each target in order it share-locks
// the person or organisation reached (a deleted or unknown one is refused as the handler would refuse
// it: person_not_found, person_deleted, …), so the facts it reads stay as they are until the command
// commits, collects the facts and decides:
//
//   - allowed: the next target;
//   - denied, and the actor a person holding outreach_override whose input carries an override, every
//     denying rule overridable: overridden, and the rules it lifted are recorded beside the event;
//   - otherwise (an agent always, whatever its policy or override): the command is refused with 403
//     outreach_denied naming the first denying rule and its reason (command.OutreachRefusal).
//
// Denials are expected outcomes: nothing here logs.
func (e *Enforcer) Check(ctx context.Context, tx command.Tx, actor *command.Actor, _ command.Info, in any) error {
	scoped, ok := in.(command.OutreachScoped)
	if !ok {
		return nil
	}
	override := false
	if o, ok := in.(command.OutreachOverridden); ok {
		override = o.OutreachOverride() != nil
	}
	var lifted []string
	for _, t := range scoped.OutreachTargets() {
		if err := liveTarget(ctx, tx, actor, &t); err != nil {
			return err
		}
		d, err := Check(ctx, tx.Q, actor.Workspace, &t)
		if err != nil {
			return err
		}
		outcome := d.Outcome(actor, override)
		e.count(ctx, &d, outcome, actor)
		switch outcome {
		case OutcomeAllowed:
		case OutcomeOverridden:
			lifted = append(lifted, d.Rules()...)
		default:
			return command.OutreachRefusal(denied(&t, &d)) //nolint:wrapcheck // a new expected outcome, as command.Invalid builds one: nothing to wrap
		}
	}
	if len(lifted) == 0 {
		return nil
	}
	if err := tx.RecordOutreachOverride(lifted...); err != nil {
		return fmt.Errorf("outreach: record the override: %w", err)
	}
	return nil
}

// liveTarget share-locks the person or the organisation the target reaches, which must exist and not
// be deleted.
func liveTarget(ctx context.Context, tx command.Tx, actor *command.Actor, t *command.OutreachTarget) error {
	if t.Person != nil {
		return deal.LivePerson(ctx, tx, actor, *t.Person) //nolint:wrapcheck // the person's refusal, as it is
	}
	return deal.LiveOrganisation(ctx, tx, actor, *t.Organisation) //nolint:wrapcheck // the organisation's refusal, as it is
}

// denied is what the refusal says of the target the decision denies: its first denial names the rule.
func denied(t *command.OutreachTarget, d *Decision) *command.OutreachDenied {
	first := d.Denials[0]
	return &command.OutreachDenied{
		Rule: first.Rule, Rules: d.Rules(), Reason: first.Reason, Channel: t.Channel, Country: first.Country,
		Overridable: d.Overridable(), BusinessLineID: t.BusinessLine, PersonID: t.Person, OrganisationID: t.Organisation,
	}
}

// count adds the decision to crm_outreach_decisions_total: once with rule none when allowed, else once
// per denying rule.
func (e *Enforcer) count(ctx context.Context, d *Decision, outcome Outcome, actor *command.Actor) {
	rules := d.Rules()
	if len(rules) == 0 {
		rules = []string{"none"}
	}
	for _, r := range rules {
		e.decisions.Add(ctx, 1, metric.WithAttributes(
			attribute.String("rule", r), attribute.String("outcome", string(outcome)), attribute.String("actor_kind", string(actor.Kind))))
	}
}
