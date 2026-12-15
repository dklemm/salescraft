package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// EntityType is a kind of record that has a timeline.
type EntityType string

// The records with a timeline.
const (
	EntityDeal         EntityType = "deal"
	EntityPerson       EntityType = "person"
	EntityOrganisation EntityType = "organisation"
	// EntityLead's timeline is the events that name the lead: activities and notes are linked to its
	// person or organisation, not to the lead.
	EntityLead EntityType = "lead"
)

// The kinds of a timeline item.
const (
	KindNote     = "note"
	KindActivity = "activity"
	KindEvent    = "event"
)

// maxPlanned is the most planned activities and pinned notes a timeline's first page shows.
const maxPlanned = 100

// Actor is who did something a timeline shows, with their name. The enum lists command.ActorKinds;
// a test holds the two together.
type Actor struct {
	Kind command.ActorKind `json:"kind" enum:"user,agent,system,integration" doc:"A person (a user), an agent, crmd itself, or an integration (a capture token or an ingest key)"`
	ID   *uuid.UUID        `json:"id,omitempty" doc:"The user, agent or integration; absent for crmd"`
	Name string            `json:"name,omitempty" doc:"The user's name; absent for agents, integrations and crmd, and for users who left without one"`
}

// Event is a command that changed the record, as the audit trail shows it.
type Event struct {
	ID         uuid.UUID           `json:"id"`
	Command    string              `json:"command" doc:"The command's name, e.g. deal.move"`
	Changes    []command.Change    `json:"changes" nullable:"false" doc:"The fields an update changed; empty for other commands"`
	Entities   []command.EntityRef `json:"entities" nullable:"false" doc:"The records the command affected"`
	ApprovedBy *uuid.UUID          `json:"approvedBy,omitempty" doc:"The person who approved the agent's proposal it ran for"`
}

// TimelineItem is one entry of a record's history: a note, a done activity or an event.
type TimelineItem struct {
	Kind     string    `json:"kind" enum:"note,activity,event"`
	At       time.Time `json:"at" doc:"When the note was written, the activity done or the command ran"`
	Actor    Actor     `json:"actor" doc:"Who wrote the note, completed the activity or ran the command"`
	Note     *Note     `json:"note,omitempty"`
	Activity *Activity `json:"activity,omitempty"`
	Event    *Event    `json:"event,omitempty"`
}

// Timeline is a record's timeline (docs/SPEC.md R-3.7.9): on its first page its planned (open)
// activities, by when due, and its pinned notes; then a page of its history, newest first.
type Timeline struct {
	Planned     []Activity     `json:"planned" nullable:"false" doc:"First page only: the open activities, by when due; at most 100 (GET /v1/activities with the deal, person or organisation lists them all)"`
	PlannedMore bool           `json:"plannedMore" doc:"First page only: true when the record has more open activities than planned holds"`
	Pinned      []Note         `json:"pinned" nullable:"false" doc:"First page only: the pinned notes, newest first; at most 100"`
	PinnedMore  bool           `json:"pinnedMore" doc:"First page only: true when the record has more pinned notes than pinned holds"`
	Items       []TimelineItem `json:"items" nullable:"false" doc:"Notes, done activities and events, newest first"`
}

// TimelineCursor is where a timeline continues: after this moment and id.
type TimelineCursor struct {
	At time.Time `json:"a"`
	ID uuid.UUID `json:"i"`
}

// TimelineCursorOf is the cursor after the item.
func TimelineCursorOf(it *TimelineItem) TimelineCursor {
	var id uuid.UUID
	switch {
	case it.Note != nil:
		id = it.Note.ID
	case it.Activity != nil:
		id = it.Activity.ID
	case it.Event != nil:
		id = it.Event.ID
	}
	return TimelineCursor{At: it.At, ID: id}
}

// Timeline reads up to limit+1 items of a record's history after the cursor (nil: the first page,
// with its planned activities and pinned notes): the caller cuts the page. A deal or a lead of a line
// hidden from the actor is not found; people and organisations are, deleted or not. Of an activity, a note
// or an event, only those of no line or of a line the actor may see are shown (R-2.6). "Today" of
// the planned activities is the zone's.
func (r *Reader) Timeline(ctx context.Context, actor *command.Actor, loc *time.Location, entity EntityType, id uuid.UUID, after *TimelineCursor, limit int) (Timeline, error) {
	m := r.at(loc)
	out := Timeline{Planned: []Activity{}, Pinned: []Note{}, Items: []TimelineItem{}}
	err := r.read(ctx, actor, func(q *db.Queries) error {
		if err := exists(ctx, q, actor, entity, id); err != nil {
			return err
		}
		if after == nil && entity != EntityLead {
			if err := firstPage(ctx, q, actor, &m, entity, id, &out); err != nil {
				return err
			}
		}
		p := db.TimelinePageParams{
			WorkspaceID: actor.Workspace, EntityType: string(entity), EntityID: id, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
			RowLimit: store.RowLimit(limit),
		}
		if after != nil {
			p.AfterAt, p.AfterID = &after.At, &after.ID
		}
		rows, err := q.TimelinePage(ctx, p)
		if err != nil {
			return fmt.Errorf("read the timeline: %w", err)
		}
		out.Items, err = items(ctx, q, actor, &m, rows)
		return err
	})
	return out, err
}

// exists refuses a record the actor may not see: a deal or a lead of a hidden line, or one that is not
// there.
func exists(ctx context.Context, q *db.Queries, actor *command.Actor, entity EntityType, id uuid.UUID) error {
	var err error
	switch entity {
	case EntityDeal:
		var d db.Deal
		d, err = q.GetDeal(ctx, db.GetDealParams{WorkspaceID: actor.Workspace, ID: id})
		if err == nil && !actor.CanAccessLine(d.BusinessLineID) {
			return deal.ErrDealNotFound
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return deal.ErrDealNotFound
		}
	case EntityPerson:
		_, err = q.GetPerson(ctx, db.GetPersonParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return contact.ErrPersonNotFound
		}
	case EntityOrganisation:
		_, err = q.GetOrganisation(ctx, db.GetOrganisationParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return contact.ErrOrganisationNotFound
		}
	case EntityLead:
		var l db.Lead
		l, err = q.GetLead(ctx, db.GetLeadParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(l.BusinessLineID)) {
			return lead.ErrLeadNotFound
		}
	default:
		return command.Invalid(command.CodeInvalidInput, "entityType: deal, person, organisation or lead")
	}
	if err != nil {
		return fmt.Errorf("read the %s: %w", entity, err)
	}
	return nil
}

// firstPage adds the record's planned activities and pinned notes.
func firstPage(ctx context.Context, q *db.Queries, actor *command.Actor, m *moment, entity EntityType, id uuid.UUID, out *Timeline) error {
	f := Filter{Due: dueOpen}
	switch entity {
	case EntityDeal:
		f.Deal = id
	case EntityPerson:
		f.Person = id
	default:
		f.Organisation = id
	}
	planned, err := listActivities(ctx, q, actor, m, &f, nil, maxPlanned)
	if err != nil {
		return err
	}
	out.PlannedMore = len(planned) > maxPlanned
	for i := range planned[:min(len(planned), maxPlanned)] {
		out.Planned = append(out.Planned, activityFrom(&planned[i], m.now, m.loc))
	}
	pinned, err := q.PinnedNotes(ctx, db.PinnedNotesParams{
		WorkspaceID: actor.Workspace, EntityType: string(entity), EntityID: id, AllLines: actor.HasAllLines(), Lines: actor.LineList(), RowLimit: store.RowLimit(maxPlanned),
	})
	if err != nil {
		return fmt.Errorf("read the pinned notes: %w", err)
	}
	out.PinnedMore = len(pinned) > maxPlanned
	for i := range pinned[:min(len(pinned), maxPlanned)] {
		out.Pinned = append(out.Pinned, noteFrom(&pinned[i]))
	}
	return nil
}

// items are the timeline's rows with their notes, activities and events, and who did each.
func items(ctx context.Context, q *db.Queries, actor *command.Actor, m *moment, rows []db.TimelinePageRow) ([]TimelineItem, error) {
	ids := map[string][]uuid.UUID{}
	for _, r := range rows {
		ids[r.Kind] = append(ids[r.Kind], r.ID)
	}
	notes, err := q.NotesByIDs(ctx, db.NotesByIDsParams{WorkspaceID: actor.Workspace, Ids: command.NonNil(ids[KindNote])})
	if err != nil {
		return nil, fmt.Errorf("read the timeline's notes: %w", err)
	}
	acts, err := q.ActivitiesByIDs(ctx, db.ActivitiesByIDsParams{WorkspaceID: actor.Workspace, Ids: command.NonNil(ids[KindActivity])})
	if err != nil {
		return nil, fmt.Errorf("read the timeline's activities: %w", err)
	}
	events, err := q.EventsByIDs(ctx, db.EventsByIDsParams{WorkspaceID: actor.Workspace, Ids: command.NonNil(ids[KindEvent])})
	if err != nil {
		return nil, fmt.Errorf("read the timeline's events: %w", err)
	}
	byID := make(map[uuid.UUID]TimelineItem, len(rows))
	for i := range notes {
		n := noteFrom(&notes[i])
		byID[n.ID] = TimelineItem{Kind: KindNote, At: n.CreatedAt, Actor: actorOf(string(n.Author.Kind), n.Author.ID), Note: &n}
	}
	for i := range acts {
		a := activityFrom(&acts[i], m.now, m.loc)
		by := a.CreatedBy
		if a.DoneBy != nil {
			by = *a.DoneBy
		}
		byID[a.ID] = TimelineItem{Kind: KindActivity, Actor: actorOf(string(by.Kind), by.ID), Activity: &a}
	}
	for i := range events {
		ev, err := eventFrom(&events[i])
		if err != nil {
			return nil, err
		}
		id := events[i].ActorID
		var who *uuid.UUID
		if events[i].ActorKind != string(command.ActorSystem) {
			who = &id
		}
		byID[ev.ID] = TimelineItem{Kind: KindEvent, At: events[i].OccurredAt, Actor: actorOf(events[i].ActorKind, who), Event: &ev}
	}
	out := make([]TimelineItem, 0, len(rows))
	for _, r := range rows {
		it, ok := byID[r.ID]
		if !ok {
			return nil, fmt.Errorf("activity: the timeline's %s %s is gone", r.Kind, r.ID) // never deleted for good
		}
		// The page's moment, which it and its cursor are ordered by. The records are read by a later
		// statement (READ COMMITTED: its own snapshot), so an activity reopened meanwhile has no done time.
		it.At = r.At
		out = append(out, it)
	}
	if err := named(ctx, q, out); err != nil {
		return nil, err
	}
	return out, recordsNamed(ctx, q, actor, out)
}

// eventFrom is an event as the audit trail shows it: the changes an update answered, and its entities.
func eventFrom(e *db.Event) (Event, error) {
	var result struct {
		Changes []command.Change `json:"changes"`
	}
	// Every output is a JSON object; one without changes has none.
	if err := json.Unmarshal(e.Result, &result); err != nil {
		return Event{}, fmt.Errorf("event %s: read its result: %w", e.ID, err)
	}
	var entities []command.EntityRef
	if err := json.Unmarshal(e.Entities, &entities); err != nil {
		return Event{}, fmt.Errorf("event %s: read its entities: %w", e.ID, err)
	}
	return Event{ID: e.ID, Command: e.Command, Changes: command.NonNil(result.Changes), Entities: command.NonNil(entities), ApprovedBy: e.ApprovedBy}, nil
}

func actorOf(kind string, id *uuid.UUID) Actor {
	if kind == string(command.ActorSystem) {
		return Actor{Kind: command.ActorSystem}
	}
	return Actor{Kind: command.ActorKind(kind), ID: id}
}

// named gives each user of the items their name.
func named(ctx context.Context, q *db.Queries, items []TimelineItem) error {
	var users []uuid.UUID
	for _, it := range items {
		if it.Actor.Kind == command.ActorUser && it.Actor.ID != nil {
			users = append(users, *it.Actor.ID)
		}
	}
	if len(users) == 0 {
		return nil
	}
	rows, err := q.UserNames(ctx, users)
	if err != nil {
		return fmt.Errorf("read the users' names: %w", err)
	}
	names := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		names[r.ID] = r.Name
	}
	for i := range items {
		if a := &items[i].Actor; a.Kind == command.ActorUser && a.ID != nil {
			a.Name = names[*a.ID]
		}
	}
	return nil
}

// recordsNamed gives each person and organisation the items' events named its name, read in one
// statement for the page, so a reader sees the names without reading each record (R-3.7.9).
func recordsNamed(ctx context.Context, q *db.Queries, actor *command.Actor, items []TimelineItem) error {
	var people, orgs []uuid.UUID
	for _, it := range items {
		if it.Event == nil {
			continue
		}
		for _, e := range it.Event.Entities {
			switch e.Type {
			case string(EntityPerson):
				people = append(people, e.ID)
			case string(EntityOrganisation):
				orgs = append(orgs, e.ID)
			}
		}
	}
	if len(people) == 0 && len(orgs) == 0 {
		return nil
	}
	rows, err := q.RecordNames(ctx, db.RecordNamesParams{
		WorkspaceID: actor.Workspace, People: command.NonNil(people), Organisations: command.NonNil(orgs),
	})
	if err != nil {
		return fmt.Errorf("read the names of the records the events named: %w", err)
	}
	type key struct {
		typ string
		id  uuid.UUID
	}
	names := make(map[key]string, len(rows))
	for _, r := range rows {
		names[key{r.Type, r.ID}] = r.Name
	}
	for _, it := range items {
		if it.Event == nil {
			continue
		}
		for j := range it.Event.Entities {
			e := &it.Event.Entities[j]
			e.Name = names[key{e.Type, e.ID}]
		}
	}
	return nil
}
