package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// HistoryInput narrows the event log (docs/SPEC.md §3.13, history). Zero values filter nothing.
type HistoryInput struct {
	EntityType string            `query:"entityType" maxLength:"40" pattern:"^[a-z][a-z_]*$" doc:"With entityId: only the events naming this record, e.g. deal, person, organisation, lead, proposal"`
	EntityID   uuid.UUID         `query:"entityId" doc:"With entityType: the record"`
	Since      time.Time         `query:"since" format:"date-time" doc:"Only the events that occurred at or after this instant (RFC 3339)"`
	Until      time.Time         `query:"until" format:"date-time" doc:"Only the events that occurred before this instant (RFC 3339), after since"`
	ActorKind  command.ActorKind `query:"actorKind" enum:"user,agent,system,integration" doc:"Only the events of this kind of actor"`
	Actor      uuid.UUID         `query:"actor" doc:"Only the events of this actor: a user, an agent or an integration"`
	Command    string            `query:"command" maxLength:"100" pattern:"^[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*)*$" doc:"Only the events of this command, e.g. deal.move"`
}

// HistoryEvent is one event of the log, as history answers it: the command that ran, who ran it and
// when, what it changed and the records it named. The command's arguments are left out: what a person
// typed stays on the records themselves.
type HistoryEvent struct {
	ID         uuid.UUID           `json:"id"`
	Command    string              `json:"command" doc:"The command's name, e.g. deal.move"`
	OccurredAt time.Time           `json:"occurredAt"`
	Actor      activity.Actor      `json:"actor" doc:"Who ran the command"`
	ApprovedBy *uuid.UUID          `json:"approvedBy,omitempty" doc:"The person who approved the agent's proposal it ran for"`
	Changes    []command.Change    `json:"changes" nullable:"false" doc:"The fields an update changed; empty for other commands"`
	Entities   []command.EntityRef `json:"entities" nullable:"false" doc:"The records the command affected; people and organisations with their names as they are now"`
}

// HistoryCursor is where the history continues: after this moment and event.
type HistoryCursor struct {
	At time.Time `json:"a"`
	ID uuid.UUID `json:"i"`
}

// HistoryCursorOf is the cursor after the event.
func HistoryCursorOf(e *HistoryEvent) HistoryCursor { return HistoryCursor{At: e.OccurredAt, ID: e.ID} }

var entityTypePattern = regexp.MustCompile(`^[a-z][a-z_]*$`)

// filter is the input as AnalysisHistory takes it, or a 422 invalid_input for an input that
// contradicts itself: a record half named, or a period that ends before it begins.
func (in *HistoryInput) filter(actor *command.Actor) (db.AnalysisHistoryParams, error) {
	p := db.AnalysisHistoryParams{
		WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(),
		ActorID: store.IDFilter(in.Actor),
	}
	switch {
	case (in.EntityType == "") != (in.EntityID == uuid.Nil):
		return p, invalid("entityType, entityId", "give both, or neither")
	case in.EntityType != "" && (len(in.EntityType) > 40 || !entityTypePattern.MatchString(in.EntityType)):
		return p, invalid("entityType", "lower-case letters and underscores, e.g. deal")
	case !in.Since.IsZero() && !in.Until.IsZero() && !in.Until.After(in.Since):
		return p, invalid("until", "after since")
	}
	if in.EntityType != "" {
		entity, err := json.Marshal([]struct {
			Type string    `json:"type"`
			ID   uuid.UUID `json:"id"`
		}{{Type: in.EntityType, ID: in.EntityID}})
		if err != nil {
			return p, fmt.Errorf("analysis: encode the entity: %w", err)
		}
		p.Entity = entity
	}
	if !in.Since.IsZero() {
		p.Since = &in.Since
	}
	if !in.Until.IsZero() {
		p.Until = &in.Until
	}
	if in.ActorKind != "" {
		kind := string(in.ActorKind)
		p.ActorKind = &kind
	}
	if in.Command != "" {
		p.Command = &in.Command
	}
	return p, nil
}

// History reads up to limit+1 events of the log the input names, newest first, after the cursor: the
// caller cuts the page. An event naming a line the actor may not see is left out (R-2.6), so a hidden
// or unknown record has no history rather than a 404.
func (r *Reader) History(ctx context.Context, actor *command.Actor, in *HistoryInput, after *HistoryCursor, limit int) ([]HistoryEvent, error) {
	if actor == nil {
		return nil, errNoActor
	}
	p, err := in.filter(actor)
	if err != nil {
		return nil, err
	}
	p.RowLimit = store.RowLimit(limit)
	if after != nil {
		p.AfterAt, p.AfterID = &after.At, &after.ID
	}
	var out []HistoryEvent
	err = r.read(ctx, actor, func(q *db.Queries) error {
		rows, qerr := q.AnalysisHistory(ctx, p)
		if qerr != nil {
			return fmt.Errorf("read the history: %w", qerr)
		}
		out = make([]HistoryEvent, 0, len(rows))
		for i := range rows {
			ev, by, eerr := activity.EventOf(&rows[i])
			if eerr != nil {
				return eerr //nolint:wrapcheck // it names the event that failed
			}
			out = append(out, HistoryEvent{
				ID: ev.ID, Command: ev.Command, OccurredAt: rows[i].OccurredAt, Actor: by, ApprovedBy: ev.ApprovedBy,
				Changes: ev.Changes, Entities: ev.Entities,
			})
		}
		actors := make([]*activity.Actor, 0, len(out))
		var refs []*command.EntityRef
		for i := range out {
			actors = append(actors, &out[i].Actor)
			for j := range out[i].Entities {
				refs = append(refs, &out[i].Entities[j])
			}
		}
		return activity.Names(ctx, q, actor.Workspace, actors, refs)
	})
	return out, err
}
