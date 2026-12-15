package command_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

func TestSuccessfulCommandWritesOneEvent(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)

	res, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "hello"}, command.Options{})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	out, ok := res.Output.(noteOutput)
	if !ok || out.Text != "hello" || res.Replayed {
		t.Fatalf("result = %+v", res)
	}
	events := e.events(t, ws)
	if len(events) != 1 {
		t.Fatalf("%d events, want 1", len(events))
	}
	ev := events[0]
	if ev.ID != res.EventID || ev.ActorKind != "user" || ev.ActorID != actor.ID || ev.ApprovedBy != nil ||
		ev.Command != "test.create_note" || ev.OccurredAt.IsZero() {
		t.Errorf("event = %+v", ev)
	}
	if !jsonEqual(t, ev.Arguments, noteInput{Text: "hello"}) {
		t.Errorf("arguments = %s", ev.Arguments)
	}
	if !jsonEqual(t, ev.Result, out) {
		t.Errorf("result = %s", ev.Result)
	}
	if !jsonEqual(t, ev.Entities, []command.EntityRef{{Type: "note", ID: out.ID}}) {
		t.Errorf("entities = %s", ev.Entities)
	}
	if n := e.count(t, ws, "test_notes"); n != 1 {
		t.Errorf("%d notes, want 1", n)
	}
}

func TestFailedCommandRollsBackAndWritesNoEvent(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	_, err := e.layer.Run(t.Context(), user(ws, command.RoleOwner), "test.create_note", noteInput{Text: failText}, command.Options{})
	if !errors.Is(err, errHandlerFailed) {
		t.Fatalf("run = %v, want the handler's error", err)
	}
	if n := e.count(t, ws, "events"); n != 0 {
		t.Errorf("%d events after a failed command, want 0", n)
	}
	if n := e.count(t, ws, "test_notes"); n != 0 {
		t.Errorf("the failed command's note was kept (%d notes)", n)
	}
}

func TestDenialsWriteNoEvent(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	line := uuid.Must(uuid.NewV7())
	restricted := user(ws, command.RoleMember)
	restricted.Lines = command.OnlyLines(uuid.Must(uuid.NewV7()))

	cases := []struct {
		name  string
		actor *command.Actor
		cmd   string
		in    any
		want  *command.Error
	}{
		{"member changing settings", user(ws, command.RoleMember), "test.change_settings", settingsInput{}, command.ErrForbidden},
		{"agent with the owner role changing settings (denylist)", agent(ws, command.RoleOwner), "test.change_settings", settingsInput{}, command.ErrForbidden},
		{"member restricted to another line", restricted, "test.line_work", lineInput{BusinessLine: line}, command.ErrLineForbidden},
		{"unknown command", user(ws, command.RoleOwner), "test.nothing", settingsInput{}, command.ErrUnknownCommand},
		{"input failing Validate", user(ws, command.RoleOwner), "test.set_secret", secretInput{}, command.Invalid("login_required", "")},
		{"input failing Validate with a plain error", user(ws, command.RoleOwner), "test.set_secret", secretInput{Login: "a b"}, command.Invalid("invalid_input", "")},
		{"malformed idempotency key", user(ws, command.RoleOwner), "test.change_settings", settingsInput{}, command.ErrInvalidIdempotencyKey},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			opts := command.Options{}
			if c.want == command.ErrInvalidIdempotencyKey {
				opts.IdempotencyKey = "bad\nkey"
			}
			_, err := e.layer.Run(t.Context(), c.actor, c.cmd, c.in, opts)
			wantError(t, err, c.want)
			var ce *command.Error
			if !errors.As(err, &ce) || ce.Detail == "" {
				t.Errorf("error %v carries no detail", err)
			}
		})
	}
	if n := e.count(t, ws, "events"); n != 0 {
		t.Errorf("%d events after denials, want 0", n)
	}
}

func TestBusinessLineAccess(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	mine, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	member := user(ws, command.RoleMember)
	member.Lines = command.OnlyLines(mine)
	restrictedAgent := agent(ws, command.RoleMember)
	restrictedAgent.Lines = command.OnlyLines(mine)
	admin := user(ws, command.RoleAdmin)
	admin.Lines = command.OnlyLines(mine) // owners and admins always have every line
	allLines := user(ws, command.RoleMember)
	system := &command.Actor{Kind: command.ActorSystem, Workspace: ws}

	for _, c := range []struct {
		name    string
		actor   *command.Actor
		line    uuid.UUID
		allowed bool
	}{
		{"member in their line", member, mine, true},
		{"member in another line", member, other, false},
		{"agent in its line", restrictedAgent, mine, true},
		{"agent in another line", restrictedAgent, other, false},
		{"admin in any line", admin, other, true},
		{"member with all lines", allLines, other, true},
		{"crmd itself", system, other, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := e.layer.Run(t.Context(), c.actor, "test.line_work", lineInput{BusinessLine: c.line}, command.Options{})
			if c.allowed && err != nil {
				t.Errorf("run = %v, want allowed", err)
			}
			if !c.allowed {
				wantError(t, err, command.ErrLineForbidden)
			}
		})
	}
	if n := e.count(t, ws, "events"); n != 5 {
		t.Errorf("%d events, want one per allowed command (5)", n)
	}
}

func TestOptimisticConcurrency(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	res, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "v1"}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	created, ok := res.Output.(noteOutput)
	if !ok {
		t.Fatalf("output is %T", res.Output)
	}
	id := created.ID

	v1 := int64(1)
	if _, err = e.layer.Run(t.Context(), actor, "test.rename_note", &renameInput{ID: id, Text: "v2"}, command.Options{ExpectedVersion: &v1}); err != nil {
		t.Fatalf("rename at the current version: %v", err)
	}
	// A second writer that also read version 1 is refused, and nothing is written.
	_, err = e.layer.Run(t.Context(), actor, "test.rename_note", renameInput{ID: id, Text: "stale"}, command.Options{ExpectedVersion: &v1})
	wantError(t, err, command.ErrConflict)
	if n := e.count(t, ws, "events"); n != 2 {
		t.Errorf("%d events, want 2 (create and the first rename)", n)
	}
	_, err = e.layer.Run(t.Context(), actor, "test.rename_note", renameInput{ID: uuid.Must(uuid.NewV7()), Text: "x"}, command.Options{})
	wantError(t, err, command.NotFound("note_not_found", ""))
}

func TestCheckVersion(t *testing.T) {
	if err := command.CheckVersion(1, nil); err != nil {
		t.Errorf("one row updated: %v", err)
	}
	if err := command.CheckVersion(0, nil); !errors.Is(err, command.ErrConflict) {
		t.Errorf("no row updated: %v, want ErrConflict", err)
	}
	failure := errors.New("db down")
	if err := command.CheckVersion(0, failure); !errors.Is(err, failure) || errors.Is(err, command.ErrConflict) {
		t.Errorf("failed update: %v, want the failure", err)
	}
}

func TestEventRecordsApproverAndEventArguments(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	approver := uuid.Must(uuid.NewV7())
	a := agent(ws, command.RoleMember)
	a.ApprovedBy = &approver

	if _, err := e.layer.Run(t.Context(), a, "test.set_secret", secretInput{Login: "ann", Secret: "hunter2"}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	ev := e.events(t, ws)[0]
	if ev.ActorKind != "agent" || ev.ApprovedBy == nil || *ev.ApprovedBy != approver {
		t.Errorf("event actor %s, approved by %v; want the agent, approved by %s", ev.ActorKind, ev.ApprovedBy, approver)
	}
	if strings.Contains(string(ev.Arguments), "hunter2") || !jsonEqual(t, ev.Arguments, map[string]string{"login": "ann"}) {
		t.Errorf("arguments = %s, want the input's EventArguments", ev.Arguments)
	}
}

func TestRunRefusesBugs(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	valid := user(ws, command.RoleOwner)
	approver := uuid.Must(uuid.NewV7())
	for name, actor := range map[string]command.Actor{
		"no workspace":         {Kind: command.ActorUser, ID: valid.ID, Role: command.RoleOwner},
		"unknown kind":         {Kind: "robot", ID: valid.ID, Workspace: ws, Role: command.RoleOwner},
		"no id":                {Kind: command.ActorUser, Workspace: ws, Role: command.RoleOwner},
		"unknown role":         {Kind: command.ActorUser, ID: valid.ID, Workspace: ws, Role: "boss"},
		"user approved by":     {Kind: command.ActorUser, ID: valid.ID, Workspace: ws, Role: command.RoleOwner, ApprovedBy: &approver},
		"system approved by":   {Kind: command.ActorSystem, Workspace: ws, ApprovedBy: &approver},
		"agent without a role": {Kind: command.ActorAgent, ID: valid.ID, Workspace: ws},
		"zero actor":           {},
		"user without a role":  {Kind: command.ActorUser, ID: valid.ID, Workspace: ws},
	} {
		if _, err := e.layer.Run(t.Context(), &actor, "test.change_settings", settingsInput{}, command.Options{}); err == nil {
			t.Errorf("%s: ran", name)
		} else if _, expected := errors.AsType[*command.Error](err); expected {
			t.Errorf("%s: %v is an expected outcome, want a bug", name, err)
		}
	}
	for name, in := range map[string]any{"another type": noteInput{}, "nil": nil, "nil pointer": (*settingsInput)(nil)} {
		if _, err := e.layer.Run(t.Context(), valid, "test.change_settings", in, command.Options{}); err == nil {
			t.Errorf("input %s: ran", name)
		}
	}
	if n := e.count(t, ws, "events"); n != 0 {
		t.Errorf("%d events, want 0", n)
	}
}

func TestCustomCheckChain(t *testing.T) {
	refuse := &command.Error{Kind: command.KindForbidden, Code: "policy_denied", Detail: "the agent policy denies this"}
	var seen []string
	e := newEnv(t, command.WithChecks(func(_ context.Context, _ *command.Actor, info command.Info, _ any) error {
		seen = append(seen, info.Name)
		if info.Name == "test.change_settings" {
			return refuse
		}
		return nil
	}))
	ws := e.newWorkspace(t)
	// The chain replaced the defaults: a member may now change settings, as far as the chain says.
	if _, err := e.layer.Run(t.Context(), user(ws, command.RoleMember), "test.line_work", lineInput{}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	_, err := e.layer.Run(t.Context(), user(ws, command.RoleOwner), "test.change_settings", settingsInput{}, command.Options{})
	wantError(t, err, refuse)
	if strings.Join(seen, ",") != "test.line_work,test.change_settings" {
		t.Errorf("checks saw %v", seen)
	}
}

// Property: for any sequence of commands, successful, failing and refused ones mixed, the workspace has
// exactly one event per successful command.
func TestEventCountEqualsSuccessfulCommands(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		ws := e.newWorkspace(t)
		line := uuid.Must(uuid.NewV7())
		restricted := user(ws, command.RoleMember)
		restricted.Lines = command.OnlyLines(line)
		var notes []uuid.UUID
		successes := 0
		steps := rapid.IntRange(1, 12).Draw(rt, "steps")
		for i := range steps {
			var (
				actor *command.Actor
				name  string
				in    any
				opts  command.Options
			)
			switch rapid.IntRange(0, 5).Draw(rt, "kind") {
			case 0:
				actor, name, in = user(ws, command.RoleMember), "test.create_note", noteInput{Text: rapid.SampledFrom([]string{"a", "b", failText}).Draw(rt, "text")}
			case 1:
				role := rapid.SampledFrom([]command.Role{command.RoleOwner, command.RoleAdmin, command.RoleMember}).Draw(rt, "role")
				actor, name, in = user(ws, role), "test.change_settings", settingsInput{}
			case 2:
				actor, name = restricted, "test.line_work"
				in = lineInput{BusinessLine: rapid.SampledFrom([]uuid.UUID{line, uuid.Nil}).Draw(rt, "line")}
			case 3:
				if len(notes) == 0 {
					continue
				}
				v := rapid.Int64Range(0, 3).Draw(rt, "version")
				actor, name, opts = user(ws, command.RoleMember), "test.rename_note", command.Options{ExpectedVersion: &v}
				in = renameInput{ID: rapid.SampledFrom(notes).Draw(rt, "note"), Text: "renamed"}
			case 4:
				actor, name, in = agent(ws, command.RoleMember), "test.change_settings", settingsInput{}
			default:
				actor, name, in = agent(ws, command.RoleMember), "test.set_secret", secretInput{Login: rapid.SampledFrom([]string{"ann", "a b", ""}).Draw(rt, "login")}
			}
			res, err := e.layer.Run(context.Background(), actor, name, in, opts)
			if err != nil {
				continue
			}
			successes++
			if out, ok := res.Output.(noteOutput); ok && name == "test.create_note" {
				notes = append(notes, out.ID)
			}
			if got := e.count(rt, ws, "events"); got != successes {
				rt.Fatalf("after step %d: %d events, %d successful commands", i, got, successes)
			}
		}
		if got := e.count(rt, ws, "events"); got != successes {
			rt.Fatalf("%d events, %d successful commands", got, successes)
		}
	})
}

// Handlers cannot write events: only the command layer's own files call the event query, and no
// other code writes to the events table with SQL of its own. The layer's one statement of its own
// (layer.go) writes a dated run's event with its time, which the generated InsertEvent leaves to the
// database (docs/decisions/2026-12-15-demo-data-dated-runs-move-the-transaction-s-timestamps-after.md).
func TestOnlyTheLayerWritesEvents(t *testing.T) {
	allowed := map[string]bool{"layer.go": true}
	ownSQL := 0
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "db" && filepath.Base(filepath.Dir(path)) == "store" {
				return filepath.SkipDir // the generated queries define InsertEvent
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return err
		}
		inCommand := filepath.Base(filepath.Dir(path)) == "command"
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if n.Sel.Name == "InsertEvent" && (!inCommand || !allowed[filepath.Base(path)]) {
					t.Errorf("%s calls InsertEvent: only the command layer writes events", path)
				}
			case *ast.BasicLit:
				if n.Kind == token.STRING && strings.Contains(strings.ToLower(n.Value), "into events") {
					if inCommand && allowed[filepath.Base(path)] {
						ownSQL++
						break
					}
					t.Errorf("%s writes to the events table with its own SQL", path)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if ownSQL > 1 {
		t.Errorf("the layer writes events with %d statements of its own, want at most the dated run's one", ownSQL)
	}
}

// The actor a handler or a check gets is the run's own copy: changing it changes neither the caller's
// actor nor what the event records.
func TestActorIsTheRunsOwnCopy(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	meddle := command.Define(command.Info{Name: "test.meddle", Permission: command.PermData},
		func(_ context.Context, _ command.Tx, actor *command.Actor, _ settingsInput) (emptyOutput, []command.EntityRef, error) {
			actor.ID = uuid.Nil
			actor.Kind = command.ActorSystem
			*actor.ApprovedBy = uuid.Nil
			actor.Lines.Lines[0] = uuid.Nil
			return emptyOutput{}, nil, nil
		})
	layer := command.NewLayer(e.store, command.MustRegistry(meddle), command.WithChecks(
		func(_ context.Context, actor *command.Actor, _ command.Info, _ any) error {
			actor.Workspace = uuid.Nil
			return nil
		}))
	approver, line := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	a := agent(ws, command.RoleMember)
	a.ApprovedBy = &approver
	a.Lines = command.OnlyLines(line)
	before := *a

	if _, err := layer.Run(t.Context(), a, "test.meddle", settingsInput{}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if a.ID != before.ID || a.Kind != before.Kind || *a.ApprovedBy != approver || a.Lines.Lines[0] != line || a.Workspace != ws {
		t.Errorf("the caller's actor changed: %+v", a)
	}
	ev := e.events(t, ws)[0]
	if ev.ActorID != before.ID || ev.ActorKind != "agent" || ev.ApprovedBy == nil || *ev.ApprovedBy != approver {
		t.Errorf("event records the changed actor: %+v", ev)
	}
	if _, err := layer.Run(t.Context(), nil, "test.meddle", settingsInput{}, command.Options{}); err == nil {
		t.Error("ran without an actor")
	}
}
