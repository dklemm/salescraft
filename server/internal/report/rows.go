package report

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The statuses a report reads.
var (
	statusOpen     = []string{"open"}
	statusClosed   = []string{"won", "lost"}
	statusForecast = []string{"open", "won"}
)

// groupOf is the row a group of deals adds to: its stage, pipeline, line or owner (uuid.Nil for none,
// and for the deals without an owner).
func groupOf(row *db.ReportDealsRow, groupBy GroupBy) uuid.UUID {
	switch groupBy {
	case GroupStage:
		return row.StageID
	case GroupPipeline:
		return row.PipelineID
	case GroupBusinessLine:
		return row.BusinessLineID
	case GroupOwner:
		if row.OwnerID != nil {
			return *row.OwnerID
		}
	case GroupNone:
	}
	return uuid.Nil
}

// sumsOf is the sums of the group id in m, new ones when it has none yet.
func sumsOf[K comparable](m map[K]*sums, id K) *sums {
	s := m[id]
	if s == nil {
		s = newSums()
		m[id] = s
	}
	return s
}

// orNew is s, or empty sums when s is nil.
func orNew(s *sums) *sums {
	if s == nil {
		return newSums()
	}
	return s
}

// addRow adds a row of ReportDeals to each of the sums.
func addRow(row *db.ReportDealsRow, to ...*sums) error {
	for _, s := range to {
		if err := s.add(row.Deals, row.Unpriced, row.Currency, Kind(row.Kind), row.TotalMinor, row.WeightedMinor); err != nil {
			return err
		}
	}
	return nil
}

// mapKeys are the keys of m, in no order.
func mapKeys[V any](m map[uuid.UUID]V) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(m))
	for id := range m {
		ids = append(ids, id)
	}
	return ids
}

// groupKey is a row of a report: the group it is (uuid.Nil for the deals without an owner), its key
// as answered and what it is ordered by.
type groupKey struct {
	id    uuid.UUID
	key   RowKey
	order []string
}

// groupKeys are the rows of the groups ids, named and in order (docs/SPEC.md R-3.16.7): by stage, every
// stage of the pipeline p by position whatever ids holds; by pipeline, by line name, then position; by
// line, by name; by owner, by name, the deals without an owner (uuid.Nil among ids) last; none, no rows.
func groupKeys(ctx context.Context, q *db.Queries, actor *command.Actor, groupBy GroupBy, p *db.ReportPipelinesRow, ids []uuid.UUID) ([]groupKey, error) {
	named := slices.DeleteFunc(slices.Clone(ids), func(id uuid.UUID) bool { return id == uuid.Nil })
	var (
		rows []groupKey
		err  error
	)
	switch groupBy {
	case GroupNone:
		return []groupKey{}, nil
	case GroupStage:
		rows, err = stageKeys(ctx, q, actor, p)
	case GroupPipeline:
		rows, err = pipelineKeys(ctx, q, actor, named)
	case GroupBusinessLine:
		rows, err = lineKeys(ctx, q, actor, named)
	default:
		rows, err = ownerKeys(ctx, q, actor, named, len(named) < len(ids))
	}
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(rows, func(a, b groupKey) int { return slices.Compare(a.order, b.order) })
	return rows, nil
}

// sortable is n as text that orders like the number (positions are small and never negative).
func sortable(n int) string { return fmt.Sprintf("%010d", n) }

func stageKeys(ctx context.Context, q *db.Queries, actor *command.Actor, p *db.ReportPipelinesRow) ([]groupKey, error) {
	stages, err := q.ListStages(ctx, db.ListStagesParams{WorkspaceID: actor.Workspace, PipelineIds: []uuid.UUID{p.ID}})
	if err != nil {
		return nil, fmt.Errorf("read the stages: %w", err)
	}
	rows := make([]groupKey, len(stages))
	for i := range stages {
		s := &stages[i]
		prob := int(s.WinProbability)
		rows[i] = groupKey{
			id: s.ID, key: RowKey{ID: &s.ID, Name: s.Name, Position: int(s.Position), WinProbability: &prob},
			order: []string{sortable(int(s.Position))},
		}
	}
	return rows, nil
}

func pipelineKeys(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID) ([]groupKey, error) {
	ps, err := q.ReportPipelines(ctx, db.ReportPipelinesParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the pipelines: %w", err)
	}
	lineIDs := make([]uuid.UUID, len(ps))
	for i := range ps {
		lineIDs[i] = ps[i].BusinessLineID
	}
	lines, err := lineNames(ctx, q, actor, lineIDs)
	if err != nil {
		return nil, err
	}
	rows := make([]groupKey, len(ps))
	for i := range ps {
		p := &ps[i]
		rows[i] = groupKey{
			id: p.ID, key: RowKey{ID: &p.ID, Name: p.Name, BusinessLineID: &p.BusinessLineID},
			order: []string{strings.ToLower(lines[p.BusinessLineID]), p.BusinessLineID.String(), sortable(int(p.Position)), p.ID.String()},
		}
	}
	return rows, complete(len(rows), len(ids), "pipelines")
}

func lineKeys(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID) ([]groupKey, error) {
	names, err := lineNames(ctx, q, actor, ids)
	if err != nil {
		return nil, err
	}
	rows := make([]groupKey, 0, len(names))
	for id, name := range names {
		rows = append(rows, groupKey{id: id, key: RowKey{ID: &id, Name: name}, order: []string{strings.ToLower(name), id.String()}})
	}
	return rows, complete(len(rows), len(ids), "business lines")
}

func lineNames(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	lines, err := q.ReportBusinessLines(ctx, db.ReportBusinessLinesParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the business lines: %w", err)
	}
	names := make(map[uuid.UUID]string, len(lines))
	for _, l := range lines {
		names[l.ID] = l.Name
	}
	return names, nil
}

func ownerKeys(ctx context.Context, q *db.Queries, actor *command.Actor, ids []uuid.UUID, unowned bool) ([]groupKey, error) {
	members, err := q.ReportMembers(ctx, db.ReportMembersParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the owners: %w", err)
	}
	rows := make([]groupKey, 0, len(members)+1)
	for _, m := range members {
		rows = append(rows, groupKey{id: m.UserID, key: RowKey{ID: &m.UserID, Name: m.Name}, order: []string{"0", strings.ToLower(m.Name), m.UserID.String()}})
	}
	if err := complete(len(rows), len(ids), "owners"); err != nil {
		return nil, err
	}
	if unowned {
		rows = append(rows, groupKey{order: []string{"1"}}) // the deals without an owner, last
	}
	return rows, nil
}

// complete fails when a group's record was not found: the foreign keys keep every deal's line,
// pipeline and owner, so this is a bug.
func complete(found, want int, what string) error {
	if found == want {
		return nil
	}
	return fmt.Errorf("report: %d of %d %s found", found, want, what)
}
