package command_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
)

type abortInput struct {
	Code     string `json:"code"`     // the SQLSTATE the run is aborted with
	Failures int64  `json:"failures"` // how many runs are aborted before one succeeds
}

// abortingNote writes a note, then has Postgres raise the input's SQLSTATE in the first Failures
// runs, as Postgres does to the transaction it picks to break a deadlock. attempts counts the runs.
func abortingNote(attempts *atomic.Int64) command.Command {
	return command.Define(command.Info{Name: "test.aborting_note", Permission: command.PermData, Summary: "Write a note, aborted at first"},
		func(ctx context.Context, tx command.Tx, _ *command.Actor, in abortInput) (noteOutput, []command.EntityRef, error) {
			n := attempts.Add(1)
			id := uuid.Must(uuid.NewV7())
			if _, err := tx.SQL.Exec(ctx, "INSERT INTO test_notes (workspace_id, id, text) VALUES (app_current_workspace(), $1, 'x')", id); err != nil {
				return noteOutput{}, nil, err
			}
			if n <= in.Failures {
				raise := fmt.Sprintf("DO $$ BEGIN RAISE EXCEPTION 'aborted' USING ERRCODE = '%s'; END $$", in.Code)
				if _, err := tx.SQL.Exec(ctx, raise); err != nil {
					return noteOutput{}, nil, fmt.Errorf("write the note: %w", err)
				}
			}
			return noteOutput{ID: id, Text: "x", Version: 1}, []command.EntityRef{{Type: "note", ID: id}}, nil
		})
}

// A run Postgres aborts as a deadlock victim (40P01) or for a serialization failure (40001) rolled back
// everything, so the layer runs it again, up to three times; the fourth abort, and any other error,
// is returned as it is. Only the run that commits leaves its note and its one event.
func TestTransientAbortsAreRetried(t *testing.T) {
	e := newEnv(t)
	var attempts atomic.Int64
	layer := command.NewLayer(e.store, command.MustRegistry(abortingNote(&attempts)))
	for _, tc := range []struct {
		code     string
		failures int64
		retried  bool // whether the command commits in the end
		runs     int64
	}{
		{"40P01", 1, true, 2},
		{"40001", 3, true, 4},
		{"40P01", 4, false, 4},
		{"23505", 1, false, 1},
	} {
		t.Run(fmt.Sprintf("%s×%d", tc.code, tc.failures), func(t *testing.T) {
			ws := e.newWorkspace(t)
			attempts.Store(0)
			_, err := layer.Run(t.Context(), user(ws, command.RoleMember), "test.aborting_note",
				abortInput{Code: tc.code, Failures: tc.failures}, command.Options{})
			if got := attempts.Load(); got != tc.runs {
				t.Errorf("%d runs, want %d", got, tc.runs)
			}
			wantRows := 0
			if tc.retried {
				wantRows = 1
				if err != nil {
					t.Fatalf("run: %v", err)
				}
			} else if err == nil || store.Transient(err) != (tc.code != "23505") {
				t.Fatalf("run = %v, want the abort's error", err)
			}
			if n := e.count(t, ws, "test_notes"); n != wantRows {
				t.Errorf("%d notes, want %d", n, wantRows)
			}
			if n := e.count(t, ws, "events"); n != wantRows {
				t.Errorf("%d events, want %d", n, wantRows)
			}
		})
	}
}
