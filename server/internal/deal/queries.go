package deal

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("deal: a query needs an actor with a workspace")

// ErrTotalOutOfRange is a column total beyond MaxExactMinor: ten deals at the largest value in one
// stage and currency. The board refuses it rather than answer a total a browser would round.
var ErrTotalOutOfRange = command.Invalid(money.CodeOutOfRange,
	fmt.Sprintf("a total of the board is beyond %d minor units; narrow the board by owner or tag", MaxExactMinor))

// load is the deal as a command answers it: its flags as of now, in UTC.
func load(ctx context.Context, q *db.Queries, workspace uuid.UUID, d *db.Deal) (Deal, error) {
	out, err := loadAll(ctx, q, workspace, []db.Deal{*d}, nowInUTC())
	if err != nil {
		return Deal{}, err
	}
	return out[0], nil
}

// loadAll are the deals as the API shows them, with their stage's win probability and rotting
// threshold, their organisation's name, their people and their next activity, their flags as seen
// in the view.
func loadAll(ctx context.Context, q *db.Queries, workspace uuid.UUID, rows []db.Deal, at view) ([]Deal, error) {
	out := make([]Deal, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	ctxRows, err := q.DealContext(ctx, db.DealContextParams{WorkspaceID: workspace, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("read the deals' stages and organisations: %w", err)
	}
	byID := make(map[uuid.UUID]*dealContext, len(rows))
	for _, c := range ctxRows {
		rotting := 0
		if c.RottingDays != nil {
			rotting = int(*c.RottingDays)
		}
		byID[c.ID] = &dealContext{winProbability: int(c.WinProbability), rottingDays: rotting, organisationName: c.OrganisationName}
	}
	next, err := q.NextActivities(ctx, db.NextActivitiesParams{WorkspaceID: workspace, DealIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the deals' next activities: %w", err)
	}
	for i := range next {
		if c := byID[*next[i].DealID]; c != nil {
			c.next = &next[i]
		}
	}
	people, err := q.ListDealPeople(ctx, db.ListDealPeopleParams{WorkspaceID: workspace, DealIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the deals' people: %w", err)
	}
	for _, p := range people {
		c := byID[p.DealID]
		c.people = append(c.people, Participant{PersonID: p.PersonID, Name: p.Name, Role: Role(p.Role), Deleted: p.DeletedAt != nil})
	}
	for i := range rows {
		c, ok := byID[rows[i].ID]
		if !ok {
			return nil, fmt.Errorf("deal %s: no stage", rows[i].ID) // the foreign key keeps one
		}
		if out[i], err = dealFrom(&rows[i], c, at); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// List is the deals of the rows as the deals' queries answer them (the list items of GET /v1/deals),
// read in the caller's tenant transaction, their flags as seen at now in loc. It serves the queries of
// other packages that choose deals by rules of their own (package report's deals behind a figure).
func List(ctx context.Context, q *db.Queries, workspace uuid.UUID, rows []db.Deal, now time.Time, loc *time.Location) ([]Deal, error) {
	return loadAll(ctx, q, workspace, rows, view{now: now, loc: loc})
}

// Reader runs the deals' queries in the actor's workspace: only deals of the business lines the actor
// may see (docs/SPEC.md R-2.6). The flags of the deals it answers are as seen now in its time zone
// (UTC unless In names another).
type Reader struct {
	store *store.Store
	now   func() time.Time
	loc   *time.Location
}

// ReaderOption configures a Reader.
type ReaderOption func(*Reader)

// WithClock sets the clock the flags are computed at (tests).
func WithClock(now func() time.Time) ReaderOption { return func(r *Reader) { r.now = now } }

// NewReader reads through the store.
func NewReader(st *store.Store, opts ...ReaderOption) *Reader {
	r := &Reader{store: st, now: time.Now, loc: time.UTC}
	for _, o := range opts {
		o(r)
	}
	return r
}

// In is the reader for a reader in the time zone: "today" and the days of rotting are its.
func (r *Reader) In(loc *time.Location) *Reader {
	c := *r
	c.loc = loc
	return &c
}

// view is the moment and zone the reader computes flags for.
func (r *Reader) view() view { return view{now: r.now(), loc: r.loc} }

// read runs fn in a transaction scoped to the actor's workspace.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	if err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) }); err != nil {
		return fmt.Errorf("deal: read: %w", err)
	}
	return nil
}

// Filter narrows a list of deals. Zero values filter nothing.
type Filter struct {
	BusinessLine, Pipeline, Stage, Owner, Organisation, Person uuid.UUID
	Status                                                     Status
	// Tags keeps the deals with every one of them, whatever their case.
	Tags []string
	// Deleted adds the deleted deals.
	Deleted bool
}

// Cursor is where a list of deals continues: after this deal (newest first).
type Cursor struct {
	ID uuid.UUID `json:"i"`
}

// Deals lists up to limit+1 deals, newest first, after the cursor (nil: from the first): the caller
// cuts the page and makes the next cursor from the last deal shown.
func (r *Reader) Deals(ctx context.Context, actor *command.Actor, f *Filter, after *Cursor, limit int) ([]Deal, error) {
	var out []Deal
	err := r.read(ctx, actor, func(q *db.Queries) error {
		p := db.ListDealsParams{
			WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: actor.LineList(), IncludeDeleted: f.Deleted,
			BusinessLineID: store.IDFilter(f.BusinessLine), PipelineID: store.IDFilter(f.Pipeline), StageID: store.IDFilter(f.Stage),
			OwnerID: store.IDFilter(f.Owner), OrganisationID: store.IDFilter(f.Organisation), PersonID: store.IDFilter(f.Person),
			Tags: lowerTags(f.Tags), RowLimit: store.RowLimit(limit),
		}
		if f.Status != "" {
			s := string(f.Status)
			p.Status = &s
		}
		if after != nil {
			p.AfterID = &after.ID
		}
		rows, err := q.ListDeals(ctx, p)
		if err != nil {
			return fmt.Errorf("list the deals: %w", err)
		}
		out, err = loadAll(ctx, q, actor.Workspace, rows, r.view())
		return err
	})
	return out, err
}

// Deal reads one deal, deleted or not; one of a line hidden from the actor is not found.
func (r *Reader) Deal(ctx context.Context, actor *command.Actor, id uuid.UUID) (Deal, error) {
	var out Deal
	err := r.read(ctx, actor, func(q *db.Queries) error {
		d, err := q.GetDeal(ctx, db.GetDealParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(d.BusinessLineID)) {
			return ErrDealNotFound
		}
		if err != nil {
			return fmt.Errorf("read the deal: %w", err)
		}
		all, err := loadAll(ctx, q, actor.Workspace, []db.Deal{d}, r.view())
		if err != nil {
			return err
		}
		out = all[0]
		return nil
	})
	return out, err
}

// BoardFilter narrows a board. Zero values filter nothing.
type BoardFilter struct {
	// Owner keeps the deals this member owns; Tags those with every one of them.
	Owner uuid.UUID
	Tags  []string
	// Stage gives only this stage's column (to read more of its cards).
	Stage uuid.UUID
}

// BoardCursor is where the column of stage Stage continues: after this rank and deal. It is used
// only with its own stage.
type BoardCursor struct {
	Stage uuid.UUID `json:"s"`
	Rank  string    `json:"r"`
	ID    uuid.UUID `json:"i"`
}

// Total is what the deals of a column in one currency are worth.
type Total struct {
	Currency           money.Code `json:"currency"`
	ValueMinor         int64      `json:"valueMinor" doc:"The sum of their values, in minor units"`
	WeightedValueMinor int64      `json:"weightedValueMinor" doc:"The sum of their weighted values, in minor units"`
}

// Column is a stage of the board: its open deals' count and totals per currency (no conversion, D15)
// and its first cards in rank order.
type Column struct {
	Stage      pipeline.Stage `json:"stage"`
	Count      int            `json:"count" doc:"The open deals of the stage the filters keep"`
	Totals     []Total        `json:"totals" nullable:"false" doc:"Per currency, by code"`
	Deals      []Deal         `json:"deals" nullable:"false" doc:"The first cards, in rank order"`
	NextCursor string         `json:"nextCursor,omitempty" doc:"Pass as cursor, with stage, to read the column's next cards; absent when there are no more"`
}

// BoardPipeline is the pipeline a board shows.
type BoardPipeline struct {
	ID             uuid.UUID           `json:"id"`
	BusinessLineID uuid.UUID           `json:"businessLineId"`
	Name           string              `json:"name"`
	MotionType     pipeline.MotionType `json:"motionType" enum:"consulting,saas_sales,generic"`
	Version        int64               `json:"version"`
	ArchivedAt     *time.Time          `json:"archivedAt,omitempty"`
}

// Board is a pipeline's board: a column per stage, in order (docs/SPEC.md R-3.6.8).
type Board struct {
	Pipeline BoardPipeline `json:"pipeline"`
	Stages   []Column      `json:"stages" nullable:"false"`
}

// Board reads a pipeline's board: per stage, the count and totals of its open deals (not deleted)
// that the filter keeps, and up to limit+1 of their cards after the cursor (nil: from the first), in
// rank order: the caller cuts each column and makes its next cursor. A pipeline of a line hidden from
// the actor is not found.
func (r *Reader) Board(ctx context.Context, actor *command.Actor, pipelineID uuid.UUID, f *BoardFilter, after *BoardCursor, limit int) (Board, error) {
	var out Board
	err := r.read(ctx, actor, func(q *db.Queries) error {
		p, err := q.GetPipeline(ctx, db.GetPipelineParams{WorkspaceID: actor.Workspace, ID: pipelineID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(p.BusinessLineID)) {
			return pipeline.ErrPipelineNotFound
		}
		if err != nil {
			return fmt.Errorf("read the pipeline: %w", err)
		}
		out.Pipeline = BoardPipeline{
			ID: p.ID, BusinessLineID: p.BusinessLineID, Name: p.Name, MotionType: pipeline.MotionType(p.MotionType),
			Version: p.Version, ArchivedAt: p.ArchivedAt,
		}
		stages, err := q.ListStages(ctx, db.ListStagesParams{WorkspaceID: actor.Workspace, PipelineIds: []uuid.UUID{p.ID}})
		if err != nil {
			return fmt.Errorf("read the stages: %w", err)
		}
		if f.Stage != uuid.Nil {
			stages = slices.DeleteFunc(stages, func(s db.Stage) bool { return s.ID != f.Stage })
			if len(stages) == 0 {
				return pipeline.ErrStageNotFound
			}
		}
		if out.Stages, err = columns(ctx, q, actor, &p, stages, f, after, limit, r.view()); err != nil {
			return err
		}
		return nil
	})
	return out, err
}

// columns are the board's columns of the stages.
func columns(ctx context.Context, q *db.Queries, actor *command.Actor, p *db.Pipeline, stages []db.Stage, f *BoardFilter, after *BoardCursor, limit int, at view) ([]Column, error) {
	owner, tags := store.IDFilter(f.Owner), lowerTags(f.Tags)
	values, err := q.BoardValues(ctx, db.BoardValuesParams{WorkspaceID: actor.Workspace, PipelineID: p.ID, OwnerID: owner, Tags: tags})
	if err != nil {
		return nil, fmt.Errorf("read the board's values: %w", err)
	}
	out := make([]Column, len(stages))
	for i := range stages {
		s := &stages[i]
		rotting := 0
		if s.RottingDays != nil {
			rotting = int(*s.RottingDays)
		}
		out[i].Stage = pipeline.Stage{
			ID: s.ID, PipelineID: s.PipelineID, Name: s.Name, Position: int(s.Position),
			WinProbability: int(s.WinProbability), RottingDays: rotting, Version: s.Version,
		}
		if out[i].Count, out[i].Totals, err = totals(values, s); err != nil {
			return nil, err
		}
		cards := db.BoardCardsParams{WorkspaceID: actor.Workspace, PipelineID: p.ID, StageID: s.ID, OwnerID: owner, Tags: tags, RowLimit: store.RowLimit(limit)}
		if after != nil {
			cards.AfterRank, cards.AfterID = &after.Rank, &after.ID
		}
		rows, err := q.BoardCards(ctx, cards)
		if err != nil {
			return nil, fmt.Errorf("read the board's cards: %w", err)
		}
		if out[i].Deals, err = loadAll(ctx, q, actor.Workspace, rows, at); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// maxExact is MaxExactMinor, for comparing sums.
var maxExact = big.NewInt(MaxExactMinor)

// totals are the count of the stage's deals among values and their totals per currency, by code.
func totals(values []db.BoardValuesRow, s *db.Stage) (int, []Total, error) {
	type sum struct{ value, weighted big.Int }
	sums := map[string]*sum{}
	count := 0
	for _, v := range values {
		if v.StageID != s.ID {
			continue
		}
		count++
		w, err := Weighted(v.ValueMinor, int(s.WinProbability))
		if err != nil {
			return 0, nil, err
		}
		t := sums[v.Currency]
		if t == nil {
			t = &sum{}
			sums[v.Currency] = t
		}
		t.value.Add(&t.value, big.NewInt(v.ValueMinor))
		t.weighted.Add(&t.weighted, big.NewInt(w))
	}
	out := make([]Total, 0, len(sums))
	for c, t := range sums {
		if t.value.Cmp(maxExact) > 0 || t.weighted.Cmp(maxExact) > 0 {
			return 0, nil, ErrTotalOutOfRange
		}
		out = append(out, Total{Currency: money.Code(c), ValueMinor: t.value.Int64(), WeightedValueMinor: t.weighted.Int64()})
	}
	slices.SortFunc(out, func(a, b Total) int { return strings.Compare(string(a.Currency), string(b.Currency)) })
	return count, out, nil
}

// lowerTags are tag filters as the queries compare them: trimmed and lower-case.
func lowerTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		if t = strings.ToLower(strings.TrimSpace(t)); t != "" {
			out = append(out, t)
		}
	}
	return out
}
