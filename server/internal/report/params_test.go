package report_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/report"
	"github.com/chaordic-io/crm/server/internal/report/period"
)

// A period's parameters (docs/SPEC.md R-3.16.5): both dates or neither (this quarter in the zone,
// docs/assumptions/reports.md#a5); real dates, in order, under five years apart; a real zone. Every
// refusal is 422 invalid_input naming the parameter.
func TestPeriodInput(t *testing.T) {
	now, err := time.Parse(time.RFC3339, "2027-03-31T23:30:00Z")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		in             report.PeriodInput
		from, to, zone string
		refused        string
	}{
		{in: report.PeriodInput{}, from: "2027-01-01", to: "2027-03-31", zone: "UTC"},
		// 23:30 UTC on 31 March is 1 April in Zurich: this quarter there is the second.
		{in: report.PeriodInput{TZ: "Europe/Zurich"}, from: "2027-04-01", to: "2027-06-30", zone: "Europe/Zurich"},
		{in: report.PeriodInput{From: "2027-02-01", To: "2027-02-01", TZ: "America/New_York"}, from: "2027-02-01", to: "2027-02-01", zone: "America/New_York"},
		{in: report.PeriodInput{From: "2027-02-01"}, refused: "from, to:"},
		{in: report.PeriodInput{To: "2027-02-01"}, refused: "from, to:"},
		{in: report.PeriodInput{From: "2027-02-30", To: "2027-03-01"}, refused: "from:"},
		{in: report.PeriodInput{From: "2027-02-01", To: "1 March"}, refused: "to:"},
		{in: report.PeriodInput{From: "2027-02-02", To: "2027-02-01"}, refused: "to: to is before from"},
		{in: report.PeriodInput{From: "2027-01-01", To: "2031-12-31"}, from: "2027-01-01", to: "2031-12-31", zone: "UTC"},
		{in: report.PeriodInput{From: "2027-01-01", To: "2032-01-01"}, refused: "to: a period is at most 5 years"},
		{in: report.PeriodInput{TZ: "Mars/Olympus"}, refused: "tz:"},
		{in: report.PeriodInput{TZ: "Local"}, refused: "tz:"},
	} {
		p, err := c.in.Resolve(now)
		if c.refused != "" {
			e, ok := err.(*command.Error) //nolint:errorlint // Resolve answers the refusal itself
			if !ok || e.Code != command.CodeInvalidInput || !strings.HasPrefix(e.Detail, c.refused) {
				t.Errorf("%+v: %v, want invalid_input %q", c.in, err, c.refused)
			}
			continue
		}
		if err != nil || p.From.String() != c.from || p.To.String() != c.to || p.Loc.String() != c.zone || !p.Start.Equal(p.From.Start(p.Loc)) {
			t.Errorf("%+v: %s to %s in %v (%v), want %s to %s in %s", c.in, p.From, p.To, p.Loc, err, c.from, c.to, c.zone)
		}
	}
}

func TestIntervalInput(t *testing.T) {
	if got := (report.IntervalInput{}).Or(period.Month); got != period.Month {
		t.Errorf("absent: %s", got)
	}
	if got := (report.IntervalInput{Interval: period.Week}).Or(period.Month); got != period.Week {
		t.Errorf("week: %s", got)
	}
}

// The published doc of to states the limit period.New enforces: under period.MaxYears years after from
// (docs/SPEC.md R-3.16.5), so the contract follows the constant.
func TestPeriodInputToDocStatesTheLimit(t *testing.T) {
	f, ok := reflect.TypeFor[report.PeriodInput]().FieldByName("To")
	if !ok {
		t.Fatal("PeriodInput has no To")
	}
	if want := fmt.Sprintf("under %d years after it", period.MaxYears); !strings.Contains(f.Tag.Get("doc"), want) {
		t.Errorf("to's doc %q, want it to say %q", f.Tag.Get("doc"), want)
	}
}
