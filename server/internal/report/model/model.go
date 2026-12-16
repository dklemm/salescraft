// Package model is a pure Go reference implementation of the reports (docs/SPEC.md §3.16) over
// deals held in memory: the tests' oracle, which the SQL of package report is compared with, field by
// field, on random workspaces. It follows the spec's definitions as directly as it can, one deal at a
// time, and shares no code with the reports beyond the money arithmetic that defines a weighted value.
package model

import (
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/money"
)

// Stage is a stage of a pipeline.
type Stage struct {
	ID, Pipeline   uuid.UUID
	Position       int
	WinProbability int
}

// Deal is a deal as the reports see it.
type Deal struct {
	ID, Line, Pipeline, Stage uuid.UUID
	// Owner is uuid.Nil for a deal without an owner.
	Owner uuid.UUID
	// Motion is the deal's motion type: consulting, saas_sales or generic.
	Motion   string
	Currency string
	Value    int64
	// Unpriced is a value still lacking a motion field (deal.Value's Incomplete).
	Unpriced bool
	// Status is open, won or lost.
	Status  string
	Deleted bool
	// CreatedAt is when the deal was created; ClosedAt when it was last won or lost (zero while open).
	CreatedAt, ClosedAt time.Time
	// ExpectedClose is the expected close date as YYYY-MM-DD, "" for none.
	ExpectedClose string
	// LostReason is the reason of a lost deal.
	LostReason uuid.UUID
	// Entries are the stages the deal entered and when: the one it was created in, then each move.
	Entries []Entry
}

// Entry is a deal's entry into a stage.
type Entry struct {
	Stage uuid.UUID
	At    time.Time
}

// Lead is a lead as the reports see it.
type Lead struct {
	Line uuid.UUID
	// Source is how it came in; Status its status now: new, qualified, disqualified or converted.
	Source, Status string
	Deleted        bool
	CreatedAt      time.Time
}

// Workspace is the deals and stages of one workspace.
type Workspace struct {
	Deals  []Deal
	Stages []Stage
	Leads  []Lead
}

// Scope is the lines a reader may see: all of them, or Lines.
type Scope struct {
	All   bool
	Lines []uuid.UUID
}

func (s Scope) sees(line uuid.UUID) bool {
	if s.All {
		return true
	}
	for _, l := range s.Lines {
		if l == line {
			return true
		}
	}
	return false
}

// Filter narrows the deals; uuid.Nil filters nothing.
type Filter struct {
	BusinessLine, Pipeline, Owner uuid.UUID
}

// Key is what money figures are keyed by.
type Key struct {
	Currency, Kind string
}

// Amounts are the money of a key.
type Amounts struct {
	Total, Weighted int64
}

// Figures are deals counted and summed.
type Figures struct {
	Count, Unpriced int
	Money           map[Key]Amounts
}

func (f *Figures) add(d *Deal, weighted int64) {
	if f.Money == nil {
		f.Money = map[Key]Amounts{}
	}
	f.Count++
	if d.Unpriced {
		f.Unpriced++
	}
	k := Key{Currency: d.Currency, Kind: Kind(d.Motion)}
	a := f.Money[k]
	a.Total = mustAdd(a.Total, d.Value)
	a.Weighted = mustAdd(a.Weighted, weighted)
	f.Money[k] = a
}

func mustAdd(a, b int64) int64 {
	s, err := money.AddMinor(a, b)
	if err != nil {
		panic(err) // the tests' values stay far below int64
	}
	return s
}

// Kind is the value kind of a deal of the motion: arr for saas_sales, contract otherwise.
func Kind(motion string) string {
	if motion == "saas_sales" {
		return "arr"
	}
	return "contract"
}

// Weighted is a value × a win probability in percent, rounded half to even: crm-core's weighted value.
func Weighted(value int64, pct int) int64 {
	w, err := money.MulRound(value, money.Percent(int64(pct)))
	if err != nil {
		panic(err) // a percentage of a value fits
	}
	return w
}

// Pipeline is the pipeline report: rows by the grouping's id (uuid.Nil for the deals without an owner)
// and the total.
type Pipeline struct {
	Rows  map[uuid.UUID]Figures
	Total Figures
}

// PipelineReport is the open deals, not deleted, of the lines in scope that the filter keeps, grouped
// by stage, pipeline, businessLine, owner or none. By stage, every stage of the filter's pipeline has
// a row, deals or not; otherwise only groups with deals do, and none has no rows.
func PipelineReport(ws *Workspace, scope Scope, f Filter, groupBy string) Pipeline {
	stages := map[uuid.UUID]Stage{}
	for _, s := range ws.Stages {
		stages[s.ID] = s
	}
	out := Pipeline{Rows: map[uuid.UUID]Figures{}}
	if groupBy == "stage" {
		for _, s := range ws.Stages {
			if s.Pipeline == f.Pipeline {
				out.Rows[s.ID] = Figures{}
			}
		}
	}
	for i := range ws.Deals {
		d := &ws.Deals[i]
		if d.Status != "open" || !keeps(d, scope, f) {
			continue
		}
		w := Weighted(d.Value, stages[d.Stage].WinProbability)
		out.Total.add(d, w)
		if groupBy == "none" || groupBy == "" {
			continue
		}
		id := group(d, groupBy)
		row := out.Rows[id]
		row.add(d, w)
		out.Rows[id] = row
	}
	return out
}

// keeps reports whether a report counts the deal: not deleted, of a line in scope, kept by the filter.
func keeps(d *Deal, scope Scope, f Filter) bool {
	return !d.Deleted && scope.sees(d.Line) &&
		(f.BusinessLine == uuid.Nil || d.Line == f.BusinessLine) &&
		(f.Pipeline == uuid.Nil || d.Pipeline == f.Pipeline) &&
		(f.Owner == uuid.Nil || d.Owner == f.Owner)
}

// group is the row the deal is in by the grouping.
func group(d *Deal, groupBy string) uuid.UUID {
	switch groupBy {
	case "stage":
		return d.Stage
	case "pipeline":
		return d.Pipeline
	case "businessLine":
		return d.Line
	default:
		return d.Owner
	}
}
