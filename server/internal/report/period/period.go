// Package period resolves the calendar periods of reports (docs/SPEC.md R-3.16.5): dates read in the
// reader's IANA time zone, the instants they span, and their buckets (ISO weeks from Monday, calendar
// months, calendar quarters). Reports send SQL the instants and dates resolved here, so Postgres never
// interprets a time zone and Go's zone data is the only one that counts. It is pure: no I/O, no clock.
package period

import (
	"errors"
	"fmt"
	"time"

	_ "time/tzdata" // the zone database in the binary, so a reader's zone is known whatever the host has
)

// Date is a calendar date, without a zone.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// ParseDate reads a YYYY-MM-DD date that exists.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, fmt.Errorf("period: %q is not a date as YYYY-MM-DD", s)
	}
	return DateOf(t), nil
}

// DateOf is the calendar date of t in t's own location.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{Year: y, Month: m, Day: d}
}

// Today is the calendar date it is at now in the zone.
func Today(now time.Time, loc *time.Location) Date { return DateOf(now.In(loc)) }

// civil is the date as midnight UTC, which adds days and compares exactly.
func (d Date) civil() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// String is the date as YYYY-MM-DD.
func (d Date) String() string { return d.civil().Format(time.DateOnly) }

// AddDays is the date n days later (earlier for a negative n).
func (d Date) AddDays(n int) Date { return DateOf(d.civil().AddDate(0, 0, n)) }

// AddMonths is the date n months later, as time.AddDate normalises it (31 January + 1 month is
// 3 March); the buckets only add months to the first of a month.
func (d Date) AddMonths(n int) Date { return DateOf(d.civil().AddDate(0, n, 0)) }

// Compare is -1, 0 or +1 as d is before, equal to or after e.
func (d Date) Compare(e Date) int { return d.civil().Compare(e.civil()) }

// Before reports whether d is before e.
func (d Date) Before(e Date) bool { return d.Compare(e) < 0 }

// Weekday is the date's day of the week.
func (d Date) Weekday() time.Weekday { return d.civil().Weekday() }

// window bounds, in seconds either side of midnight UTC, where a zone's midnight of the same date can
// be: offsets stay within ±15 hours (local mean times included), and a skipped day moves it by 24 more.
const window = 48 * 3600

// Start is the first instant of the date in the zone: the zone's midnight, or, where the day begins
// later because a change of offset skipped midnight (America/Santiago, America/Havana), the change;
// where a change skipped the whole date (Pacific/Apia, 30 December 2011), the start of the next one. It
// is the first instant whose date in the zone is d or later.
func (d Date) Start(loc *time.Location) time.Time {
	midnight := d.civil().Unix()
	lo, hi := midnight-window, midnight+window
	for lo < hi {
		mid := lo + (hi-lo)/2
		if DateOf(time.Unix(mid, 0).In(loc)).Before(d) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return time.Unix(lo, 0).In(loc)
}

// MaxYears is how long a period may be: from its first day to under MaxYears later (5 years).
const MaxYears = 5

// The refusals of New.
var (
	ErrOrder   = errors.New("to is before from")
	ErrTooLong = fmt.Errorf("a period is at most %d years", MaxYears)
)

// Period is the dates From to To, both included, in the zone Loc: the instants [Start, End), from
// From's first instant to the day after To's.
type Period struct {
	From, To   Date
	Loc        *time.Location
	Start, End time.Time
}

// New is the period from to to in the zone: ErrOrder when to is before from, ErrTooLong when it spans
// MaxYears or more.
func New(from, to Date, loc *time.Location) (Period, error) {
	switch {
	case to.Before(from):
		return Period{}, ErrOrder
	case !to.Before(DateOf(from.civil().AddDate(MaxYears, 0, 0))):
		return Period{}, ErrTooLong
	}
	return Period{From: from, To: to, Loc: loc, Start: from.Start(loc), End: to.AddDays(1).Start(loc)}, nil
}

// QuarterOf is the calendar quarter holding the date in the zone, a period of its own.
func QuarterOf(d Date, loc *time.Location) Period {
	first := quarterStart(d)
	p, _ := New(first, first.AddMonths(3).AddDays(-1), loc) // a quarter is ordered and short
	return p
}

// Interval is how a period is cut into buckets.
type Interval string

// The intervals.
const (
	// Week is an ISO 8601 week, Monday to Sunday.
	Week Interval = "week"
	// Month is a calendar month.
	Month Interval = "month"
	// Quarter is a calendar quarter: January to March, April to June, July to September, October to
	// December.
	Quarter Interval = "quarter"
)

// Valid reports whether the interval is one of the intervals.
func (iv Interval) Valid() bool { return iv == Week || iv == Month || iv == Quarter }

// Bucket is a part of a period: the dates From to To, both included, the instants [Start, End), and
// Partial when the period cuts it (it starts after its week, month or quarter does, or ends before).
type Bucket struct {
	From, To   Date
	Start, End time.Time
	Partial    bool
}

// Buckets cuts the period at the zone's midnights into weeks, months or quarters, in order: they are
// contiguous, cover the period exactly, and none is empty. The first and last are cut to the period.
// An interval that is not one gives no buckets.
func (p *Period) Buckets(iv Interval) []Bucket {
	if !iv.Valid() {
		return nil
	}
	var out []Bucket
	for start := bucketStart(p.From, iv); !p.To.Before(start); {
		next := bucketNext(start, iv)
		b := Bucket{From: start, To: next.AddDays(-1)}
		if b.From.Before(p.From) {
			b.From, b.Partial = p.From, true
		}
		if p.To.Before(b.To) {
			b.To, b.Partial = p.To, true
		}
		b.Start, b.End = b.From.Start(p.Loc), b.To.AddDays(1).Start(p.Loc)
		out = append(out, b)
		start = next
	}
	return out
}

// bucketStart is the first day of the week, month or quarter holding the date.
func bucketStart(d Date, iv Interval) Date {
	switch iv {
	case Week:
		return d.AddDays(-((int(d.Weekday()) + 6) % 7)) // Monday is 0 days after Monday, Sunday 6
	case Month:
		return Date{Year: d.Year, Month: d.Month, Day: 1}
	default:
		return quarterStart(d)
	}
}

// bucketNext is the first day of the bucket after the one starting at start.
func bucketNext(start Date, iv Interval) Date {
	switch iv {
	case Week:
		return start.AddDays(7)
	case Month:
		return start.AddMonths(1)
	default:
		return start.AddMonths(3)
	}
}

// quarterStart is the first day of the calendar quarter holding the date.
func quarterStart(d Date) Date {
	return Date{Year: d.Year, Month: time.Month((int(d.Month)-1)/3*3 + 1), Day: 1}
}
