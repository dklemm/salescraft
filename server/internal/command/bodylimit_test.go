package command_test

import (
	"context"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
)

type limitInput struct{}

type limitOutput struct{}

func limitHandler(context.Context, command.Tx, *command.Actor, limitInput) (limitOutput, []command.EntityRef, error) {
	return limitOutput{}, nil, nil
}

// A command's body limit is its MaxBody, else the default 1 MiB; a negative one is a bug, refused
// when the command is defined.
func TestBodyLimit(t *testing.T) {
	for limit, want := range map[int64]int64{0: command.DefaultMaxBody, 7 << 20: 7 << 20, 1: 1} {
		c := command.Define(command.Info{Name: "limit.test", Permission: command.PermData, Summary: "Limit", MaxBody: limit}, limitHandler)
		info := c.Info()
		if got := info.BodyLimit(); got != want {
			t.Errorf("MaxBody %d: limit %d, want %d", limit, got, want)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("a negative MaxBody was accepted")
		}
	}()
	command.Define(command.Info{Name: "limit.test", Permission: command.PermData, Summary: "Limit", MaxBody: -1}, limitHandler)
}
