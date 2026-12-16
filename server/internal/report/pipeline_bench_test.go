package report_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/period"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// benchSQL fills the workspace ($1) to the sizes reports are built for (docs/proposals/reports.md §5):
// 5,000 open deals spread over the stages of the template deal's ($2) pipeline, 50,000 closed ones
// (won and lost), and 200,000 stage changes.
var benchSQL = []string{
	`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, amount_minor, rank, created_by_kind,
                   expected_close_date)
SELECT d.workspace_id, uuidv7(), d.business_line_id, d.pipeline_id,
       (SELECT s.id FROM stages s WHERE s.workspace_id = d.workspace_id AND s.pipeline_id = d.pipeline_id ORDER BY s.position OFFSET g % 5 LIMIT 1),
       d.motion_type, 'Open ' || g, (ARRAY['EUR','CHF','USD'])[g % 3 + 1], g * 1000, g || 'r', 'system',
       CASE WHEN g % 7 <> 0 THEN current_date + (g % 400 - 100) END
FROM deals d, generate_series(1, 5000) g
WHERE d.workspace_id = $1 AND d.id = $2`,
	`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, amount_minor, rank, created_by_kind,
                   created_at, status, won_at, lost_at, lost_reason_id)
SELECT d.workspace_id, uuidv7(), d.business_line_id, d.pipeline_id, d.stage_id, d.motion_type, 'Closed ' || g, d.currency, g * 1000,
       g || 'c', 'system', now() - g * interval '10 minutes' - (g % 90) * interval '1 day', CASE WHEN g % 2 = 0 THEN 'won' ELSE 'lost' END,
       CASE WHEN g % 2 = 0 THEN now() - g * interval '10 minutes' END, CASE WHEN g % 2 = 1 THEN now() - g * interval '10 minutes' END,
       CASE WHEN g % 2 = 1 THEN (SELECT id FROM lost_reasons WHERE workspace_id = d.workspace_id LIMIT 1) END
FROM deals d, generate_series(1, 50000) g
WHERE d.workspace_id = $1 AND d.id = $2`,
	`INSERT INTO deal_stage_changes (workspace_id, id, deal_id, from_stage_id, to_stage_id, changed_at, actor_kind)
SELECT d.workspace_id, uuidv7(), d.id, NULL, d.stage_id, d.created_at, 'system'
FROM deals d, generate_series(1, 4) g
WHERE d.workspace_id = $1`,
}

// benchWorkspace is a workspace of the expected size (benchSQL), its owner and its pipeline.
func benchWorkspace(b *testing.B) (env, cast, pipeline.Pipeline) {
	b.Helper()
	e := newEnv(b)
	c := e.newCast(b)
	_, p := e.newLine(b, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	template := mustRun[deal.Deal](b, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Template", Motion: deal.Motion{AmountMinor: i64(100)}})
	e.lostReason(b, c.owner)
	err := e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		for _, s := range benchSQL {
			args := []any{c.ws, template.ID}
			if !strings.Contains(s, "$2") {
				args = args[:1]
			}
			if _, err := tx.Exec(context.Background(), s, args...); err != nil {
				return err
			}
		}
		_, err := tx.Exec(context.Background(), "ANALYZE deals")
		return err
	})
	if err != nil {
		b.Fatalf("seed: %v", err)
	}
	return e, c, p
}

// BenchmarkPipelineReport reads the pipeline report in a workspace of the expected size, by stage of
// one pipeline and by owner over every line: the API budget is 300 ms at p95
// (.agents/review-context.md). Run with go test -bench Report ./internal/report/. On the
// development machine (2026-12-15) each takes about 33 ms, with the indexes crm-core made: the report
// needs none of its own.
func BenchmarkPipelineReport(b *testing.B) {
	e, c, p := benchWorkspace(b)
	for _, in := range []*report.PipelineInput{
		{FilterInput: report.FilterInput{Pipeline: p.ID}, GroupBy: report.GroupStage},
		{GroupBy: report.GroupOwner},
	} {
		b.Run(string(in.GroupBy), func(b *testing.B) {
			for b.Loop() {
				r, err := e.reports.Pipeline(b.Context(), c.owner, in)
				if err != nil || r.Total.Count != 5001 {
					b.Fatalf("report: %d deals, %v", r.Total.Count, err)
				}
			}
		})
	}
}

// BenchmarkForecastReport reads the forecast of the last and the next six months by week, and by
// month by owner, in a workspace of the expected size (docs/SPEC.md §4.4, "Reports").
func BenchmarkForecastReport(b *testing.B) {
	e, c, _ := benchWorkspace(b)
	today := period.Today(time.Now(), time.UTC)
	span := report.PeriodInput{From: today.AddMonths(-6).String(), To: today.AddMonths(6).String()}
	for _, in := range []*report.ForecastInput{
		{PeriodInput: span, IntervalInput: report.IntervalInput{Interval: period.Week}},
		{PeriodInput: span, GroupBy: report.GroupOwner},
	} {
		b.Run(string(in.Or(period.Month))+"-"+string(in.GroupBy), func(b *testing.B) {
			for b.Loop() {
				r, err := e.reports.Forecast(b.Context(), c.owner, in)
				if err != nil || r.Total.Won.Count == 0 || r.Total.Open.Count == 0 {
					b.Fatalf("forecast: %+v, %v", r.Total, err)
				}
			}
		})
	}
}

// BenchmarkWinLossReport reads the won/lost report of the last year with a monthly series, and by
// owner, in a workspace of the expected size.
func BenchmarkWinLossReport(b *testing.B) {
	e, c, _ := benchWorkspace(b)
	today := period.Today(time.Now(), time.UTC)
	year := report.PeriodInput{From: today.AddMonths(-12).String(), To: today.String()}
	for _, in := range []*report.WinLossInput{
		{PeriodInput: year, IntervalInput: report.IntervalInput{Interval: period.Month}},
		{PeriodInput: year, GroupBy: report.GroupOwner},
	} {
		b.Run(string(in.Interval)+"-"+string(in.GroupBy), func(b *testing.B) {
			for b.Loop() {
				r, err := e.reports.WinLoss(b.Context(), c.owner, in)
				if err != nil || r.Total.Won+r.Total.Lost < 50_000 {
					b.Fatalf("won/lost: %d won, %d lost, %v", r.Total.Won, r.Total.Lost, err)
				}
			}
		})
	}
}
