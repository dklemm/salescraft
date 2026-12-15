package activity

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// PageRow is a row of a timeline's page, as TimelinePage answers it.
func PageRow(kind string, id uuid.UUID, at time.Time) []db.TimelinePageRow {
	return []db.TimelinePageRow{{Kind: kind, ID: id, At: at}}
}

// TimelineItemsOf reads the items of a timeline's page rows, as Timeline does after reading the page:
// a test sets the records' state between the two.
func TimelineItemsOf(ctx context.Context, st *store.Store, actor *command.Actor, rows []db.TimelinePageRow) ([]TimelineItem, error) {
	r := NewReader(st)
	m := r.at(time.UTC)
	var out []TimelineItem
	err := r.read(ctx, actor, func(q *db.Queries) error {
		var err error
		out, err = items(ctx, q, actor, &m, rows)
		return err
	})
	return out, err
}

// MaxPlanned is the most planned activities and pinned notes a timeline's first page shows.
const MaxPlanned = maxPlanned
