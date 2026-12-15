package command_test

import (
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// DedupeRefs keeps the first reference of each type and id, in order, drops every later one, and
// leaves the references it was given as they were.
func TestDedupeRefs(t *testing.T) {
	ids := []uuid.UUID{uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())}
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(0, 12).Draw(rt, "n")
		refs := make([]command.EntityRef, n)
		for i := range refs {
			refs[i] = command.EntityRef{
				Type: rapid.SampledFrom([]string{"lead", "person"}).Draw(rt, "type"),
				ID:   rapid.SampledFrom(ids).Draw(rt, "id"),
				Name: rapid.SampledFrom([]string{"", "x"}).Draw(rt, "name"),
			}
		}
		before := append([]command.EntityRef(nil), refs...)
		got := command.DedupeRefs(refs)
		type key struct {
			typ string
			id  uuid.UUID
		}
		var want []command.EntityRef
		seen := map[key]bool{}
		for _, r := range before {
			if k := (key{r.Type, r.ID}); !seen[k] {
				seen[k] = true
				want = append(want, r)
			}
		}
		if len(got) != len(want) {
			rt.Fatalf("got %d references, want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				rt.Fatalf("reference %d: got %+v, want %+v", i, got[i], want[i])
			}
		}
		for i := range before {
			if refs[i] != before[i] {
				rt.Fatalf("the input changed at %d", i)
			}
		}
	})
}
