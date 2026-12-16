package command_test

import (
	"context"
	"errors"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
)

// A command's MaxConcurrent slots: that many runs at once, a further one waits until one ends or its
// context is done; without a limit none waits; a limit below 1 is a bug, refused when the command is
// defined.
func TestMaxConcurrent(t *testing.T) {
	capped := command.Define(command.Info{Name: "limit.test", Permission: command.PermData, Summary: "Limit"}, limitHandler).MaxConcurrent(2)
	first, err := command.Slot(t.Context(), capped)
	if err != nil {
		t.Fatal(err)
	}
	second, err := command.Slot(t.Context(), capped)
	if err != nil {
		t.Fatal(err)
	}
	done, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := command.Slot(done, capped); !errors.Is(err, context.Canceled) {
		t.Fatalf("a third run past the limit: %v, want it to wait until its context is done", err)
	}
	got := make(chan error, 1)
	go func() {
		release, err := command.Slot(t.Context(), capped)
		if err == nil {
			release()
		}
		got <- err
	}()
	first()
	if err := <-got; err != nil {
		t.Fatalf("a run after one ended: %v", err)
	}
	second()

	free := command.Define(command.Info{Name: "limit.test", Permission: command.PermData, Summary: "Limit"}, limitHandler)
	for range 10 {
		if _, err := command.Slot(done, free); err != nil {
			t.Fatalf("without a limit: %v", err)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("a limit of 0 was accepted")
		}
	}()
	command.Define(command.Info{Name: "limit.test", Permission: command.PermData, Summary: "Limit"}, limitHandler).MaxConcurrent(0)
}
