package model

import (
	"math/big"
	"slices"

	"github.com/google/uuid"
)

// Funnel is the stage funnel of a pipeline: the cohort, its deals by status now, and per stage in
// position order how many reached it and the conversion onwards.
type Funnel struct {
	Cohort, Open, Won, Lost int
	// WinRate is Won / Cohort to 4 places, "" for an empty cohort.
	WinRate string
	// Reached is per stage, in position order, the cohort deals that reached it.
	Reached []int
	// Conversion is per stage Reached of the next / Reached of it (the last: Won / Reached of it), to 4
	// places, "" when it reached none.
	Conversion []string
}

// FunnelReport is the funnel of the filter's pipeline over the span: the deals kept (keeps) whose first
// entry into one of the pipeline's stages is in the span, each reaching every stage up to the furthest
// it entered by position, a won deal every stage.
func FunnelReport(ws *Workspace, scope Scope, f Filter, span *Span) Funnel {
	var stages []Stage
	for _, s := range ws.Stages {
		if s.Pipeline == f.Pipeline {
			stages = append(stages, s)
		}
	}
	slices.SortFunc(stages, func(a, b Stage) int { return a.Position - b.Position })
	positions := map[uuid.UUID]int{}
	last := 0
	for _, s := range stages {
		positions[s.ID] = s.Position
		last = max(last, s.Position)
	}
	out := Funnel{Reached: make([]int, len(stages)), Conversion: make([]string, len(stages))}
	for i := range ws.Deals {
		d := &ws.Deals[i]
		if !keeps(d, scope, f) {
			continue
		}
		entered, reach := false, 0
		var first Entry
		for _, e := range d.Entries {
			pos, ok := positions[e.Stage]
			if !ok {
				continue
			}
			if !entered || e.At.Before(first.At) {
				first, entered = e, true
			}
			reach = max(reach, pos)
		}
		if !entered || !span.holds(first.At) {
			continue
		}
		out.Cohort++
		switch d.Status {
		case "won":
			out.Won++
			reach = last
		case "lost":
			out.Lost++
		default:
			out.Open++
		}
		for j, s := range stages {
			if reach >= s.Position {
				out.Reached[j]++
			}
		}
	}
	out.WinRate = rate(out.Won, out.Cohort)
	for j := range stages {
		next := out.Won
		if j+1 < len(stages) {
			next = out.Reached[j+1]
		}
		out.Conversion[j] = rate(next, out.Reached[j])
	}
	return out
}

// rate is num / den to 4 places, "" when den is 0.
func rate(num, den int) string {
	if den == 0 {
		return ""
	}
	return Round(big.NewRat(int64(num), int64(den)), 4)
}

// LeadFigures are leads counted by their status now, and the share converted.
type LeadFigures struct {
	Created, Converted, Disqualified, Open int
	// Rate is Converted / Created to 4 places, "" without leads.
	Rate string
}

// Leads is the lead conversion: in total and by source.
type Leads struct {
	Total   LeadFigures
	Sources map[string]LeadFigures
}

// LeadsReport is the leads, not deleted, of the lines in scope (and of the line, unless uuid.Nil)
// created in the span, in total and by source.
func LeadsReport(ws *Workspace, scope Scope, line uuid.UUID, span *Span) Leads {
	out := Leads{Sources: map[string]LeadFigures{}}
	count := func(f *LeadFigures, l *Lead) {
		f.Created++
		switch l.Status {
		case "converted":
			f.Converted++
		case "disqualified":
			f.Disqualified++
		default:
			f.Open++
		}
	}
	for i := range ws.Leads {
		l := &ws.Leads[i]
		if l.Deleted || !scope.sees(l.Line) || (line != uuid.Nil && l.Line != line) || !span.holds(l.CreatedAt) {
			continue
		}
		count(&out.Total, l)
		s := out.Sources[l.Source]
		count(&s, l)
		out.Sources[l.Source] = s
	}
	out.Total.Rate = rate(out.Total.Converted, out.Total.Created)
	for k, s := range out.Sources {
		s.Rate = rate(s.Converted, s.Created)
		out.Sources[k] = s
	}
	return out
}
