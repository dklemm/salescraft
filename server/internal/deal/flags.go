package deal

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // the zone database in the binary, so a reader's time zone (tz) is known whatever the host has

	"github.com/google/uuid"
)

// The flags of the next-activity rule and of rotting (docs/SPEC.md §3.6, R-3.6.11), and when an
// activity is due (R-3.7.6). "Today" is a calendar day in the reader's time zone: a day-only due
// date is compared as a day, a due time as an instant; rotting counts calendar days, so a change of
// daylight saving time never makes a day longer or shorter.

// Due is when an activity is due, seen from now in the reader's time zone.
type Due string

// The states of an activity.
const (
	// DueOverdue: open, and its day has passed or its time is before now.
	DueOverdue Due = "overdue"
	// DueToday: open, due today and not yet overdue.
	DueToday Due = "today"
	// DueUpcoming: open, due after today.
	DueUpcoming Due = "upcoming"
	// DueDone: done.
	DueDone Due = "done"
)

// ErrUnknownZone is a time zone that is not an IANA zone name.
var ErrUnknownZone = errors.New("not an IANA time zone name (e.g. Europe/Zurich)")

// Zone is the time zone a reader named (an IANA name such as Europe/Zurich): UTC when none is named.
// "Local", the server's own zone, is no reader's.
func Zone(name string) (*time.Location, error) {
	if name == "" {
		return time.UTC, nil
	}
	if name == "Local" {
		return nil, ErrUnknownZone
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, fmt.Errorf("%w: %q", ErrUnknownZone, name)
	}
	return loc, nil
}

// DayOf is the calendar day of t in the zone, as midnight UTC of that day: days compare and subtract
// exactly, whatever the zone's offsets.
func DayOf(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// DaysBetween is the number of calendar days from day a to day b (both DayOf), negative when b is
// before a.
func DaysBetween(a, b time.Time) int {
	return int(b.Sub(a).Hours() / 24) //nolint:mnd // a day of DayOf is exactly 24 hours: both are UTC
}

// StartOfNextDay is the instant the day after now's begins in the zone. Where that day's midnight does
// not exist (a zone that moves its clocks forward at midnight, as America/Havana does), the day
// begins when its clocks start: time.Date would give an instant still on the day before.
func StartOfNextDay(now time.Time, loc *time.Location) time.Time {
	y, m, d := now.In(loc).Date()
	start := time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	if start.In(loc).Day() != time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC).Day() {
		_, end := start.ZoneBounds() // the offset that skipped midnight ends where the new day begins
		return end
	}
	return start
}

// DueOf is when an activity is due, seen at now in the zone: dueDate is a day (midnight UTC, as
// Postgres dates read) for an activity due on a day, dueAt the instant of one due at a time; exactly
// one of them is set.
func DueOf(dueDate, dueAt *time.Time, done bool, now time.Time, loc *time.Location) Due {
	switch {
	case done:
		return DueDone
	case dueAt != nil:
		if dueAt.Before(now) {
			return DueOverdue
		}
		if dueAt.Before(StartOfNextDay(now, loc)) {
			return DueToday
		}
		return DueUpcoming
	case dueDate == nil:
		return DueUpcoming // never: the database keeps one of the two
	}
	switch days := DaysBetween(DayOf(now, loc), DayOf(*dueDate, time.UTC)); {
	case days < 0:
		return DueOverdue
	case days == 0:
		return DueToday
	default:
		return DueUpcoming
	}
}

// IdleDays is the number of calendar days in the zone since the deal was last touched (0 on the day
// itself, never negative).
func IdleDays(touched, now time.Time, loc *time.Location) int {
	return max(DaysBetween(DayOf(touched, loc), DayOf(now, loc)), 0)
}

// Rotting reports whether a deal rots: it is open (and not deleted), its stage has a rotting threshold
// (days, 0 for none), and nothing has touched it (a stage change, a completed activity) for that many
// days (docs/assumptions/crm-core.md#a1).
func Rotting(open bool, thresholdDays int, touched, now time.Time, loc *time.Location) bool {
	return open && thresholdDays > 0 && IdleDays(touched, now, loc) >= thresholdDays
}

// NextActivityMissing reports whether an open deal (not deleted) has no open activity: the
// next-activity rule flags it.
func NextActivityMissing(open bool, openActivities int) bool {
	return open && openActivities == 0
}

// NextActivity is a deal's open activity due first, as its card shows it.
type NextActivity struct {
	ID         uuid.UUID  `json:"id"`
	Type       string     `json:"type" doc:"A built-in type (call, meeting, email, task, deadline) or the key of the workspace's own"`
	Subject    string     `json:"subject"`
	DueDate    string     `json:"dueDate,omitempty" format:"date" doc:"The day it is due, for one due on a day"`
	DueAt      *time.Time `json:"dueAt,omitempty" doc:"The time it is due, for one due at a time"`
	AssigneeID *uuid.UUID `json:"assigneeId,omitempty"`
	Due        Due        `json:"due" enum:"overdue,today,upcoming" doc:"Seen from now in your time zone (tz; a command's answer: UTC)"`
}

// view is the moment and time zone a deal's flags are computed for.
type view struct {
	now time.Time
	loc *time.Location
}

// nowInUTC is the view of a command's answer: now, in UTC.
func nowInUTC() view { return view{now: time.Now(), loc: time.UTC} }
