package report_test

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// benchSQL fills the workspace ($1) to the sizes reports are built for (docs/proposals/reports.md §5):
// 5,000 open deals spread over the stages of the template deal's ($2) pipeline, 50,000 closed ones
// (won and lost), and 200,000 stage changes.
var benchSQL = []string{
	`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, amount_minor, rank, created_by_kind)
SELECT d.workspace_id, uuidv7(), d.business_line_id, d.pipeline_id,
       (SELECT s.id FROM stages s WHERE s.workspace_id = d.workspace_id AND s.pipeline_id = d.pipeline_id ORDER BY s.position OFFSET g % 5 LIMIT 1),
       d.motion_type, 'Open ' || g, (ARRAY['EUR','CHF','USD'])[g % 3 + 1], g * 1000, g || 'r', 'system'
FROM deals d, generate_series(1, 5000) g
WHERE d.workspace_id = $1 AND d.id = $2`,
	`INSERT INTO deals (workspace_id, id, business_line_id, pipeline_id, stage_id, motion_type, title, currency, amount_minor, rank, created_by_kind,
                   status, won_at, lost_at, lost_reason_id)
SELECT d.workspace_id, uuidv7(), d.business_line_id, d.pipeline_id, d.stage_id, d.motion_type, 'Closed ' || g, d.currency, g * 1000,
       g || 'c', 'system', CASE WHEN g % 2 = 0 THEN 'won' ELSE 'lost' END,
       CASE WHEN g % 2 = 0 THEN now() - g * interval '10 minutes' END, CASE WHEN g % 2 = 1 THEN now() - g * interval '10 minutes' END,
       CASE WHEN g % 2 = 1 THEN (SELECT id FROM lost_reasons WHERE workspace_id = d.workspace_id LIMIT 1) END
FROM deals d, generate_series(1, 50000) g
WHERE d.workspace_id = $1 AND d.id = $2`,
	`INSERT INTO deal_stage_changes (workspace_id, id, deal_id, from_stage_id, to_stage_id, changed_at, actor_kind)
SELECT d.workspace_id, uuidv7(), d.id, NULL, d.stage_id, d.created_at, 'system'
FROM deals d, generate_series(1, 4) g
WHERE d.workspace_id = $1`,
}

// BenchmarkPipelineReport reads the pipeline report in a workspace of the expected size, by stage of
// one pipeline and by owner over every line: the API budget is 300 ms at p95
// (.agents/review-context.md). Run with go test -bench PipelineReport ./internal/report/. On the
// development machine (2026-12-15) each takes about 33 ms, with the indexes crm-core made: the report
// needs none of its own.
func BenchmarkPipelineReport(b *testing.B) {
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
