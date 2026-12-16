package command

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// TxCheck is a step of authorisation that decides on stored facts (the outreach rules read a person's
// country and relationship): it runs inside the command's tenant transaction, after the idempotency
// key's lookup and before the handler, so it reads what it decides on in the snapshot the handler
// writes in (docs/SPEC.md §3.12). In-transaction checks run in order, after every Check passed and
// the input validated; the first refusal wins and the transaction rolls back, writing nothing. A
// refusal is an *Error; any other error is a failure of the server. A replayed run (its idempotency
// key's stored result) runs none: the first run passed them.
//
// tx is the run's transaction; besides reading, a check may record what the event keeps of its
// decision (RecordOutreachOverride). It must not write records: that is the handler's.
type TxCheck func(ctx context.Context, tx Tx, actor *Actor, info Info, in any) error

// WithTxChecks sets the in-transaction checks (none by default; the outreach check joins with
// agents/05).
func WithTxChecks(checks ...TxCheck) LayerOption { return func(l *Layer) { l.txChecks = checks } }

// RationaleMaxLength is the most characters an agent's rationale (Options.Rationale) has.
const RationaleMaxLength = 2000

// ErrInvalidRationale refuses a rationale longer than RationaleMaxLength characters, not UTF-8 text, or
// holding a control character other than a tab or a line break.
var ErrInvalidRationale = &Error{
	Kind: KindInvalid, Code: "invalid_rationale",
	Detail: fmt.Sprintf("a rationale is UTF-8 text of at most %d characters, with no control character but tabs and line breaks", RationaleMaxLength),
}

// outreachOverrideRecord is what an event records of an outreach override (docs/SPEC.md §3.14): the
// person's reason and the keys of the rules it lifted.
type outreachOverrideRecord struct {
	Reason string   `json:"reason"`
	Rules  []string `json:"rules"`
}

// checkState is what a run's in-transaction checks recorded for its event.
type checkState struct {
	overridden []string // rule keys, each once, in the order recorded
}

// errNotChecking: RecordOutreachOverride was called outside an in-transaction check (a handler), a bug.
var errNotChecking = errors.New("command: only an in-transaction check records an outreach override")

// errInvalidOverride: an in-transaction check recorded an override the run cannot carry, a bug in the
// check (it must refuse the command instead).
var errInvalidOverride = errors.New("command: invalid outreach override")

// RecordOutreachOverride records, from an in-transaction check that lets an outreach command run on
// the person's override, the keys of the rules it lifted. The layer writes them with the override's
// reason (the input's OutreachOverride) beside the command's event. Only a person holding
// PermOutreachOverride, whose input carries an override, can run on one: recording an override for
// any other run is a bug in the check, and the run fails without writing anything.
func (t Tx) RecordOutreachOverride(rules ...string) error {
	if t.checking == nil {
		return errNotChecking
	}
	if len(rules) == 0 || slices.Contains(rules, "") {
		return fmt.Errorf("%w: no rule named", errInvalidOverride)
	}
	for _, r := range rules {
		if !slices.Contains(t.checking.overridden, r) {
			t.checking.overridden = append(t.checking.overridden, r)
		}
	}
	return nil
}

// runTxChecks runs the in-transaction checks and returns the outreach override they recorded, if any.
func (l *Layer) runTxChecks(ctx context.Context, tx Tx, actor *Actor, info Info, in any) (*outreachOverrideRecord, error) {
	if len(l.txChecks) == 0 {
		return nil, nil //nolint:nilnil // no checks: nothing refused, nothing recorded
	}
	state := &checkState{}
	checking := tx
	checking.checking = state
	for _, check := range l.txChecks {
		if err := check(ctx, checking, actor.clone(), info, in); err != nil {
			return nil, err
		}
	}
	return state.record(actor, info, in)
}

// record is the override the checks recorded, with the input's reason, or nil when they recorded none.
func (s *checkState) record(actor *Actor, info Info, in any) (*outreachOverrideRecord, error) {
	if len(s.overridden) == 0 {
		return nil, nil //nolint:nilnil // no override: the event records none
	}
	if actor.Kind != ActorUser || !Allowed(actor, PermOutreachOverride) {
		return nil, fmt.Errorf("%w: %s runs as a %s, who cannot override", errInvalidOverride, info.Name, actor.Kind)
	}
	o, ok := in.(OutreachOverridden)
	if !ok || o.OutreachOverride() == nil {
		return nil, fmt.Errorf("%w: the input of %s carries no override", errInvalidOverride, info.Name)
	}
	return &outreachOverrideRecord{Reason: o.OutreachOverride().Reason, Rules: slices.Clone(s.overridden)}, nil
}
