package activity

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("activity: a query needs an actor with a workspace")

// MaxToday is the most items of each list of Today.
const MaxToday = 100

// Reader runs the activities' and notes' queries in the actor's workspace: only those of the business
// lines the actor may see, and those of no line (docs/SPEC.md R-2.6).
type Reader struct {
	store *store.Store
	now   func() time.Time
}

// ReaderOption configures a Reader.
type ReaderOption func(*Reader)

// WithClock sets the clock "now" and "today" are read from (tests).
func WithClock(now func() time.Time) ReaderOption { return func(r *Reader) { r.now = now } }

// NewReader reads through the store.
func NewReader(st *store.Store, opts ...ReaderOption) *Reader {
	r := &Reader{store: st, now: time.Now}
	for _, o := range opts {
		o(r)
	}
	return r
}

// read runs fn in a transaction scoped to the actor's workspace.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	if err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) }); err != nil {
		return fmt.Errorf("activity: read: %w", err)
	}
	return nil
}

// ActivityTypes are the built-in types, then the workspace's own by label, whatever its case
// (docs/SPEC.md R-3.7.1); archived ones only when asked for. Every member may read them.
func (r *Reader) ActivityTypes(ctx context.Context, actor *command.Actor, archived bool) ([]ActivityType, error) {
	out := make([]ActivityType, 0, len(BuiltInTypes))
	for _, k := range BuiltInTypes {
		out = append(out, ActivityType{Key: k, BuiltIn: true})
	}
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListActivityTypes(ctx, db.ListActivityTypesParams{WorkspaceID: actor.Workspace, IncludeArchived: archived})
		if err != nil {
			return fmt.Errorf("list the activity types: %w", err)
		}
		for i := range rows {
			out = append(out, typeFrom(&rows[i]))
		}
		return nil
	})
	return out, err
}

// Filter narrows a list of activities. Zero values filter nothing.
type Filter struct {
	// Assignee keeps the activities assigned to this member.
	Assignee uuid.UUID
	// Deal, Lead, Person and Organisation keep the activities linked to them.
	Deal, Lead, Person, Organisation uuid.UUID
	// BusinessLine keeps the activities of this line and those of no line.
	BusinessLine uuid.UUID
	// Due keeps the open activities overdue, due today or later, or the done ones (latest done first).
	Due deal.Due
}

// Cursor is where a list of activities continues: after this key (when due; for done ones, when
// done) and id.
type Cursor struct {
	Key time.Time `json:"k"`
	ID  uuid.UUID `json:"i"`
}

// CursorOf is the cursor after the activity in a list by due (or, done, by when done).
func CursorOf(a *Activity, done bool) Cursor {
	if done && a.DoneAt != nil {
		return Cursor{Key: *a.DoneAt, ID: a.ID}
	}
	if a.DueAt != nil {
		return Cursor{Key: *a.DueAt, ID: a.ID}
	}
	day, _ := time.Parse(time.DateOnly, a.DueDate) // the API's own text of a date
	return Cursor{Key: day, ID: a.ID}
}

// moment is now, today and the start of tomorrow for a reader in the zone.
type moment struct {
	now, tomorrow time.Time
	today         pgtype.Date
	loc           *time.Location
}

func (r *Reader) at(loc *time.Location) moment {
	now := r.now()
	return moment{now: now, tomorrow: deal.StartOfNextDay(now, loc), today: pgtype.Date{Time: deal.DayOf(now, loc), Valid: true}, loc: loc}
}

// Activities lists up to limit+1 activities (not deleted) after the cursor (nil: from the first): by
// when they are due, or, done ones (Due done), the latest done first. "Today" is the zone's. The caller
// cuts the page and makes the next cursor from the last activity shown.
func (r *Reader) Activities(ctx context.Context, actor *command.Actor, loc *time.Location, f *Filter, after *Cursor, limit int) ([]Activity, error) {
	m := r.at(loc)
	var out []Activity
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := listActivities(ctx, q, actor, &m, f, after, limit)
		if err != nil {
			return err
		}
		out = make([]Activity, len(rows))
		for i := range rows {
			out[i] = activityFrom(&rows[i], m.now, loc)
		}
		return nil
	})
	return out, err
}

func listActivities(ctx context.Context, q *db.Queries, actor *command.Actor, m *moment, f *Filter, after *Cursor, limit int) ([]db.Activity, error) {
	var afterKey *time.Time
	var afterID *uuid.UUID
	if after != nil {
		afterKey, afterID = &after.Key, &after.ID
	}
	all, lines := actor.HasAllLines(), actor.LineList()
	if f.Due == deal.DueDone {
		rows, err := q.ListDoneActivities(ctx, db.ListDoneActivitiesParams{
			WorkspaceID: actor.Workspace, AllLines: all, Lines: lines, BusinessLineID: store.IDFilter(f.BusinessLine),
			AssigneeID: store.IDFilter(f.Assignee), DealID: store.IDFilter(f.Deal), LeadID: store.IDFilter(f.Lead), PersonID: store.IDFilter(f.Person), OrganisationID: store.IDFilter(f.Organisation),
			AfterKey: afterKey, AfterID: afterID, RowLimit: store.RowLimit(limit),
		})
		if err != nil {
			return nil, fmt.Errorf("list the done activities: %w", err)
		}
		return rows, nil
	}
	if f.Due == "" {
		rows, err := q.ListActivities(ctx, db.ListActivitiesParams{
			WorkspaceID: actor.Workspace, AllLines: all, Lines: lines, BusinessLineID: store.IDFilter(f.BusinessLine),
			AssigneeID: store.IDFilter(f.Assignee), DealID: store.IDFilter(f.Deal), LeadID: store.IDFilter(f.Lead), PersonID: store.IDFilter(f.Person), OrganisationID: store.IDFilter(f.Organisation),
			AfterKey: afterKey, AfterID: afterID, RowLimit: store.RowLimit(limit),
		})
		if err != nil {
			return nil, fmt.Errorf("list the activities: %w", err)
		}
		return rows, nil
	}
	from, until := m.dueRange(f.Due)
	rows, err := q.ListOpenActivities(ctx, db.ListOpenActivitiesParams{
		WorkspaceID: actor.Workspace, DueFrom: from, DueUntil: until, AllLines: all, Lines: lines, BusinessLineID: store.IDFilter(f.BusinessLine),
		AssigneeID: store.IDFilter(f.Assignee), DealID: store.IDFilter(f.Deal), LeadID: store.IDFilter(f.Lead), PersonID: store.IDFilter(f.Person), OrganisationID: store.IDFilter(f.Organisation),
		Due: string(f.Due), Today: m.today, Now: m.now, Tomorrow: m.tomorrow, AfterKey: afterKey, AfterID: afterID, RowLimit: store.RowLimit(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("list the open activities: %w", err)
	}
	return rows, nil
}

// dueRange is a range [from, until) of due_key (nil: no bound) that holds every open activity of the
// due state at the moment: an activity due on a day has its day's start in UTC as its key, one due at
// a time that time. The query keeps exactly the state's; the range lets it start reading where the
// state begins.
func (m *moment) dueRange(due deal.Due) (from, until *time.Time) {
	today := m.today.Time // the reader's day, as midnight UTC of it
	dayAfter := today.AddDate(0, 0, 1)
	switch due {
	case deal.DueOverdue: // a day before today, or a time before now
		u := later(today, m.now)
		return nil, &u
	case deal.DueToday: // today, or a time from now to the start of tomorrow
		f, u := earlier(today, m.now), later(dayAfter, m.tomorrow)
		return &f, &u
	case deal.DueUpcoming: // a day after today, or a time from the start of tomorrow
		f := earlier(dayAfter, m.tomorrow)
		return &f, nil
	default:
		return nil, nil
	}
}

func earlier(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// dueOpen is the filter of ListActivities that keeps every open activity.
const dueOpen deal.Due = "open"

// Today is a person's day (docs/SPEC.md R-3.7.8): their open activities overdue and due today, by
// when due, and their open deals without a next activity and rotting, each list at most MaxToday.
type Today struct {
	Overdue                  []Activity  `json:"overdue" nullable:"false" doc:"Your open activities whose day or time has passed, the oldest first"`
	Today                    []Activity  `json:"today" nullable:"false" doc:"Your open activities due later today"`
	DealsWithoutNextActivity []deal.Deal `json:"dealsWithoutNextActivity" nullable:"false" doc:"Your open deals with no open activity, the longest untouched first"`
	RottingDeals             []deal.Deal `json:"rottingDeals" nullable:"false" doc:"Your open deals untouched for their stage's rotting threshold, the longest idle first"`
}

// Today reads the actor's day in the zone: the activities assigned to them and the deals they own,
// in the lines they may see (of one line and of no line, when line is not the nil id).
func (r *Reader) Today(ctx context.Context, actor *command.Actor, loc *time.Location, deals *deal.Reader, line uuid.UUID) (Today, error) {
	m := r.at(loc)
	out := Today{Overdue: []Activity{}, Today: []Activity{}}
	err := r.read(ctx, actor, func(q *db.Queries) error {
		for _, l := range []struct {
			due  deal.Due
			into *[]Activity
		}{{deal.DueOverdue, &out.Overdue}, {deal.DueToday, &out.Today}} {
			rows, err := listActivities(ctx, q, actor, &m, &Filter{Assignee: actor.ID, BusinessLine: line, Due: l.due}, nil, MaxToday)
			if err != nil {
				return err
			}
			for i := range rows[:min(len(rows), MaxToday)] {
				*l.into = append(*l.into, activityFrom(&rows[i], m.now, loc))
			}
		}
		return nil
	})
	if err != nil {
		return Today{}, err
	}
	out.DealsWithoutNextActivity, out.RottingDeals, err = deals.In(loc).Attention(ctx, actor, actor.ID, line, MaxToday)
	if err != nil {
		return Today{}, fmt.Errorf("activity: today's deals: %w", err)
	}
	return out, nil
}
