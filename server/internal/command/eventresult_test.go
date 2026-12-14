package command_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// tokenOutput holds a secret issued once: the event and the idempotency key keep it without the token.
type tokenOutput struct {
	Name  string `json:"name"`
	Token string `json:"token,omitempty"`
}

func (o tokenOutput) EventResult() any { return tokenOutput{Name: o.Name} }

// badTokenOutput's EventResult returns another type: a programming error the layer refuses.
type badTokenOutput struct {
	Token string `json:"token"`
}

func (o badTokenOutput) EventResult() any { return map[string]string{} }

var issueToken = command.Define(command.Info{Name: "test.issue_token", Permission: command.PermData, Summary: "Issue a token"},
	func(_ context.Context, _ command.Tx, _ *command.Actor, in settingsInput) (tokenOutput, []command.EntityRef, error) {
		return tokenOutput{Name: in.Name, Token: "tok-s3cr3t"}, nil, nil
	})

var issueBadToken = command.Define(command.Info{Name: "test.issue_bad_token", Permission: command.PermData, Summary: "Issue a token, badly"},
	func(context.Context, command.Tx, *command.Actor, settingsInput) (badTokenOutput, []command.EntityRef, error) {
		return badTokenOutput{Token: "tok-s3cr3t"}, nil, nil
	})

// An output's secret reaches the caller once and is kept nowhere: not in the event, not under the
// idempotency key, and a replay returns the kept form.
func TestEventResultKeepsSecretsOutOfTheLog(t *testing.T) {
	e := newEnv(t)
	layer := command.NewLayer(e.store, command.MustRegistry(issueToken, issueBadToken))
	ws := e.newWorkspace(t)
	a := user(ws, command.RoleMember)
	opts := command.Options{IdempotencyKey: "issue-1"}

	first, err := layer.Run(t.Context(), a, "test.issue_token", settingsInput{Name: "ci"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if first.Output != (tokenOutput{Name: "ci", Token: "tok-s3cr3t"}) {
		t.Errorf("first output %+v, want the token", first.Output)
	}
	ev := e.events(t, ws)[0]
	if strings.Contains(string(ev.Result), "s3cr3t") || !jsonEqual(t, ev.Result, map[string]string{"name": "ci"}) {
		t.Errorf("event result %s, want the output's EventResult", ev.Result)
	}
	var kept string
	err = e.store.WithTenant(t.Context(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT result::text FROM idempotency_keys").Scan(&kept)
	})
	if err != nil || strings.Contains(kept, "s3cr3t") {
		t.Errorf("idempotency key keeps %s (%v), want no token", kept, err)
	}

	again, err := layer.Run(t.Context(), a, "test.issue_token", settingsInput{Name: "ci"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Replayed || again.Output != (tokenOutput{Name: "ci"}) {
		t.Errorf("replay %+v, want the kept output without the token", again)
	}

	if _, err := layer.Run(t.Context(), a, "test.issue_bad_token", settingsInput{}, command.Options{}); err == nil ||
		!strings.Contains(err.Error(), "EventResult") {
		t.Errorf("an EventResult of another type: %v, want a failure", err)
	}
	if n := e.count(t, ws, "events"); n != 1 {
		t.Errorf("%d events, want 1", n)
	}
}
