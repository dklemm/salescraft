package command_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// An actor's line list is what the queries' line filters take: their lines, a copy, and empty (never
// nil, which a query would read as NULL) for all lines.
func TestLineList(t *testing.T) {
	l1, l2 := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	some := &command.Actor{Lines: command.OnlyLines(l1, l2)}
	got := some.LineList()
	if !slices.Equal(got, []uuid.UUID{l1, l2}) {
		t.Errorf("lines %v", got)
	}
	got[0] = uuid.Nil
	if some.Lines.Lines[0] != l1 {
		t.Error("the list is the actor's own: changing it changed the actor")
	}
	if all := (&command.Actor{Lines: command.AllLines()}).LineList(); all == nil || len(all) != 0 {
		t.Errorf("all lines as %#v", all)
	}
}

// An id change is answered as the API shows ids, null for none, and only when the id changed.
func TestAddIDChange(t *testing.T) {
	a, b := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	aCopy := a
	for _, c := range []struct {
		from, to *uuid.UUID
		want     []command.Change
	}{
		{nil, nil, nil},
		{&a, &aCopy, nil},
		{nil, &a, []command.Change{{Field: "ownerId", From: nil, To: a}}},
		{&a, nil, []command.Change{{Field: "ownerId", From: a, To: nil}}},
		{&a, &b, []command.Change{{Field: "ownerId", From: a, To: b}}},
	} {
		if got := command.AddIDChange(nil, "ownerId", c.from, c.to); !slices.Equal(got, c.want) {
			t.Errorf("%v to %v: %v, want %v", c.from, c.to, got, c.want)
		}
	}
}

// A list the API answers is never null.
func TestNonNil(t *testing.T) {
	if got := command.NonNil[string](nil); got == nil || len(got) != 0 {
		t.Errorf("nil as %#v", got)
	}
	if got := command.NonNil([]int{1, 2}); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("a list as %v", got)
	}
}
