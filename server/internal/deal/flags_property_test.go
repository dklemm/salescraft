package deal_test

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/deal"
)

// zones are time zones with the awkward cases: daylight saving time changes (some at midnight, some
// by 30 minutes), offsets that are not whole hours, and the extremes of the date line.
var zones = []string{
	"UTC", "Europe/Zurich", "America/New_York", "Australia/Lord_Howe", "Pacific/Chatham", "Asia/Kolkata",
	"America/Havana", "America/Santiago", "Pacific/Kiritimati", "Pacific/Pago_Pago", "Asia/Kathmandu",
}

func zoneGen() *rapid.Generator[*time.Location] {
	return rapid.Custom(func(t *rapid.T) *time.Location {
		loc, err := deal.Zone(rapid.SampledFrom(zones).Draw(t, "zone"))
		if err != nil {
			t.Fatalf("zone: %v", err)
		}
		return loc
	})
}

// instantGen is a moment between 2020 and 2031, to the second.
func instantGen(label string) *rapid.Generator[time.Time] {
	return rapid.Custom(func(t *rapid.T) time.Time {
		return time.Unix(rapid.Int64Range(1_577_836_800, 1_924_991_999).Draw(t, label), 0)
	})
}

// rank orders the states an open activity passes through as time goes on.
func rank(d deal.Due) int {
	switch d {
	case deal.DueUpcoming:
		return 0
	case deal.DueToday:
		return 1
	case deal.DueOverdue:
		return 2
	default:
		return 3
	}
}

// R-3.7.6: an open activity is upcoming, then due today, then overdue, never back, whether it is due on
// a day or at a time, in any zone; a done one is done.
func TestDueMovesOnlyForward(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc := zoneGen().Draw(t, "loc")
		due := instantGen("due").Draw(t, "due")
		day := deal.DayOf(due, time.UTC)
		now1 := instantGen("now1").Draw(t, "now1")
		now2 := now1.Add(time.Duration(rapid.Int64Range(0, 400*24*3600).Draw(t, "later")) * time.Second)
		for _, c := range []struct{ day, at *time.Time }{{&day, nil}, {nil, &due}} {
			a, b := deal.DueOf(c.day, c.at, false, now1, loc), deal.DueOf(c.day, c.at, false, now2, loc)
			if rank(a) > rank(b) || rank(b) > 2 {
				t.Fatalf("due went from %s at %v to %s at %v", a, now1, b, now2)
			}
			if d := deal.DueOf(c.day, c.at, true, now1, loc); d != deal.DueDone {
				t.Fatalf("a done activity is %s", d)
			}
		}
	})
}

// R-3.7.6: an activity due on a day is due today exactly on that calendar day of the reader's zone,
// overdue after it and upcoming before it.
func TestDueOnADayIsTheReadersDay(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc := zoneGen().Draw(t, "loc")
		now := instantGen("now").Draw(t, "now")
		shift := rapid.IntRange(-3, 3).Draw(t, "shift")
		y, m, d := now.In(loc).Date()
		day := time.Date(y, m, d+shift, 0, 0, 0, 0, time.UTC)
		want := deal.DueToday
		switch {
		case shift < 0:
			want = deal.DueOverdue
		case shift > 0:
			want = deal.DueUpcoming
		}
		if got := deal.DueOf(&day, nil, false, now, loc); got != want {
			t.Fatalf("due on %s, now %v in %s: %s, want %s", day.Format(time.DateOnly), now.In(loc), loc, got, want)
		}
	})
}

// A day whose midnight does not exist begins when its clocks start: Havana moved from 00:00 CST to
// 01:00 CDT on 2020-03-08, so that day began at 05:00 UTC (found by the property below).
func TestStartOfNextDayWithoutMidnight(t *testing.T) {
	havana, err := time.LoadLocation("America/Havana")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2020, 3, 7, 5, 0, 0, 0, time.UTC) // 00:00 on 7 March in Havana
	want := time.Date(2020, 3, 8, 5, 0, 0, 0, time.UTC)
	if got := deal.StartOfNextDay(now, havana); !got.Equal(want) {
		t.Fatalf("StartOfNextDay = %v, want %v (01:00 CDT on 8 March)", got, want)
	}
}

// R-3.7.6: an activity due at a time is overdue once that time has passed, due today while it is
// still ahead on the reader's calendar day, and upcoming from the next day's start on.
func TestDueAtATimeIsTheReadersDay(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc := zoneGen().Draw(t, "loc")
		now := instantGen("now").Draw(t, "now")
		next := deal.StartOfNextDay(now, loc)
		if !next.After(now) || next.Sub(now) > 26*time.Hour {
			t.Fatalf("the next day starts %v after %v", next.Sub(now), now)
		}
		if nd := deal.DayOf(next, loc); deal.DaysBetween(deal.DayOf(now, loc), nd) != 1 {
			t.Fatalf("the next day of %v in %s starts on %v", now, loc, nd)
		}
		at := now.Add(time.Duration(rapid.Int64Range(-48*3600, 48*3600).Draw(t, "offset")) * time.Second)
		want := deal.DueUpcoming
		switch {
		case at.Before(now):
			want = deal.DueOverdue
		case at.Before(next) && deal.DayOf(at, loc).Equal(deal.DayOf(now, loc)):
			want = deal.DueToday
		}
		if got := deal.DueOf(nil, &at, false, now, loc); got != want {
			t.Fatalf("due at %v, now %v in %s: %s, want %s", at.In(loc), now.In(loc), loc, got, want)
		}
	})
}

// R-3.6.11: the days a deal has been idle are calendar days of the reader's zone: none on the day it
// was touched, never negative, one more for each day after, whatever daylight saving time does.
func TestIdleDaysCountCalendarDays(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc := zoneGen().Draw(t, "loc")
		touched := instantGen("touched").Draw(t, "touched")
		if n := deal.IdleDays(touched, touched, loc); n != 0 {
			t.Fatalf("idle %d days on the day it was touched", n)
		}
		if n := deal.IdleDays(touched, touched.Add(-time.Hour*30), loc); n != 0 {
			t.Fatalf("idle %d days before it was touched", n)
		}
		days := rapid.IntRange(0, 400).Draw(t, "days")
		later := touched.In(loc).AddDate(0, 0, days)
		if n := deal.IdleDays(touched, later, loc); n != days {
			t.Fatalf("touched %v, now %v in %s: idle %d days, want %d", touched.In(loc), later, loc, n, days)
		}
	})
}

// R-3.6.11 (docs/assumptions/crm-core.md#a1): an open deal rots once it has been idle for its stage's
// threshold; a deal that is closed, deleted or in a stage without a threshold never does; once rotting
// it stays so as time goes on, and a later touch never makes it rot.
func TestRotting(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc := zoneGen().Draw(t, "loc")
		touched := instantGen("touched").Draw(t, "touched")
		now := touched.Add(time.Duration(rapid.Int64Range(0, 400*24*3600).Draw(t, "since")) * time.Second)
		threshold := rapid.IntRange(0, 365).Draw(t, "threshold")
		open := rapid.Bool().Draw(t, "open")
		got := deal.Rotting(open, threshold, touched, now, loc)
		if want := open && threshold > 0 && deal.IdleDays(touched, now, loc) >= threshold; got != want {
			t.Fatalf("rotting %v, want %v (idle %d, threshold %d, open %v)", got, want, deal.IdleDays(touched, now, loc), threshold, open)
		}
		if got && !deal.Rotting(open, threshold, touched, now.Add(time.Hour*24*7), loc) {
			t.Fatal("a rotting deal stopped rotting as time went on")
		}
		retouched := touched.Add(time.Duration(rapid.Int64Range(0, int64(now.Sub(touched)/time.Second)).Draw(t, "retouch")) * time.Second)
		if !got && deal.Rotting(open, threshold, retouched, now, loc) {
			t.Fatal("a later touch made the deal rot")
		}
	})
}

// R-3.6.11: an open deal is flagged for its next activity exactly when it has no open activity.
func TestNextActivityMissing(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		open, n := rapid.Bool().Draw(t, "open"), rapid.IntRange(0, 5).Draw(t, "activities")
		if got := deal.NextActivityMissing(open, n); got != (open && n == 0) {
			t.Fatalf("missing %v for open %v with %d activities", got, open, n)
		}
	})
}

// R-3.6.11: the examples across the change to summer time in Zurich (2026-03-29, 02:00 → 03:00): a
// deal touched late on the Saturday is idle one day on the Sunday, a day of 23 hours.
func TestFlagsAcrossDaylightSavingTime(t *testing.T) {
	zurich, err := deal.Zone("Europe/Zurich")
	if err != nil {
		t.Fatal(err)
	}
	touched := time.Date(2026, 3, 28, 23, 30, 0, 0, zurich)
	sunday := time.Date(2026, 3, 29, 23, 59, 0, 0, zurich)
	if n := deal.IdleDays(touched, sunday, zurich); n != 1 {
		t.Errorf("idle %d days, want 1", n)
	}
	if !deal.Rotting(true, 1, touched, sunday, zurich) || deal.Rotting(true, 2, touched, sunday, zurich) {
		t.Error("rotting after one day of 23 hours: want for a threshold of 1, not of 2")
	}
	if next := deal.StartOfNextDay(time.Date(2026, 3, 29, 0, 30, 0, 0, zurich), zurich); !next.Equal(time.Date(2026, 3, 30, 0, 0, 0, 0, zurich)) || next.Sub(time.Date(2026, 3, 29, 0, 0, 0, 0, zurich)) != 23*time.Hour {
		t.Errorf("the day after 2026-03-29 starts %v", next)
	}
	// In UTC it is already Sunday for a reader in Auckland: their activity due on the Sunday is today.
	auckland, err := deal.Zone("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, 3, 28, 12, 0, 0, 0, time.UTC)
	if got := deal.DueOf(&day, nil, false, now, auckland); got != deal.DueToday {
		t.Errorf("in Auckland: %s, want today", got)
	}
	if got := deal.DueOf(&day, nil, false, now, time.UTC); got != deal.DueUpcoming {
		t.Errorf("in UTC: %s, want upcoming", got)
	}
}

// R-3.7.6: a reader's time zone is an IANA name, UTC when none is given; the server's own ("Local")
// and anything else are refused.
func TestZone(t *testing.T) {
	if loc, err := deal.Zone(""); err != nil || loc != time.UTC {
		t.Errorf("no zone: %v %v", loc, err)
	}
	for _, name := range zones {
		if loc, err := deal.Zone(name); err != nil || loc.String() != name {
			t.Errorf("%s: %v %v", name, loc, err)
		}
	}
	for _, name := range []string{"Local", "Mars/Olympus", "../etc/passwd", "europe/zurich ", "+02:00"} {
		if _, err := deal.Zone(name); !errors.Is(err, deal.ErrUnknownZone) {
			t.Errorf("%q: %v, want ErrUnknownZone", name, err)
		}
	}
}
