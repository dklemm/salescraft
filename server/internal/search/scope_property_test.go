package search_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
)

// Property (docs/SPEC.md R-2.6, R-3.3.9): a member restricted to some lines finds exactly the
// matching deals of their lines, never one of another line; people and organisations belong to the
// whole workspace, so they find them whatever lines their relationships are with.
func TestSearchLineScopeProperty(t *testing.T) {
	e := newEnv(t)
	rapid.Check(t, func(rt *rapid.T) {
		ws, owner := e.newWorkspace(rt)
		n := rapid.IntRange(2, 3).Draw(rt, "lines")
		lines, pipes := make([]uuid.UUID, n), make([]uuid.UUID, n)
		for i := range lines {
			lines[i], pipes[i] = e.lineWithPipeline(rt, owner, "Line "+uuid.NewString())
		}
		visible := rapid.SliceOfNDistinct(rapid.SampledFrom(lines), 1, n-1, rapid.ID).Draw(rt, "visible")
		member := e.member(rt, ws, command.RoleMember, visible...)

		// At most PerKind deals match, so every match fits in one answer.
		want := []uuid.UUID{}
		for range rapid.IntRange(0, 5).Draw(rt, "deals") {
			i := rapid.IntRange(0, n-1).Draw(rt, "line")
			d := mustRun[deal.Deal](rt, e, owner, "deal.create", deal.CreateDealInput{PipelineID: pipes[i], Title: "Zephyr " + uuid.NewString()[:4]})
			if slices.Contains(visible, lines[i]) {
				want = append(want, d.ID)
			}
		}
		p := mustRun[contact.PersonCreated](rt, e, owner, "person.create", contact.CreatePersonInput{Name: "Zephyrine " + uuid.NewString()[:4]}).Person
		line := rapid.SampledFrom(lines).Draw(rt, "person's line")
		mustRun[contact.Relationship](rt, e, owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: line, PersonID: &p.ID})

		r := e.find(rt, member, "zephyr")
		got := dealIDs(r)
		for _, d := range r.Deals {
			if !slices.Contains(visible, d.BusinessLineID) {
				rt.Fatalf("the member found deal %s of line %s, which they may not see", d.ID, d.BusinessLineID)
			}
		}
		slices.SortFunc(got, compare)
		slices.SortFunc(want, compare)
		if !slices.Equal(got, want) {
			rt.Fatalf("deals found %v, want %v", got, want)
		}
		if !slices.Contains(personIDs(r), p.ID) {
			rt.Fatalf("the member did not find the person, whose relationship is with %s", line)
		}
		// The owner, with every line, finds every matching deal.
		if all := e.find(rt, owner, "zephyr"); len(all.Deals) < len(want) {
			rt.Fatalf("the owner found %d deals, fewer than the member's %d", len(all.Deals), len(want))
		}
	})
}

func compare(a, b uuid.UUID) int {
	switch {
	case a.String() < b.String():
		return -1
	case a.String() > b.String():
		return 1
	}
	return 0
}
