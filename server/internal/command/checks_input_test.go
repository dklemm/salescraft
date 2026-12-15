package command_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// HasControl finds any control character; HasNonTextControl the same but tabs and line breaks, so
// it never finds one HasControl does not.
func TestHasControl(t *testing.T) {
	for s, want := range map[string][2]bool{
		"plain text":    {false, false},
		"Zürich 東京":     {false, false},
		"two\nlines":    {true, false},
		"a\ttab\r\n":    {true, false},
		"a\x00NUL":      {true, true},
		"bell\a":        {true, true},
		"del\x7f":       {true, true},
		"c1 \u0085 nel": {true, true},
	} {
		if got := [2]bool{command.HasControl(s), command.HasNonTextControl(s)}; got != want {
			t.Errorf("%q: %v, want %v", s, got, want)
		}
	}
	rapid.Check(t, func(rt *rapid.T) {
		s := rapid.String().Draw(rt, "s")
		if command.HasNonTextControl(s) && !command.HasControl(s) {
			rt.Fatalf("%q: a non-text control that is not a control", s)
		}
		if !command.HasControl(s) && strings.ContainsAny(s, "\x00\n\t") {
			rt.Fatalf("%q: a control missed", s)
		}
	})
}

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

// CheckLine accepts exactly the one-line texts CheckName accepts that hold no control character and
// are UTF-8; CheckText exactly the texts of at most maxLen characters that hold no control character
// but tabs and line breaks and are UTF-8. Both refuse with invalid_input (review finding
// server-inbound duplication, 2026-12-15: one rule for activity and prospect).
func TestCheckLineAndText(t *testing.T) {
	invalid := command.Invalid(command.CodeInvalidInput, "")
	rapid.Check(t, func(rt *rapid.T) {
		maxLen := rapid.IntRange(1, 20).Draw(rt, "max")
		s := rapid.OneOf(
			rapid.StringOf(rapid.SampledFrom([]rune{' ', '\t', '\n', '\r', 0, 0x85, 'a', 'ü', '漢'})),
			rapid.Just("a\xffb"), // not UTF-8
		).Draw(rt, "s")
		lineErr := command.CheckLine("the line", s, maxLen)
		wantLine := command.CheckName("the line", s, maxLen) == nil && !command.HasControl(s) && utf8.ValidString(s)
		if (lineErr == nil) != wantLine || lineErr != nil && !errors.Is(lineErr, invalid) {
			rt.Fatalf("CheckLine(%q, %d) = %v, want ok %v", s, maxLen, lineErr, wantLine)
		}
		textErr := command.CheckText("the text", s, maxLen)
		wantText := utf8.RuneCountInString(s) <= maxLen && !command.HasNonTextControl(s) && utf8.ValidString(s)
		if (textErr == nil) != wantText || textErr != nil && !errors.Is(textErr, invalid) {
			rt.Fatalf("CheckText(%q, %d) = %v, want ok %v", s, maxLen, textErr, wantText)
		}
	})
	for _, s := range []string{"a\xffb", "\xc3"} {
		if command.CheckLine("the line", s, 10) == nil || command.CheckText("the text", s, 10) == nil {
			t.Errorf("%q: not UTF-8, accepted", s)
		}
	}
}

// CheckIDList refuses exactly the lists that name an id twice, and names that id.
func TestCheckIDList(t *testing.T) {
	pool := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	rapid.Check(t, func(rt *rapid.T) {
		ids := rapid.SliceOf(rapid.SampledFrom(pool)).Draw(rt, "ids")
		var repeated *uuid.UUID
		seen := map[uuid.UUID]bool{}
		for _, id := range ids {
			if seen[id] && repeated == nil {
				repeated = &id
			}
			seen[id] = true
		}
		err := command.CheckIDList("theIds", ids)
		switch {
		case repeated == nil && err != nil:
			rt.Fatalf("CheckIDList(%v) = %v, want nil", ids, err)
		case repeated != nil && !errors.Is(err, command.Invalid(command.CodeInvalidInput, "")):
			rt.Fatalf("CheckIDList(%v) = %v, want invalid_input", ids, err)
		case repeated != nil && !strings.Contains(err.Error(), "theIds names "+repeated.String()+" twice"):
			rt.Fatalf("CheckIDList(%v) = %v, want it to name %s", ids, err, repeated)
		}
	})
}

// SameIDs holds for exactly the pairs of lists without repeats that name the same ids, in any
// order.
func TestSameIDs(t *testing.T) {
	pool := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	distinct := rapid.SliceOfDistinct(rapid.SampledFrom(pool), func(id uuid.UUID) uuid.UUID { return id })
	rapid.Check(t, func(rt *rapid.T) {
		a := distinct.Draw(rt, "a")
		b := distinct.Draw(rt, "b")
		inA := map[uuid.UUID]bool{}
		for _, id := range a {
			inA[id] = true
		}
		want := len(a) == len(b)
		for _, id := range b {
			want = want && inA[id]
		}
		if got := command.SameIDs(a, b); got != want {
			rt.Fatalf("SameIDs(%v, %v) = %v, want %v", a, b, got, want)
		}
		shuffled := rapid.Permutation(a).Draw(rt, "shuffled")
		if !command.SameIDs(a, shuffled) {
			rt.Fatalf("SameIDs(%v, %v) = false for a reordering", a, shuffled)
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
