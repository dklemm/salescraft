package period_test

import (
	"errors"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/report/period"
)

// zones are the time zones the properties draw from: UTC, ones with daylight saving time at 02:00 or
// 03:00, one with a 30-minute change (Lord Howe), one with a 45-minute offset (Chatham), ones whose
// change skips or repeats midnight (Santiago, Havana, Asunción, Beirut), one that skipped a whole day
// (Apia, 30 December 2011) and ones far from UTC (Kiritimati +14, Pago Pago -11).
var zones = []string{
	"UTC", "Europe/Zurich", "America/New_York", "Pacific/Chatham", "Australia/Lord_Howe", "Asia/Kathmandu",
	"America/Santiago", "America/Havana", "America/Asuncion", "Asia/Beirut", "Pacific/Apia",
	"Pacific/Kiritimati", "Pacific/Pago_Pago", "Asia/Tehran", "Europe/London",
}

func load(t interface{ Fatalf(string, ...any) }, name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("zone %s: %v", name, err)
	}
	return loc
}

func drawZone(t *rapid.T) *time.Location {
	return load(t, rapid.SampledFrom(zones).Draw(t, "zone"))
}

// drawDate is a date from 1990 to 2049.
func drawDate(t *rapid.T, label string) period.Date {
	base := period.Date{Year: 1990, Month: time.January, Day: 1}
	return base.AddDays(rapid.IntRange(0, 60*366).Draw(t, label))
}

func date(s string) period.Date {
	d, err := period.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return d
}

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

// Property: a date's first instant is the first instant whose date in the zone is that date or later:
// the instant a second before it is of an earlier date. A day lasts at most 26 hours (none at all for a
// date a zone skipped).
func TestStartProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc, d := drawZone(t), drawDate(t, "date")
		start := d.Start(loc)
		if got := period.DateOf(start.In(loc)); got.Before(d) {
			t.Fatalf("%s in %s starts at %v, which is %s", d, loc, start, got)
		}
		if got := period.DateOf(start.Add(-time.Second).In(loc)); !got.Before(d) {
			t.Fatalf("%s in %s starts at %v, but a second before is %s already", d, loc, start, got)
		}
		if length := d.AddDays(1).Start(loc).Sub(start); length < 0 || length > 26*time.Hour {
			t.Fatalf("%s in %s lasts %v", d, loc, length)
		}
	})
}

// Property (docs/SPEC.md R-3.16.5): buckets are ordered and contiguous, cover the period exactly (dates and instants), none is
// empty; each begins on a Monday, a first of the month or a first of a quarter's month unless the
// period cuts it, and ends the day before the next one begins; exactly the cut ones are partial.
func TestBucketsProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		loc, from := drawZone(t), drawDate(t, "from")
		to := from.AddDays(rapid.IntRange(0, 5*365-1).Draw(t, "days"))
		p, err := period.New(from, to, loc)
		if err != nil {
			t.Fatalf("period %s to %s: %v", from, to, err)
		}
		iv := rapid.SampledFrom([]period.Interval{period.Week, period.Month, period.Quarter}).Draw(t, "interval")
		bs := p.Buckets(iv)
		if len(bs) == 0 || bs[0].From != from || bs[len(bs)-1].To != to || !bs[0].Start.Equal(p.Start) || !bs[len(bs)-1].End.Equal(p.End) {
			t.Fatalf("%d buckets do not cover %s to %s: %+v", len(bs), from, to, bs)
		}
		for i := range bs {
			b := &bs[i]
			if b.To.Before(b.From) || !b.Start.Equal(b.From.Start(loc)) || !b.End.Equal(b.To.AddDays(1).Start(loc)) {
				t.Fatalf("bucket %d is empty or off its dates: %+v", i, b)
			}
			if i > 0 && (bs[i-1].To.AddDays(1) != b.From || !bs[i-1].End.Equal(b.Start)) {
				t.Fatalf("buckets %d and %d are not contiguous: %+v %+v", i-1, i, bs[i-1], b)
			}
			whole := begins(b.From, iv) && begins(b.To.AddDays(1), iv)
			if b.Partial == whole {
				t.Fatalf("bucket %d %s to %s (%s): partial %v", i, b.From, b.To, iv, b.Partial)
			}
			if i > 0 && !begins(b.From, iv) || i < len(bs)-1 && !begins(b.To.AddDays(1), iv) {
				t.Fatalf("an inner bucket %d does not follow the %s: %s to %s", i, iv, b.From, b.To)
			}
		}
	})
}

// begins reports whether a week (Monday), month or quarter begins on the date.
func begins(d period.Date, iv period.Interval) bool {
	switch iv {
	case period.Week:
		return d.Weekday() == time.Monday
	case period.Month:
		return d.Day == 1
	default:
		return d.Day == 1 && (d.Month-1)%3 == 0
	}
}

// Golden quarters, their instants worked out from each zone's offsets: Zurich (CET +1, CEST +2 from
// 28 March 2027), New York (EST -5, EDT -4 from 14 March 2027), Chatham (+13:45 until 4 April 2027,
// then +12:45).
func TestGoldenQuarters(t *testing.T) {
	for _, c := range []struct {
		zone, day  string
		from, to   string
		start, end string
	}{
		// 1 January 00:00 CET is 31 December 23:00 UTC; 1 April 00:00 CEST is 31 March 22:00 UTC.
		{"Europe/Zurich", "2027-02-14", "2027-01-01", "2027-03-31", "2026-12-31T23:00:00Z", "2027-03-31T22:00:00Z"},
		// 1 January 00:00 EST is 05:00 UTC; 1 April 00:00 EDT is 04:00 UTC.
		{"America/New_York", "2027-03-31", "2027-01-01", "2027-03-31", "2027-01-01T05:00:00Z", "2027-04-01T04:00:00Z"},
		// 1 January 00:00 +13:45 is 31 December 10:15 UTC; 1 April 00:00 +13:45 is 31 March 10:15 UTC.
		{"Pacific/Chatham", "2027-01-01", "2027-01-01", "2027-03-31", "2026-12-31T10:15:00Z", "2027-03-31T10:15:00Z"},
		// 1 April 00:00 +13:45 is 31 March 10:15 UTC; 1 July 00:00 +12:45 is 30 June 11:15 UTC.
		{"Pacific/Chatham", "2027-06-30", "2027-04-01", "2027-06-30", "2027-03-31T10:15:00Z", "2027-06-30T11:15:00Z"},
	} {
		q := period.QuarterOf(date(c.day), load(t, c.zone))
		if q.From != date(c.from) || q.To != date(c.to) || !q.Start.Equal(utc(c.start)) || !q.End.Equal(utc(c.end)) {
			t.Errorf("%s in %s: %s to %s, [%v, %v); want %s to %s, [%s, %s)", c.day, c.zone, q.From, q.To,
				q.Start.UTC(), q.End.UTC(), c.from, c.to, c.start, c.end)
		}
	}
}

// A day across a change of offset stays one day, of 23 or 25 hours; from = to is that one day, one
// bucket of it, partial.
func TestDaysAcrossChanges(t *testing.T) {
	zurich := load(t, "Europe/Zurich")
	for day, hours := range map[string]time.Duration{"2026-03-29": 23 * time.Hour, "2026-10-25": 25 * time.Hour, "2026-06-01": 24 * time.Hour} {
		p, err := period.New(date(day), date(day), zurich)
		if err != nil {
			t.Fatal(err)
		}
		if got := p.End.Sub(p.Start); got != hours {
			t.Errorf("%s lasts %v, want %v", day, got, hours)
		}
		for _, iv := range []period.Interval{period.Week, period.Month, period.Quarter} {
			if bs := p.Buckets(iv); len(bs) != 1 || !bs[0].Partial || bs[0].From != p.From || !bs[0].End.Equal(p.End) {
				t.Errorf("%s by %s: %+v", day, iv, bs)
			}
		}
	}
	// Santiago moved its clocks from 00:00 to 01:00 on 7 September 2025: the day starts at 01:00 -03,
	// 04:00 UTC, and lasts 23 hours.
	santiago := load(t, "America/Santiago")
	d := date("2025-09-07")
	if s := d.Start(santiago); !s.Equal(utc("2025-09-07T04:00:00Z")) || s.In(santiago).Hour() != 1 {
		t.Errorf("Santiago, 7 September 2025, starts at %v", s)
	}
	// Apia skipped 30 December 2011: it has no instant, and starts where 31 December does.
	apia := load(t, "Pacific/Apia")
	if s, e := date("2011-12-30").Start(apia), date("2011-12-31").Start(apia); !s.Equal(e) {
		t.Errorf("Apia's skipped day: %v to %v", s, e)
	}
}

// ISO weeks start on Monday: 2027 begins on a Friday, so its first bucket by week is Friday to Sunday,
// partial, and the next starts on Monday 4 January.
func TestWeeksStartOnMonday(t *testing.T) {
	p, err := period.New(date("2027-01-01"), date("2027-01-31"), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	bs := p.Buckets(period.Week)
	want := []struct{ from, to string }{
		{"2027-01-01", "2027-01-03"},
		{"2027-01-04", "2027-01-10"},
		{"2027-01-11", "2027-01-17"},
		{"2027-01-18", "2027-01-24"},
		{"2027-01-25", "2027-01-31"},
	}
	if len(bs) != len(want) {
		t.Fatalf("%d weeks: %+v", len(bs), bs)
	}
	for i, w := range want {
		if bs[i].From != date(w.from) || bs[i].To != date(w.to) || bs[i].Partial != (i == 0) {
			t.Errorf("week %d: %s to %s partial %v, want %s to %s", i, bs[i].From, bs[i].To, bs[i].Partial, w.from, w.to)
		}
	}
	if months := p.Buckets(period.Month); len(months) != 1 || months[0].Partial {
		t.Errorf("January by month: %+v", months)
	}
	if p.Buckets("day") != nil {
		t.Error("an interval that is none gave buckets")
	}
}

// A period is ordered and shorter than five years.
func TestNewRefuses(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     error
	}{
		{"2027-01-02", "2027-01-01", period.ErrOrder},
		{"2027-01-01", "2032-01-01", period.ErrTooLong},
		{"2027-01-01", "2031-12-31", nil},
		{"2024-02-29", "2029-02-28", nil},
		{"2024-02-29", "2029-03-01", period.ErrTooLong},
	} {
		if _, err := period.New(date(c.from), date(c.to), time.UTC); !errors.Is(err, c.want) {
			t.Errorf("%s to %s: %v, want %v", c.from, c.to, err, c.want)
		}
	}
}

// Dates read as YYYY-MM-DD and only when they exist; Today is the zone's date.
func TestDates(t *testing.T) {
	for _, s := range []string{"2027-02-29", "2027-13-01", "27-01-01", "2027-1-1", ""} {
		if _, err := period.ParseDate(s); err == nil {
			t.Errorf("%q read as a date", s)
		}
	}
	if d := date("2028-02-29"); d.String() != "2028-02-29" || d.AddDays(1) != date("2028-03-01") || d.AddMonths(-1) != date("2028-01-29") {
		t.Errorf("date arithmetic: %s", d)
	}
	now := utc("2027-03-31T23:30:00Z")
	if got := period.Today(now, load(t, "Europe/Zurich")); got != date("2027-04-01") {
		t.Errorf("today in Zurich: %s", got)
	}
	if got := period.Today(now, time.UTC); got != date("2027-03-31") {
		t.Errorf("today in UTC: %s", got)
	}
	if !period.Week.Valid() || period.Interval("day").Valid() {
		t.Error("Valid")
	}
}
