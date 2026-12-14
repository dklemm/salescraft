package app

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
)

type pingInput struct{}

type pingOutput struct{}

// No placeholder command ships: the server's registry holds only real commands, and each is exposed.
func TestCommandsAreMountedUnderV1(t *testing.T) {
	if Commands() == nil {
		t.Fatal("no registry")
	}
	ping := command.Define(command.Info{Name: "test.ping", Permission: command.PermData},
		func(context.Context, command.Tx, *command.Actor, pingInput) (pingOutput, []command.EntityRef, error) {
			return pingOutput{}, nil, nil
		})
	f := newFixture(t)
	f.app.MountCommands(command.NewLayer(nil, command.MustRegistry(ping)), httpapi.Unauthenticated)
	srv := f.server(t)

	resp := do(t, http.MethodPost, srv.URL+httpapi.CommandPathPrefix+"test.ping", nil)
	var p httpapi.Problem
	if err := json.Unmarshal([]byte(resp.Body), &p); err != nil {
		t.Fatalf("body %q: %v", resp.Body, err)
	}
	if resp.StatusCode != http.StatusUnauthorized || p.Code != "unauthenticated" || p.TraceID != traceID(t, resp) {
		t.Errorf("POST without credentials = %d %+v", resp.StatusCode, p)
	}
	// The span is named after the command's route.
	var named bool
	for _, s := range f.spans.Ended() {
		named = named || s.Name() == "POST "+httpapi.CommandPathPrefix+"test.ping"
	}
	if !named {
		t.Error("no span named after the command's route")
	}
}
