package command

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/google/uuid"
)

// Delegation is what the handler of a delegating command (an approval, proposal.approve) hands the
// layer: another command to run in its place, in the same transaction, as another actor (the agent
// whose Proposal it approves, ApprovedBy set). The layer authorises and validates that command again
// for that actor, runs its in-transaction checks and handler at ExpectedVersion, and writes that
// command's event, the run's only one (docs/SPEC.md R-3.12.5).
type Delegation struct {
	Actor           *Actor
	Command         string
	Input           json.RawMessage
	ExpectedVersion *int64
	// Entities are added to the command's event (the proposal).
	Entities []EntityRef
}

// Delegated is what the delegated command did: its event, its output as the event keeps it, and the
// entities the event names.
type Delegated struct {
	EventID  uuid.UUID
	Result   json.RawMessage
	Entities []EntityRef
}

// DelegateHandler finds the command to run in a delegating command's place.
type DelegateHandler[In any] func(ctx context.Context, tx Tx, actor *Actor, in In) (Delegation, error)

// FinishHandler completes a delegating command once the delegated command ran, in the same
// transaction, and answers its output (it records the approval).
type FinishHandler[In, Out any] func(ctx context.Context, tx Tx, actor *Actor, in In, ran Delegated) (Out, error)

// delegating is a command the layer runs by running another (DefineDelegating).
type delegating interface {
	delegate(ctx context.Context, tx Tx, actor *Actor, in any) (Delegation, error)
	finish(ctx context.Context, tx Tx, actor *Actor, in any, ran Delegated) (any, error)
}

// DelegatingDef is a delegating command with typed input and output.
type DelegatingDef[In, Out any] struct {
	*Def[In, Out]
	delegateFn DelegateHandler[In]
	finishFn   FinishHandler[In, Out]
}

// errDelegatingRun: a delegating command's own handler never runs; the layer runs its delegation.
var errDelegatingRun = errors.New("command: a delegating command runs only through the layer's delegation")

// DefineDelegating defines a command that runs another in its place (docs/SPEC.md R-3.12.5): the
// layer runs the outcome of delegate as its delegation's actor, writes that command's event (the run's
// only one) and then calls finish. It panics as Define does.
func DefineDelegating[In, Out any](info Info, delegate DelegateHandler[In], finish FinishHandler[In, Out]) *DelegatingDef[In, Out] {
	if delegate == nil || finish == nil {
		panic(fmt.Sprintf("command %s: no delegation", info.Name))
	}
	def := Define(info, func(context.Context, Tx, *Actor, In) (Out, []EntityRef, error) {
		var zero Out
		return zero, nil, errDelegatingRun
	})
	return &DelegatingDef[In, Out]{Def: def, delegateFn: delegate, finishFn: finish}
}

func (d *DelegatingDef[In, Out]) typed(in any) (In, error) {
	typed, ok := in.(In)
	if !ok {
		return typed, fmt.Errorf("command %s: input is %T, want %s", d.info.Name, in, reflect.TypeFor[In]())
	}
	return typed, nil
}

func (d *DelegatingDef[In, Out]) delegate(ctx context.Context, tx Tx, actor *Actor, in any) (Delegation, error) {
	typed, err := d.typed(in)
	if err != nil {
		return Delegation{}, err
	}
	return d.delegateFn(ctx, tx, actor.clone(), typed)
}

func (d *DelegatingDef[In, Out]) finish(ctx context.Context, tx Tx, actor *Actor, in any, ran Delegated) (any, error) {
	typed, err := d.typed(in)
	if err != nil {
		return nil, err
	}
	return d.finishFn(ctx, tx, actor.clone(), typed, ran)
}

// errInvalidDelegation: a delegation the layer cannot run, a bug of the delegating command.
var errInvalidDelegation = errors.New("command: invalid delegation")

// runDelegated runs a delegating command in its transaction: its delegation's command, authorised,
// validated and checked again for the delegation's actor, with that command's one event; then finish.
func (l *Layer) runDelegated(ctx context.Context, tx Tx, actor *Actor, dc delegating, cmd Command, in any, inputJSON []byte, key *keyParams) (Result, error) {
	if override, err := l.runTxChecks(ctx, tx, actor, cmd.Info(), in); err != nil || override != nil {
		return Result{}, errors.Join(err, overrideOf(override))
	}
	d, err := dc.delegate(ctx, tx, actor, in)
	if err != nil {
		return Result{}, err
	}
	switch {
	case d.Actor == nil || d.Actor.Workspace != actor.Workspace:
		return Result{}, fmt.Errorf("%w: an actor of another workspace", errInvalidDelegation)
	case d.Actor.Kind != ActorAgent || d.Actor.ApprovedBy == nil || *d.Actor.ApprovedBy != actor.ID:
		return Result{}, fmt.Errorf("%w: not an agent's run approved by %s", errInvalidDelegation, actor.Kind)
	}
	inner, ok := l.registry.Lookup(d.Command)
	if !ok {
		return Result{}, ErrUnknownCommand.WithDetail("no command is named " + d.Command)
	}
	if _, nested := inner.(delegating); nested {
		return Result{}, fmt.Errorf("%w: %s delegates too", errInvalidDelegation, d.Command)
	}
	agent := d.Actor.clone()
	innerIn, err := decodeInput(inner, d.Input)
	if err != nil {
		return Result{}, err
	}
	if verr := agent.validate(); verr != nil {
		return Result{}, verr
	}
	if _, err = l.authorise(ctx, agent, inner, innerIn); err != nil {
		return Result{}, err
	}
	release, err := inner.slot(ctx)
	if err != nil {
		return Result{}, err
	}
	defer release()
	ran, err := l.runInner(ctx, tx, agent, inner, innerIn, &d)
	if err != nil {
		return Result{}, err
	}
	out, err := dc.finish(ctx, tx, actor, in, ran)
	if err != nil {
		return Result{}, err
	}
	rec, err := encodeRecord(in, inputJSON, out, ran.Entities)
	if err != nil {
		return Result{}, err
	}
	if key.key != "" {
		if err := storeKey(ctx, tx.Q, key, cmd.Info().Name, ran.EventID, rec, false); err != nil {
			return Result{}, err
		}
	}
	return Result{Output: out, Entities: ran.Entities, EventID: ran.EventID}, nil
}

// runInner runs the delegated command as the agent: its in-transaction checks, its handler at the
// delegation's version, and its event naming the delegation's entities too.
func (l *Layer) runInner(ctx context.Context, tx Tx, agent *Actor, inner Command, in any, d *Delegation) (Delegated, error) {
	info := inner.Info()
	inputJSON, err := json.Marshal(in)
	if err != nil {
		return Delegated{}, fmt.Errorf("command %s: encode the input: %w", info.Name, err)
	}
	override, err := l.runTxChecks(ctx, tx, agent, info, in)
	if err != nil || override != nil {
		return Delegated{}, errors.Join(err, overrideOf(override))
	}
	run := tx
	run.expectedVersion = d.ExpectedVersion
	out, refs, err := inner.run(ctx, run, agent, in)
	if err != nil {
		return Delegated{}, err
	}
	refs = DedupeRefs(append(NonNil(refs), d.Entities...))
	rec, err := encodeRecord(in, inputJSON, out, refs)
	if err != nil {
		return Delegated{}, err
	}
	eventID, err := writeEvent(ctx, tx, agent, info.Name, rec, refs)
	if err != nil {
		return Delegated{}, err
	}
	return Delegated{EventID: eventID, Result: rec.output, Entities: refs}, nil
}

// overrideOf is the error of an outreach override recorded for a run that cannot carry one (a
// delegating command or its delegation), nil without one.
func overrideOf(o *outreachOverrideRecord) error {
	if o == nil {
		return nil
	}
	return fmt.Errorf("%w: a delegated run carries no override", errInvalidOverride)
}

// decodeInput decodes a stored input into the command's input type.
func decodeInput(cmd Command, raw json.RawMessage) (any, error) {
	v := reflect.New(cmd.InputType())
	if err := json.Unmarshal(raw, v.Interface()); err != nil {
		return nil, fmt.Errorf("command %s: decode the stored input: %w", cmd.Info().Name, err)
	}
	return v.Elem().Interface(), nil
}
