package workspace_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/workspace"
)

// SortLines is the same set of lines, sorted, each once, and never nil, whatever it is given (nil,
// empty, repeats); it leaves its input as it was.
func TestSortLinesProperty(t *testing.T) {
	pool := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	rapid.Check(t, func(rt *rapid.T) {
		var ids []uuid.UUID
		if rapid.Bool().Draw(rt, "nil") {
			ids = nil
		} else {
			ids = rapid.SliceOfN(rapid.SampledFrom(pool), 0, 8).Draw(rt, "ids")
		}
		before := slices.Clone(ids)
		got := workspace.SortLines(ids)
		if got == nil {
			rt.Fatalf("SortLines(%v) is nil", ids)
		}
		if !slices.Equal(ids, before) {
			rt.Fatalf("the input changed: %v, was %v", ids, before)
		}
		for i := 1; i < len(got); i++ {
			if slices.Compare(got[i-1][:], got[i][:]) >= 0 {
				rt.Fatalf("%v is not sorted without repeats", got)
			}
		}
		for _, id := range ids {
			if !slices.Contains(got, id) {
				rt.Fatalf("%s is missing from %v", id, got)
			}
		}
		for _, id := range got {
			if !slices.Contains(ids, id) {
				rt.Fatalf("%s was not given", id)
			}
		}
	})
}

// CheckAccess accepts exactly all lines with none chosen, or one to MaxChosenLines chosen lines
// without the nil id: the rule members and agents share.
func TestCheckAccessProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		all := rapid.Bool().Draw(rt, "all")
		n := rapid.SampledFrom([]int{0, 1, 2, workspace.MaxChosenLines, workspace.MaxChosenLines + 1}).Draw(rt, "n")
		lines := make([]uuid.UUID, n)
		for i := range lines {
			lines[i] = uuid.Must(uuid.NewV7())
		}
		withNil := n > 0 && rapid.Bool().Draw(rt, "withNil")
		if withNil {
			lines[rapid.IntRange(0, n-1).Draw(rt, "at")] = uuid.Nil
		}
		want := (all && n == 0) || (!all && n >= 1 && n <= workspace.MaxChosenLines && !withNil)
		if err := workspace.CheckAccess(all, lines); (err == nil) != want {
			rt.Fatalf("CheckAccess(%v, %d lines, nil %v) = %v", all, n, withNil, err)
		}
	})
}
