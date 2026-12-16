package app

import (
	"context"
	"fmt"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/period"
)

// The refusals and failures the reports describe.
const (
	reportNotFound = "business_line_not_found, pipeline_not_found: the filter names a line or pipeline that does not exist or that you may not see; member_not_found: owner is no member."
	reportTimeout  = "report_timeout: the report ran past its time limit (a failure of the server); try again, or narrow it."
)

// reportPeriodInvalid is the 422 of the reports over a period, its limit from period.MaxYears.
var reportPeriodInvalid = fmt.Sprintf("invalid_input: tz is no IANA zone, one date without the other, to before from, to on or after from plus %d years, groupBy stage. amount_out_of_range: a figure is beyond what the API can answer exactly (2^53-1 minor units); narrow the report.", period.MaxYears)

// reportQueries are the reports (docs/SPEC.md §3.16), read by reports.
func reportQueries(reports *report.Reader) []httpapi.Query {
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "pipeline.snapshot", Path: "reports/pipeline", Tag: "report", Summary: "Report the open pipeline",
			Description: "The open deals (not deleted) of the business lines you may see, now, narrowed by businessLine, pipeline and owner: per row (stage, pipeline, line or owner) and in total, their count, how many are unpriced (value still lacking a motion field), and per currency and value kind (arr for SaaS deals, contract for consulting and generic ones; never added to each other, no conversion) their value and weighted value (each deal's value × its stage's win probability, rounded half to even, then summed: a stage's figures equal the board's). Every member and agent may read it.",
			Errors: map[string]string{
				"404": reportNotFound,
				"422": "invalid_input: groupBy=stage without pipeline. amount_out_of_range: a figure is beyond what the API can answer exactly (2^53-1 minor units); narrow the report.",
			},
			Unavailable: reportTimeout,
		}, func(ctx context.Context, actor *command.Actor, in report.PipelineInput) (report.PipelineReport, error) {
			return reports.Pipeline(ctx, actor, &in)
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "forecast", Path: "reports/forecast", Tag: "report", Summary: "Report the forecast",
			Description: "The deals (not deleted) of the business lines you may see, narrowed by businessLine, pipeline and owner, over a period (from and to, calendar dates in tz; neither: this quarter) cut into buckets (interval: week, ISO from Monday; month, the default; quarter): per bucket, the deals won in it (status won, close time in it: count, unpriced, and per currency and value kind their value) and the open deals expected to close in it, today (in tz) or later (count, unpriced, value and weighted value: each deal's value × its stage's win probability, rounded half to even, then summed). Apart from the buckets, whatever the period: the open deals overdue (expected close date before today) and those without an expected close date. Money is per currency and kind (arr for SaaS deals, contract for consulting and generic ones), never added across, no conversion. groupBy splits every bucket and both apart into rows. Every member and agent may read it.",
			Errors: map[string]string{
				"404": reportNotFound,
				"422": reportPeriodInvalid,
			},
			Unavailable: reportTimeout,
		}, func(ctx context.Context, actor *command.Actor, in report.ForecastInput) (report.ForecastReport, error) {
			return reports.Forecast(ctx, actor, &in)
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "win_loss", Path: "reports/win-loss", Tag: "report", Summary: "Report the won and lost deals",
			Description: "The deals (not deleted) of the business lines you may see, narrowed by businessLine, pipeline and owner, won or lost in a period (from and to, calendar dates in tz; neither: this quarter; a deal reopened and closed again counts once, at its latest close, with its current status): the won and lost counts and the win rate (won / (won + lost)); per currency and value kind (arr for SaaS deals, contract for consulting and generic ones; never added across, no conversion) the won and lost values, the win rate by value and the average won deal (rounded half to even); the sales cycle of the won deals (close time minus creation, median and mean in days to 1 place); the lost deals by lost reason, archived reasons included. Rates are decimal strings to 4 places, null when their denominator is 0 (nothing closed, or for the rate by value, no value closed), with their numerator and denominator. groupBy adds rows; interval (week, month, quarter) adds a series of the same figures per bucket. Every member and agent may read it.",
			Errors: map[string]string{
				"404": reportNotFound,
				"422": reportPeriodInvalid,
			},
			Unavailable: reportTimeout,
		}, func(ctx context.Context, actor *command.Actor, in report.WinLossInput) (report.WinLossReport, error) {
			return reports.WinLoss(ctx, actor, &in)
		}),
	}
}
