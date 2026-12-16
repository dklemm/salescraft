package command

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// IdempotencyTTL is how long a command's result is kept for its idempotency key (docs/SPEC.md §3.12).
const IdempotencyTTL = 24 * time.Hour

// Options are the caller's per-run choices.
type Options struct {
	// IdempotencyKey, when set, makes a retry of the same command with the same input by the same
	// actor return the first run's result without running it again, for IdempotencyTTL.
	IdempotencyKey string
	// ExpectedVersion is the version of the record the caller read; handlers that update a versioned
	// record refuse the command with ErrConflict when it has changed since.
	ExpectedVersion *int64
	// Rationale is an agent's reason for the command, at most RationaleMaxLength characters
	// (ErrInvalidRationale beyond): what a person reads on the Proposal it makes (docs/SPEC.md §3.13).
	// A run that makes no Proposal keeps none. A person's override of the outreach rules is not an
	// option but the outreach input's own field (OutreachOverridden), recorded with its arguments.
	Rationale string
}

// Result is what a run returns.
type Result struct {
	// Output is the command's output, of its OutputType.
	Output   any
	Entities []EntityRef
	// EventID is the event the run wrote, or that the first run wrote when Replayed.
	EventID uuid.UUID
	// Replayed is true when the result was stored under the idempotency key and nothing ran.
	Replayed bool
	// Proposed is true when the agent's autonomy policy turned the command into a Proposal: Output is
	// the Proposal, EventID its proposal.create event, and the command has not run (R-3.12.4).
	Proposed bool
}

// Layer runs commands: the only way the server changes data.
type Layer struct {
	store    *store.Store
	registry *Registry
	checks   []Check
	txChecks []TxCheck
	now      func() time.Time
	// dating: the clock dates runs of crmd itself (WithDatedClock); WithClock alone never does.
	dating bool
	dated  datedColumns
	tracer trace.Tracer
}

// LayerOption configures a Layer.
type LayerOption func(*Layer)

// WithChecks replaces the authorisation chain (DefaultChecks).
func WithChecks(checks ...Check) LayerOption { return func(l *Layer) { l.checks = checks } }

// WithClock sets the clock idempotency keys expire by. It dates no run: a layer that also dates runs
// of crmd itself is built with WithDatedClock.
func WithClock(now func() time.Time) LayerOption {
	return func(l *Layer) { l.now, l.dating = now, false }
}

// WithDatedClock sets the layer's clock as WithClock does, and also dates every run of crmd itself
// (actor system) at its time: the run's event, the timestamps the database sets in its transaction
// (now()) and the output's copies of them, and Tx.Now (docs/SPEC.md §3.12). Runs of people and agents
// are dated by the real time whatever the clock says, so no client can backdate a record. Only crmd
// admin seed-demo (internal/demo) builds a layer with it, setting the clock back per command.
func WithDatedClock(now func() time.Time) LayerOption {
	return func(l *Layer) { l.now, l.dating = now, true }
}

// WithTracerProvider traces each run as a span named after the command.
func WithTracerProvider(tp trace.TracerProvider) LayerOption {
	return func(l *Layer) { l.tracer = tp.Tracer("github.com/chaordic-io/crm/server/internal/command") }
}

// NewLayer runs the registry's commands against the store.
func NewLayer(st *store.Store, registry *Registry, opts ...LayerOption) *Layer {
	l := &Layer{
		store:    st,
		registry: registry,
		checks:   DefaultChecks(),
		now:      time.Now,
		tracer:   noop.NewTracerProvider().Tracer(""),
	}
	for _, o := range opts {
		o(l)
	}
	return l
}

// Registry is the layer's commands.
func (l *Layer) Registry() *Registry { return l.registry }

// errKeyRaced: a concurrent run with the same idempotency key committed while this one ran.
var errKeyRaced = errors.New("command: idempotency key taken by a concurrent run")

// Run runs the named command as the actor: authorise (the check chain) → validate → in one tenant
// transaction: the idempotency key's stored result if there is one, otherwise the handler, then
// exactly one event (and the key's result) → commit. A refused or failed command writes nothing.
// input is the command's input type (or a pointer to it). Expected outcomes are *Error; any other
// error is a failure of the server.
func (l *Layer) Run(ctx context.Context, actor *Actor, name string, input any, opts Options) (_ Result, err error) {
	if actor == nil {
		return Result{}, fmt.Errorf("%w: none", errInvalidActor)
	}
	a := actor.clone() // the run's own copy: what the caller does with theirs changes nothing
	ctx, span := l.tracer.Start(ctx, "command "+name, trace.WithAttributes(
		attribute.String("command.name", name), attribute.String("command.actor_kind", string(a.Kind))))
	defer func() {
		var expected *Error
		switch {
		case errors.As(err, &expected):
			span.SetAttributes(attribute.String("command.error_code", expected.Code))
		case err != nil:
			span.RecordError(err)
			span.SetStatus(codes.Error, "command failed")
		}
		span.End()
	}()

	cmd, in, propose, err := l.prepare(ctx, a, name, input, opts)
	if err != nil {
		return Result{}, err
	}
	// A command with a limit (Def.MaxConcurrent) waits for a slot before its transaction begins, so a waiting run holds
	// no connection and no lock.
	release, err := cmd.slot(ctx)
	if err != nil {
		return Result{}, err
	}
	defer release()
	// A run that loses the race for its idempotency key rolls back and runs once more, which then
	// finds the winner's stored result. A run Postgres aborted to break a deadlock (or a serialization
	// failure) rolled back everything it did, so it runs again from the start, up to transientRetries
	// times: commands cannot all lock in one order (a merge finds the records that refer to the merged
	// one only once it holds it, while an update of one of them holds it and share-locks the
	// records its references name), so a cycle is broken by Postgres and resolved here.
	raced, retries := false, 0
	for {
		res, err := l.runTx(ctx, a, cmd, in, opts, propose)
		switch {
		case errors.Is(err, errKeyRaced) && !raced:
			raced = true
		case errors.Is(err, errKeyRaced):
			return Result{}, fmt.Errorf("command %s: %w twice", name, errKeyRaced)
		case store.Transient(err) && retries < transientRetries:
			retries++
			span.AddEvent("command.retry", trace.WithAttributes(attribute.Int("command.retry", retries)))
		default:
			return res, err
		}
	}
}

// transientRetries is how often a run is run again after Postgres aborted it as a deadlock victim or
// for a serialization failure, before its error is returned.
const transientRetries = 3

// prepare finds the command, checks the input's type and runs the checks that need no transaction.
// propose is true when the agent's autonomy policy turns the command into a Proposal.
func (l *Layer) prepare(ctx context.Context, actor *Actor, name string, input any, opts Options) (_ Command, _ any, propose bool, _ error) {
	if err := actor.validate(); err != nil {
		return nil, nil, false, err
	}
	cmd, ok := l.registry.Lookup(name)
	if !ok {
		return nil, nil, false, ErrUnknownCommand.WithDetail("no command is named " + name)
	}
	in, err := inputValue(cmd, input)
	if err != nil {
		return nil, nil, false, err
	}
	if opts.IdempotencyKey != "" && !validKey(opts.IdempotencyKey) {
		return nil, nil, false, ErrInvalidIdempotencyKey
	}
	// A rationale is text of several lines: a control character other than a tab or a line break (a
	// NUL, which Postgres cannot store) is refused with the rest.
	if !utf8.ValidString(opts.Rationale) || utf8.RuneCountInString(opts.Rationale) > RationaleMaxLength || HasNonTextControl(opts.Rationale) {
		return nil, nil, false, ErrInvalidRationale
	}
	if propose, err = l.authorise(ctx, actor, cmd, in); err != nil {
		return nil, nil, false, err
	}
	if _, offLog := in.(EventArguments); propose && offLog {
		// An input the command keeps off the event log (a file's personal data, a secret) would wait in
		// the proposal, shown to every reader and out of erasure's reach: such a command is never
		// proposed (R-3.12.4; assumed 2026-12-16, not confirmed; docs/assumptions/agents.md#a28).
		return nil, nil, false, ErrProposeInstead.WithDetail(name + " keeps its input off the event log, so it cannot wait as a proposal: " +
			"a person runs it, or the agent's policy sets it to auto")
	}
	return cmd, in, propose, nil
}

// authorise runs the check chain and validates the input. A check's ErrProposeInstead for an agent
// (its autonomy policy) does not refuse the command: the remaining checks and the validation still
// run, and propose tells the caller to make it a Proposal (R-3.12.4).
func (l *Layer) authorise(ctx context.Context, actor *Actor, cmd Command, in any) (propose bool, _ error) {
	info := cmd.Info()
	if _, ok := in.(PeopleOnly); ok && actor.Kind != ActorUser {
		return false, ErrForbidden.WithDetail(info.Name + " is for people only: a person runs it themselves; agents and integrations may not")
	}
	for _, check := range l.checks {
		err := check(ctx, actor.clone(), info, in)
		if errors.Is(err, ErrProposeInstead) && actor.Kind == ActorAgent && actor.ApprovedBy == nil {
			propose = true
			continue
		}
		if err != nil {
			return false, err
		}
	}
	if err := checkOutreachInput(in); err != nil {
		return false, err
	}
	if v, ok := in.(Validator); ok {
		if err := v.Validate(); err != nil {
			if expected, ok := errors.AsType[*Error](err); ok {
				return false, expected
			}
			return false, Invalid(CodeInvalidInput, err.Error())
		}
	}
	if err := checkOutreachTargets(in); err != nil {
		return false, fmt.Errorf("command %s: %w", info.Name, err)
	}
	return propose, nil
}

// inputValue returns input as the command's input type, dereferencing a pointer to it.
func inputValue(cmd Command, input any) (any, error) {
	want := cmd.InputType()
	v := reflect.ValueOf(input)
	if v.IsValid() && v.Kind() == reflect.Pointer && v.Type().Elem() == want && !v.IsNil() {
		return v.Elem().Interface(), nil
	}
	if v.IsValid() && v.Type() == want {
		return input, nil
	}
	return nil, fmt.Errorf("command %s: input is %T, want %s", cmd.Info().Name, input, want)
}

// validKey: 1 to 255 printable ASCII characters (what an HTTP header carries without encoding).
func validKey(k string) bool {
	if len(k) > 255 {
		return false
	}
	for i := range len(k) {
		if k[i] < 0x20 || k[i] > 0x7e {
			return false
		}
	}
	return k != ""
}

// requestHash identifies a request under an idempotency key: the command and its input.
func requestHash(name string, inputJSON []byte) []byte {
	h := sha256.New()
	h.Write([]byte(name))
	h.Write([]byte{0})
	h.Write(inputJSON)
	return h.Sum(nil)
}

func (l *Layer) runTx(ctx context.Context, actor *Actor, cmd Command, in any, opts Options, propose bool) (Result, error) {
	info := cmd.Info()
	inputJSON, err := json.Marshal(in)
	if err != nil {
		return Result{}, fmt.Errorf("command %s: encode the input: %w", info.Name, err)
	}
	now := l.now()
	key := &keyParams{actor: actor, key: opts.IdempotencyKey, hash: requestHash(info.Name, inputJSON), now: now}
	var at time.Time // zero: the run is not dated
	if l.dating && actor.Kind == ActorSystem {
		at = now.Truncate(time.Microsecond) // what a timestamptz keeps
	}

	var res Result
	err = l.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, tx pgx.Tx) error {
		var txErr error
		t := Tx{Q: q, SQL: tx, expectedVersion: opts.ExpectedVersion, now: at}
		if key.key != "" {
			stored, found, lookErr := lookupKey(ctx, q, cmd, key)
			if lookErr != nil || found {
				res = stored
				return lookErr
			}
		}
		if dc, ok := cmd.(delegating); ok {
			res, txErr = l.runDelegated(ctx, t, actor, dc, cmd, in, inputJSON, key)
		} else if propose {
			res, txErr = l.propose(ctx, t, actor, cmd, in, inputJSON, key, opts)
		} else {
			res, txErr = l.inTx(ctx, t, actor, cmd, in, inputJSON, key)
		}
		return txErr
	})
	if err != nil {
		return Result{}, fmt.Errorf("command %s: %w", info.Name, err)
	}
	return res, nil
}

// inTx is the part of a run inside its transaction once no result is stored under its idempotency
// key: the in-transaction checks, the handler, the dating of what it wrote (a dated run: Tx.now set),
// the event (with the outreach override the checks recorded) and the key's result.
func (l *Layer) inTx(ctx context.Context, tx Tx, actor *Actor, cmd Command, in any, inputJSON []byte, key *keyParams) (Result, error) {
	override, err := l.runTxChecks(ctx, tx, actor, cmd.Info(), in)
	if err != nil {
		return Result{}, err
	}
	out, refs, err := cmd.run(ctx, tx, actor, in)
	if err != nil {
		return Result{}, err
	}
	if !tx.now.IsZero() {
		if out, err = l.date(ctx, tx, cmd, out); err != nil {
			return Result{}, err
		}
	}
	if refs == nil {
		refs = []EntityRef{}
	}
	rec, err := encodeRecord(in, inputJSON, out, refs)
	if err != nil {
		return Result{}, err
	}
	res := Result{Output: out, Entities: refs}
	if res.EventID, err = writeEvent(ctx, tx, actor, cmd.Info().Name, rec, refs); err != nil {
		return Result{}, err
	}
	if override != nil {
		err = tx.Q.InsertEventOutreachOverride(ctx, db.InsertEventOutreachOverrideParams{
			WorkspaceID: actor.Workspace, EventID: res.EventID, Reason: override.Reason, Rules: override.Rules,
		})
		if err != nil {
			return Result{}, fmt.Errorf("write the event's outreach override: %w", err)
		}
	}
	if key.key != "" {
		if err := storeKey(ctx, tx.Q, key, cmd.Info().Name, res.EventID, rec, false); err != nil {
			return Result{}, err
		}
	}
	return res, nil
}

// record is a run's arguments, output and entities as JSON, as the event and the idempotency key keep them.
type record struct {
	arguments, output, entities []byte
}

// encodeRecord encodes the run. The event's arguments are the input, or what the input's
// EventArguments returns; the output kept (the event's result and the idempotency key's) is the
// output, or what the output's EventResult returns, which must be of the output's own type.
func encodeRecord(in any, inputJSON []byte, out any, refs []EntityRef) (record, error) {
	rec := record{arguments: inputJSON}
	var err error
	if ea, ok := in.(EventArguments); ok {
		if rec.arguments, err = json.Marshal(ea.EventArguments()); err != nil {
			return record{}, fmt.Errorf("encode the event's arguments: %w", err)
		}
	}
	kept := out
	if er, ok := out.(EventResult); ok {
		kept = er.EventResult()
		if got, want := reflect.TypeOf(kept), reflect.TypeOf(out); got != want {
			return record{}, fmt.Errorf("the output's EventResult is %v, want %v", got, want)
		}
	}
	if rec.output, err = json.Marshal(kept); err != nil {
		return record{}, fmt.Errorf("encode the output: %w", err)
	}
	if rec.entities, err = json.Marshal(refs); err != nil {
		return record{}, fmt.Errorf("encode the entities: %w", err)
	}
	return rec, nil
}

// writeEvent inserts the command's one event, occurred now or, for a dated run, at its time, and the
// business lines of its entities.
func writeEvent(ctx context.Context, tx Tx, actor *Actor, name string, rec record, refs []EntityRef) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("event id: %w", err)
	}
	q := tx.Q
	err = q.InsertEvent(ctx, db.InsertEventParams{
		WorkspaceID: actor.Workspace, ID: id, ActorKind: string(actor.Kind), ActorID: actor.ID,
		ApprovedBy: actor.ApprovedBy, Command: name, Arguments: rec.arguments, Entities: rec.entities, Result: rec.output,
		OccurredAt: tx.DatedAt(),
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("write the event: %w", err)
	}
	if lines := linesOf(refs); len(lines) > 0 {
		err = q.InsertEventLines(ctx, db.InsertEventLinesParams{WorkspaceID: actor.Workspace, EventID: id, Lines: lines})
		if err != nil {
			return uuid.Nil, fmt.Errorf("write the event's business lines: %w", err)
		}
	}
	return id, nil
}

// linesOf is the business lines the entities belong to.
func linesOf(refs []EntityRef) []uuid.UUID {
	var lines []uuid.UUID
	for _, r := range refs {
		if r.BusinessLine != nil {
			lines = append(lines, *r.BusinessLine)
		}
	}
	return lines
}
