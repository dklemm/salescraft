package model_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/report/model"
)

// The model's funnel, by hand (docs/SPEC.md R-3.16.11): a pipeline of three stages and a deleted one
// (gone, not among the stages), deals that entered it in or before January.
func TestFunnelReport(t *testing.T) {
	line, p, other := uuid.New(), uuid.New(), uuid.New()
	a, b, c, gone, elsewhere := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	at := func(day int) time.Time { return time.Date(2027, time.January, day, 12, 0, 0, 0, time.UTC) }
	deal := func(status string, entries ...model.Entry) model.Deal {
		return model.Deal{ID: uuid.New(), Line: line, Pipeline: p, Status: status, Entries: entries}
	}
	ws := model.Workspace{
		Stages: []model.Stage{{ID: c, Pipeline: p, Position: 3}, {ID: a, Pipeline: p, Position: 1}, {ID: b, Pipeline: p, Position: 2}, {ID: elsewhere, Pipeline: other, Position: 1}},
		Deals: []model.Deal{
			deal("open", model.Entry{Stage: a, At: at(2)}),                                   // reach 1
			deal("open", model.Entry{Stage: a, At: at(3)}, model.Entry{Stage: c, At: at(4)}), // skipped b: reach 3
			deal("lost", model.Entry{Stage: b, At: at(5)}, model.Entry{Stage: gone, At: at(6)}),
			deal("won", model.Entry{Stage: a, At: at(7)}), // won: reaches every stage
			// Moved in from another pipeline in January: its first entry here is the move.
			deal("open", model.Entry{Stage: elsewhere, At: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)}, model.Entry{Stage: b, At: at(8)}),
			// Entered in December: not of January's cohort.
			deal("open", model.Entry{Stage: a, At: time.Date(2026, time.December, 31, 0, 0, 0, 0, time.UTC)}, model.Entry{Stage: c, At: at(9)}),
			{ID: uuid.New(), Line: line, Pipeline: p, Status: "open", Deleted: true, Entries: []model.Entry{{Stage: a, At: at(2)}}},
		},
	}
	jan := model.Span{Start: at(1).Add(-12 * time.Hour), End: time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)}
	got := model.FunnelReport(&ws, model.Scope{All: true}, model.Filter{Pipeline: p}, &jan)
	// Reach: 1, 3, 2, 3 (won), 2. Reached: 5, 4, 2; conversions 4/5, 2/4, then won 1/2.
	want := model.Funnel{Cohort: 5, Open: 3, Won: 1, Lost: 1, WinRate: "0.2000", Reached: []int{5, 4, 2}, Conversion: []string{"0.8000", "0.5000", "0.5000"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("funnel\n got  %+v\n want %+v", got, want)
	}
	if empty := model.FunnelReport(&ws, model.Scope{Lines: []uuid.UUID{uuid.New()}}, model.Filter{Pipeline: p}, &jan); empty.Cohort != 0 || empty.WinRate != "" || empty.Conversion[0] != "" {
		t.Errorf("a line out of scope: %+v", empty)
	}
}

// The model's lead conversion, by hand: by source and in total, deleted leads, leads of other lines
// and outside the period left out.
func TestLeadsReport(t *testing.T) {
	line, other := uuid.New(), uuid.New()
	in := time.Date(2027, time.January, 10, 0, 0, 0, 0, time.UTC)
	span := model.Span{Start: time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), End: time.Date(2027, time.February, 1, 0, 0, 0, 0, time.UTC)}
	ws := model.Workspace{Leads: []model.Lead{
		{Line: line, Source: "manual", Status: "converted", CreatedAt: in},
		{Line: line, Source: "manual", Status: "new", CreatedAt: in},
		{Line: line, Source: "manual", Status: "qualified", CreatedAt: in},
		{Line: line, Source: "ingest", Status: "disqualified", CreatedAt: in},
		{Line: line, Source: "ingest", Status: "converted", CreatedAt: in, Deleted: true},
		{Line: line, Source: "ingest", Status: "converted", CreatedAt: span.End},
		{Line: other, Source: "api", Status: "converted", CreatedAt: in},
	}}
	got := model.LeadsReport(&ws, model.Scope{All: true}, line, &span)
	want := model.Leads{
		Total: model.LeadFigures{Created: 4, Converted: 1, Disqualified: 1, Open: 2, Rate: "0.2500"},
		Sources: map[string]model.LeadFigures{
			"manual": {Created: 3, Converted: 1, Open: 2, Rate: "0.3333"},
			"ingest": {Created: 1, Disqualified: 1, Rate: "0.0000"},
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("leads\n got  %+v\n want %+v", got, want)
	}
	if all := model.LeadsReport(&ws, model.Scope{Lines: []uuid.UUID{other}}, uuid.Nil, &span); all.Total.Created != 1 || all.Total.Rate != "1.0000" {
		t.Errorf("only the other line: %+v", all)
	}
}

// Property: whatever the entries, reached never increases from a stage to the next, the first stage's
// is the cohort, and the cohort is its open, won and lost deals.
func TestFunnelInvariants(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		p := uuid.New()
		n := rapid.IntRange(1, 6).Draw(t, "stages")
		ws := model.Workspace{}
		for i := range n {
			ws.Stages = append(ws.Stages, model.Stage{ID: uuid.New(), Pipeline: p, Position: i + 1})
		}
		start := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
		for range rapid.IntRange(0, 20).Draw(t, "deals") {
			d := model.Deal{Pipeline: p, Status: rapid.SampledFrom([]string{"open", "won", "lost"}).Draw(t, "status")}
			for range rapid.IntRange(1, 4).Draw(t, "entries") {
				d.Entries = append(d.Entries, model.Entry{
					Stage: ws.Stages[rapid.IntRange(0, n-1).Draw(t, "stage")].ID,
					At:    start.Add(time.Duration(rapid.IntRange(-10, 40).Draw(t, "day")) * 24 * time.Hour),
				})
			}
			ws.Deals = append(ws.Deals, d)
		}
		f := model.FunnelReport(&ws, model.Scope{All: true}, model.Filter{Pipeline: p}, &model.Span{Start: start, End: start.AddDate(0, 1, 0)})
		if f.Reached[0] != f.Cohort || f.Open+f.Won+f.Lost != f.Cohort {
			t.Fatalf("funnel %+v", f)
		}
		for i := 1; i < n; i++ {
			if f.Reached[i] > f.Reached[i-1] {
				t.Fatalf("reached increases: %v", f.Reached)
			}
		}
		if f.Reached[n-1] < f.Won {
			t.Fatalf("fewer reached the last stage than won: %+v", f)
		}
	})
}
