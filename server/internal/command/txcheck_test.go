package command_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// In-transaction checks (docs/SPEC.md §3.12, R-3.12.1, R-3.12.2; docs/proposals/agents.md §3.1, step
// 01): they run inside the command's tenant transaction, after the idempotency lookup and before the
// handler, in order, the first refusal wins and the transaction rolls back. They read the facts they
// decide on in the snapshot the handler writes in, and may record the outreach rules a person's
// override lifted, which the event keeps beside it.

// txidOutput is the id of the transaction a command ran in.
type txidOutput struct {
	Txid int64 `json:"txid"`
}

// txidNote creates a note and answers the id of the transaction it ran in.
var txidNote = command.Define(command.Info{Name: "test.txid_note", Permission: command.PermData, Summary: "Create a note, tell the transaction"},
	func(ctx context.Context, tx command.Tx, actor *command.Actor, in noteInput) (txidOutput, []command.EntityRef, error) {
		if _, _, err := createNoteHandler(ctx, tx, actor, in); err != nil {
			return txidOutput{}, nil, err
		}
		var id int64
		err := tx.SQL.QueryRow(ctx, "SELECT txid_current()").Scan(&id)
		return txidOutput{Txid: id}, nil, err
	})

// recordingTouch is an outreach command whose handler tries to record an override itself.
var recordingTouch = command.Define(command.Info{Name: "test.recording_touch", Permission: command.PermData, Summary: "Log a touch, badly"},
	func(_ context.Context, tx command.Tx, _ *command.Actor, _ outreachInput) (emptyOutput, []command.EntityRef, error) {
		return emptyOutput{}, nil, tx.RecordOutreachOverride("DACH-cold-email")
	})

func txLayer(e env, checks ...command.TxCheck) *command.Layer {
	reg := command.MustRegistry(createNote, txidNote, changeSettings, outreachCommand("test.touch"), recordingTouch)
	return command.NewLayer(e.store, reg, command.WithTxChecks(checks...))
}

// R-3.12.1: a check runs in the command's own transaction, before the handler: what it reads is in the
// snapshot the handler writes in, and a refusal rolls back, writing nothing.
func TestTxCheckRunsInTheCommandsTransaction(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	var checkTxid int64
	var notesSeen int
	layer := txLayer(e, func(ctx context.Context, tx command.Tx, _ *command.Actor, _ command.Info, in any) error {
		if err := tx.SQL.QueryRow(ctx, "SELECT txid_current()").Scan(&checkTxid); err != nil {
			return err
		}
		if err := tx.SQL.QueryRow(ctx, "SELECT count(*) FROM test_notes").Scan(&notesSeen); err != nil {
			return err
		}
		if n, ok := in.(noteInput); ok && n.Text == "refused" {
			return &command.Error{Kind: command.KindForbidden, Code: "test_refused", Detail: "the check refuses this"}
		}
		return nil
	})
	res, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.txid_note", noteInput{Text: "first"}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if out, ok := res.Output.(txidOutput); !ok || out.Txid != checkTxid || notesSeen != 0 {
		t.Errorf("handler in transaction %+v, check in %d having seen %d notes; want the same transaction, before the note", res.Output, checkTxid, notesSeen)
	}
	_, err = layer.Run(t.Context(), user(ws, command.RoleMember), "test.txid_note", noteInput{Text: "refused"}, command.Options{})
	wantError(t, err, &command.Error{Kind: command.KindForbidden, Code: "test_refused"})
	if notes, events := e.count(t, ws, "test_notes"), e.count(t, ws, "events"); notes != 1 || events != 1 || notesSeen != 1 {
		t.Errorf("%d notes, %d events, the check saw %d; want the refused run to write nothing", notes, events, notesSeen)
	}
}

// Checks run in order and the first refusal wins; they run only after the checks before the
// transaction passed and the input validated.
func TestTxChecksOrderAndPlace(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	var ran []string
	named := func(name string, refuse bool) command.TxCheck {
		return func(context.Context, command.Tx, *command.Actor, command.Info, any) error {
			ran = append(ran, name)
			if refuse {
				return &command.Error{Kind: command.KindForbidden, Code: name}
			}
			return nil
		}
	}
	layer := txLayer(e, named("first", false), named("second", true), named("third", true))
	_, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.create_note", noteInput{Text: "x"}, command.Options{})
	wantError(t, err, &command.Error{Kind: command.KindForbidden, Code: "second"})
	if !slices.Equal(ran, []string{"first", "second"}) {
		t.Errorf("ran %v, want first, then second refusing", ran)
	}

	ran = nil
	_, err = layer.Run(t.Context(), user(ws, command.RoleMember), "test.change_settings", settingsInput{}, command.Options{})
	wantError(t, err, command.ErrForbidden)
	_, err = layer.Run(t.Context(), agent(ws, command.RoleMember), "test.touch", outreachInput{
		BusinessLine: uuid.Must(uuid.NewV7()), Person: new(uuid.Must(uuid.NewV7())), Channel: command.ChannelEmail,
		Override: &command.OutreachOverride{Reason: " "},
	}, command.Options{})
	wantError(t, err, command.Invalid("outreach_override_reason_required", ""))
	if len(ran) != 0 {
		t.Errorf("in-transaction checks ran for refused or invalid commands: %v", ran)
	}
}

// A replay under the idempotency key runs no in-transaction check: the first run passed them.
func TestTxChecksSkipReplays(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	calls := 0
	layer := txLayer(e, func(context.Context, command.Tx, *command.Actor, command.Info, any) error {
		calls++
		return nil
	})
	ann := user(ws, command.RoleMember)
	opts := command.Options{IdempotencyKey: "same"}
	for range 2 {
		if _, err := layer.Run(t.Context(), ann, "test.create_note", noteInput{Text: "once"}, opts); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 || e.count(t, ws, "events") != 1 {
		t.Errorf("%d check runs, %d events; want one of each", calls, e.count(t, ws, "events"))
	}
}

// A check failing (not an *Error) is a failure of the server: the run fails and writes nothing.
func TestTxCheckFailure(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	broken := errors.New("the rule tables are unreadable")
	layer := txLayer(e, func(context.Context, command.Tx, *command.Actor, command.Info, any) error { return broken })
	_, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.create_note", noteInput{Text: "x"}, command.Options{})
	if !errors.Is(err, broken) {
		t.Fatalf("error %v, want the check's failure", err)
	}
	if _, expected := errors.AsType[*command.Error](err); expected {
		t.Errorf("%v is an expected outcome", err)
	}
	if n := e.count(t, ws, "test_notes") + e.count(t, ws, "events"); n != 0 {
		t.Errorf("%d rows written", n)
	}
}

// A check gets its own copy of the actor: what it changes reaches neither the handler nor the event.
func TestTxCheckGetsACopyOfTheActor(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := txLayer(e, func(_ context.Context, _ command.Tx, actor *command.Actor, _ command.Info, _ any) error {
		actor.Kind, actor.ID = command.ActorSystem, uuid.Nil
		return nil
	})
	ann := user(ws, command.RoleMember)
	if _, err := layer.Run(t.Context(), ann, "test.create_note", noteInput{Text: "x"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if ev := e.events(t, ws)[0]; ev.ActorKind != "user" || ev.ActorID != ann.ID {
		t.Errorf("event actor %s %s, want the member", ev.ActorKind, ev.ActorID)
	}
}

// overrides reads the outreach overrides recorded beside the workspace's events.
func (e env) overrides(t *testing.T, ws uuid.UUID) []db.EventOutreachOverride {
	t.Helper()
	var got []db.EventOutreachOverride
	err := e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT workspace_id, event_id, reason, rules FROM event_outreach_overrides ORDER BY event_id")
		if err != nil {
			return err
		}
		got, err = pgx.CollectRows(rows, pgx.RowToStructByPos[db.EventOutreachOverride])
		return err
	})
	if err != nil {
		t.Fatalf("read the overrides: %v", err)
	}
	return got
}

func outreachTouch(reason string) outreachInput {
	in := outreachInput{BusinessLine: uuid.Must(uuid.NewV7()), Person: new(uuid.Must(uuid.NewV7())), Channel: command.ChannelEmail}
	if reason != "" {
		in.Override = &command.OutreachOverride{Reason: reason}
	}
	return in
}

// R-3.12.2: a check that lets a person's outreach command run on their override records the rules it
// lifted; the event keeps them with the override's reason (docs/SPEC.md §3.14), each rule once.
func TestTxCheckRecordsAnOutreachOverride(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	layer := txLayer(e, func(_ context.Context, tx command.Tx, _ *command.Actor, info command.Info, _ any) error {
		if info.Name != "test.touch" {
			return nil
		}
		if err := tx.RecordOutreachOverride("DACH-cold-email"); err != nil {
			return err
		}
		return tx.RecordOutreachOverride("unverified-cold-email", "DACH-cold-email")
	}, func(context.Context, command.Tx, *command.Actor, command.Info, any) error { return nil })
	res, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.touch", outreachTouch("They asked us to email them at the fair"), command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.create_note", noteInput{Text: "plain"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	got := e.overrides(t, ws)
	if len(got) != 1 || got[0].EventID != res.EventID || got[0].Reason != "They asked us to email them at the fair" ||
		!slices.Equal(got[0].Rules, []string{"DACH-cold-email", "unverified-cold-email"}) {
		t.Errorf("overrides %+v, want the touch's reason and its two rules", got)
	}
}

// Recording an override where none can be is a bug of the check, never an expected outcome: for an
// agent (agents are always refused what the rules deny), crmd itself or an integration, for an input
// without an override, with no rule, or from a handler. The run writes nothing.
func TestOutreachOverrideBugs(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	record := func(rules ...string) command.TxCheck {
		return func(_ context.Context, tx command.Tx, _ *command.Actor, _ command.Info, _ any) error {
			return tx.RecordOutreachOverride(rules...)
		}
	}
	line := uuid.Must(uuid.NewV7())
	reasoned := outreachTouch("They asked us to email them")
	reasoned.BusinessLine = line
	cases := map[string]struct {
		layer *command.Layer
		actor *command.Actor
		cmd   string
		in    any
	}{
		"an agent":       {txLayer(e, record("DACH-cold-email")), agent(ws, command.RoleMember), "test.touch", reasoned},
		"crmd itself":    {txLayer(e, record("DACH-cold-email")), &command.Actor{Kind: command.ActorSystem, Workspace: ws}, "test.touch", reasoned},
		"an integration": {txLayer(e, record("DACH-cold-email")), integration(ws, line, "test.touch"), "test.touch", reasoned},
		"no override":    {txLayer(e, record("DACH-cold-email")), user(ws, command.RoleMember), "test.touch", outreachTouch("")},
		"not outreach":   {txLayer(e, record("DACH-cold-email")), user(ws, command.RoleMember), "test.create_note", noteInput{Text: "x"}},
		"no rule":        {txLayer(e, record()), user(ws, command.RoleMember), "test.touch", reasoned},
		"a blank rule":   {txLayer(e, record("DACH-cold-email", "")), user(ws, command.RoleMember), "test.touch", reasoned},
		"from a handler": {txLayer(e), user(ws, command.RoleMember), "test.recording_touch", reasoned},
	}
	for name, c := range cases {
		_, err := c.layer.Run(t.Context(), c.actor, c.cmd, c.in, command.Options{})
		if err == nil {
			t.Errorf("%s: ran", name)
		} else if _, expected := errors.AsType[*command.Error](err); expected {
			t.Errorf("%s: %v is an expected outcome, want a bug", name, err)
		}
	}
	if n := e.count(t, ws, "test_notes") + e.count(t, ws, "events") + e.count(t, ws, "event_outreach_overrides"); n != 0 {
		t.Errorf("%d rows written", n)
	}
}
