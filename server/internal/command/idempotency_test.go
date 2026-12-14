package command_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

func TestReplayReturnsTheStoredResultWithoutASecondEvent(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	opts := command.Options{IdempotencyKey: "key-1"}

	first, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "once"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.layer.Run(t.Context(), actor, "test.create_note", &noteInput{Text: "once"}, opts)
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	if first.Replayed || !again.Replayed {
		t.Errorf("replayed: first %v, again %v; want false, true", first.Replayed, again.Replayed)
	}
	if again.Output != first.Output || again.EventID != first.EventID || len(again.Entities) != 1 || again.Entities[0] != first.Entities[0] {
		t.Errorf("replay = %+v, want the first result %+v", again, first)
	}
	if n := e.count(t, ws, "events"); n != 1 {
		t.Errorf("%d events, want 1", n)
	}
	if n := e.count(t, ws, "test_notes"); n != 1 {
		t.Errorf("%d notes, want 1: the replay ran the handler", n)
	}
}

func TestSameKeyForAnotherRequestIsAConflict(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleOwner)
	opts := command.Options{IdempotencyKey: "key-1"}
	if _, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "a"}, opts); err != nil {
		t.Fatal(err)
	}
	_, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "b"}, opts)
	wantError(t, err, command.ErrIdempotencyKeyReused)
	_, err = e.layer.Run(t.Context(), actor, "test.change_settings", settingsInput{}, opts)
	wantError(t, err, command.ErrIdempotencyKeyReused)
	if n := e.count(t, ws, "events"); n != 1 {
		t.Errorf("%d events, want 1", n)
	}
}

func TestKeysBelongToTheActor(t *testing.T) {
	e := newEnv(t)
	ws, other := e.newWorkspace(t), e.newWorkspace(t)
	opts := command.Options{IdempotencyKey: "shared"}
	ann, bob := user(ws, command.RoleMember), user(ws, command.RoleMember)
	annAsAgent := *ann
	annAsAgent.Kind = command.ActorAgent
	annElsewhere := *ann
	annElsewhere.Workspace = other
	for _, a := range []*command.Actor{ann, bob, &annAsAgent, &annElsewhere} {
		res, err := e.layer.Run(t.Context(), a, "test.create_note", noteInput{Text: "x"}, opts)
		if err != nil || res.Replayed {
			t.Errorf("actor %s %s in %s: %+v, %v; want a run of its own", a.Kind, a.ID, a.Workspace, res, err)
		}
	}
	if n := e.count(t, ws, "events"); n != 3 {
		t.Errorf("%d events in the workspace, want 3", n)
	}
}

func TestFailedCommandKeepsNoKey(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	opts := command.Options{IdempotencyKey: "retry-me"}
	if _, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: failText}, opts); err == nil {
		t.Fatal("the failing command succeeded")
	}
	// The retry, with the same key and input, runs again (and fails again): nothing was stored.
	if _, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: failText}, opts); err == nil {
		t.Fatal("the retry was answered from a stored result")
	}
	if n := e.count(t, ws, "idempotency_keys"); n != 0 {
		t.Errorf("%d keys stored for failed commands", n)
	}
}

func TestKeysExpireAfter24Hours(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	opts := command.Options{IdempotencyKey: "daily"}
	first, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "a"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	e.clock.now = e.clock.now.Add(command.IdempotencyTTL - time.Second)
	if res, replayErr := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "a"}, opts); replayErr != nil || !res.Replayed {
		t.Fatalf("just before expiry: %+v, %v; want a replay", res, replayErr)
	}
	e.clock.now = e.clock.now.Add(time.Second)
	// Expired: the key is free again, even for another input, and the old row is deleted on insert.
	res, err := e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "b"}, opts)
	if err != nil || res.Replayed || res.EventID == first.EventID {
		t.Fatalf("after expiry: %+v, %v; want a new run", res, err)
	}
	if n := e.count(t, ws, "idempotency_keys"); n != 1 {
		t.Errorf("%d keys, want 1: the expired one is deleted", n)
	}
	if n := e.count(t, ws, "events"); n != 2 {
		t.Errorf("%d events, want 2", n)
	}
}

func TestIdempotencyKeyFormat(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	for _, key := range []string{strings.Repeat("k", 256), "tab\tkey", "ünïcode", "nul\x00"} {
		_, err := e.layer.Run(t.Context(), actor, "test.line_work", lineInput{}, command.Options{IdempotencyKey: key})
		wantError(t, err, command.ErrInvalidIdempotencyKey)
	}
	for _, key := range []string{strings.Repeat("k", 255), "a", "8c0f6c1e-4a3b-7c2d-9e8f-0a1b2c3d4e5f", " ~!"} {
		if _, err := e.layer.Run(t.Context(), actor, "test.line_work", lineInput{}, command.Options{IdempotencyKey: key}); err != nil {
			t.Errorf("key %q: %v", key, err)
		}
	}
}

// Concurrent runs with the same key: exactly one runs, and every caller gets its result.
func TestConcurrentRunsWithTheSameKey(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	const runs = 8
	results := make([]command.Result, runs)
	errs := make([]error, runs)
	var wg sync.WaitGroup
	for i := range runs {
		wg.Go(func() {
			results[i], errs[i] = e.layer.Run(t.Context(), actor, "test.create_note", noteInput{Text: "race"}, command.Options{IdempotencyKey: "race"})
		})
	}
	wg.Wait()
	ran := 0
	for i := range runs {
		if errs[i] != nil {
			t.Fatalf("run %d: %v", i, errs[i])
		}
		if !results[i].Replayed {
			ran++
		}
		if results[i].EventID != results[0].EventID || results[i].Output != results[0].Output {
			t.Errorf("run %d = %+v, run 0 = %+v; want the same result", i, results[i], results[0])
		}
	}
	if ran != 1 {
		t.Errorf("%d runs were not replays, want 1", ran)
	}
	if n := e.count(t, ws, "events"); n != 1 {
		t.Errorf("%d events, want 1", n)
	}
}

// Property: under random retries of random requests, each key runs its command once (one event per
// key whose first run succeeded), every retry with the same input returns the first result, and every
// retry with another input is refused.
func TestRandomRetries(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		ws := e.newWorkspace(t)
		actor := user(ws, command.RoleMember)
		type first struct {
			text string
			res  command.Result
			ok   bool
		}
		firsts := map[string]first{}
		attempts := rapid.IntRange(1, 20).Draw(rt, "attempts")
		for range attempts {
			key := fmt.Sprintf("k%d", rapid.IntRange(0, 4).Draw(rt, "key"))
			text := rapid.SampledFrom([]string{"a", "b", failText}).Draw(rt, "text")
			res, err := e.layer.Run(context.Background(), actor, "test.create_note", noteInput{Text: text}, command.Options{IdempotencyKey: key})
			prev, seen := firsts[key]
			switch {
			case !seen || !prev.ok:
				// No stored result yet: the command runs; a failure stores nothing.
				if (err == nil) != (text != failText) || res.Replayed {
					rt.Fatalf("first run of %s with %q: %+v, %v", key, text, res, err)
				}
				firsts[key] = first{text: text, res: res, ok: err == nil}
			case text == prev.text:
				if err != nil || !res.Replayed || res.EventID != prev.res.EventID || res.Output != prev.res.Output {
					rt.Fatalf("retry of %s: %+v, %v; want the first result %+v", key, res, err, prev.res)
				}
			default:
				wantError(rt, err, command.ErrIdempotencyKeyReused)
			}
		}
		stored := 0
		for _, f := range firsts {
			if f.ok {
				stored++
			}
		}
		if got := e.count(rt, ws, "events"); got != stored {
			rt.Fatalf("%d events, want %d (one per key that ran successfully)", got, stored)
		}
	})
}

// The stored result is decoded into the command's output type, whatever the request looked like.
func TestReplayDecodesTheOutputType(t *testing.T) {
	e := newEnv(t)
	ws := e.newWorkspace(t)
	actor := user(ws, command.RoleMember)
	id := uuid.Must(uuid.NewV7())
	opts := command.Options{IdempotencyKey: "line"}
	for range 2 {
		res, err := e.layer.Run(t.Context(), actor, "test.line_work", lineInput{BusinessLine: id}, opts)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := res.Output.(emptyOutput); !ok {
			t.Errorf("output is %T, want emptyOutput", res.Output)
		}
	}
}
