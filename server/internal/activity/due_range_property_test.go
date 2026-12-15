package activity

import (
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/deal"
)

// Property (docs/SPEC.md R-3.7.6, R-3.7.10): the due_key range a due list reads holds every open
// activity of that due state, as DueOf sees it at the moment in the zone, whatever the zone, the
// moment and whether the activity is due on a day (its key the day's start in UTC) or at a time.
func TestDueRangeHoldsTheState(t *testing.T) {
	zones := []string{"UTC", "Pacific/Kiritimati", "Pacific/Pago_Pago", "Pacific/Auckland", "America/Los_Angeles", "Asia/Kathmandu", "Europe/Zurich"}
	rapid.Check(t, func(t *rapid.T) {
		loc, err := deal.Zone(rapid.SampledFrom(zones).Draw(t, "zone"))
		if err != nil {
			t.Fatal(err)
		}
		now := time.Unix(rapid.Int64Range(946684800, 4102444800).Draw(t, "now"), 0).UTC()
		r := &Reader{now: func() time.Time { return now }}
		m := r.at(loc)
		var dueDate, dueAt *time.Time
		var key time.Time
		if rapid.Bool().Draw(t, "onADay") {
			y, mo, d := now.UTC().Date()
			day := time.Date(y, mo, d+rapid.IntRange(-3, 3).Draw(t, "days"), 0, 0, 0, 0, time.UTC)
			dueDate, key = &day, day
		} else {
			at := now.Add(time.Duration(rapid.Int64Range(-72*3600, 72*3600).Draw(t, "seconds")) * time.Second)
			dueAt, key = &at, at
		}
		state := deal.DueOf(dueDate, dueAt, false, now, loc)
		from, until := m.dueRange(state)
		if (from != nil && key.Before(*from)) || (until != nil && !key.Before(*until)) {
			t.Fatalf("%s at %v in %s: key %v out of [%v, %v)", state, now, loc, key, from, until)
		}
		if open, _ := m.dueRange(dueOpen); open != nil {
			t.Fatalf("the open list is bounded from %v", open)
		}
	})
}
