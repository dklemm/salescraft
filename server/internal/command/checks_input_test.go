package command_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// CheckName accepts exactly the names that are not blank and at most maxLen characters once their
// surrounding spaces are dropped, counted in characters, not bytes.
func TestCheckName(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		maxLen := rapid.IntRange(1, 20).Draw(rt, "max")
		name := rapid.StringOf(rapid.SampledFrom([]rune{' ', '\t', 'a', 'ü', '漢'})).Draw(rt, "name")
		trimmed := strings.TrimSpace(name)
		err := command.CheckName("the name", name, maxLen)
		want := trimmed != "" && utf8.RuneCountInString(trimmed) <= maxLen
		if (err == nil) != want {
			rt.Fatalf("CheckName(%q, %d) = %v", name, maxLen, err)
		}
		if err != nil && !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")) {
			rt.Fatalf("CheckName(%q, %d) = %v, want invalid_input", name, maxLen, err)
		}
	})
}

type versionInput struct {
	Current int64 `json:"current"`
}

// checkRecordVersion is a command whose record is at the version its input names.
var checkRecordVersion = command.Define(command.Info{Name: "test.check_version", Permission: command.PermData, Summary: "Check a version"},
	func(_ context.Context, tx command.Tx, _ *command.Actor, in versionInput) (noteOutput, []command.EntityRef, error) {
		return noteOutput{Version: in.Current}, nil, tx.CheckExpectedVersion(in.Current)
	})

// CheckExpectedVersion refuses only a caller that sent a version other than the record's.
func TestCheckExpectedVersion(t *testing.T) {
	e := newEnv(t)
	layer := command.NewLayer(e.store, command.MustRegistry(checkRecordVersion))
	actor := user(e.newWorkspace(t), command.RoleMember)
	three, four := int64(3), int64(4)
	for _, c := range []struct {
		expected *int64
		conflict bool
	}{{nil, false}, {&three, false}, {&four, true}} {
		_, err := layer.Run(t.Context(), actor, "test.check_version", versionInput{Current: 3}, command.Options{ExpectedVersion: c.expected})
		if errors.Is(err, command.ErrConflict) != c.conflict || (!c.conflict && err != nil) {
			t.Errorf("expected %v: %v", c.expected, err)
		}
	}
}
