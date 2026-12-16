package app

import (
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The reader's time zone and the record and line filters reach the readers over REST (docs/SPEC.md
// R-3.6.11, R-3.7.6, R-3.7.8, R-3.7.10): an activity due on Kiritimati's today is due today there and
// upcoming in Pago Pago (a day and an hour behind), in the activities, Today, a deal, the deals and
// the board; organisation and businessLine narrow the activities, and businessLine narrows Today,
// keeping the activities of no line (linked to neither a deal nor a lead).
func TestActivityZonesAndFiltersOverREST(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	layer := command.NewLayer(sc.st, Commands(sc.svc))
	run := func(name string, in any) any {
		t.Helper()
		res, rerr := layer.Run(t.Context(), owner, name, in, command.Options{})
		if rerr != nil {
			t.Fatalf("%s: %v", name, rerr)
		}
		return res.Output
	}
	newLine := func(name string) (workspace.BusinessLine, pipeline.Pipeline) {
		t.Helper()
		l, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: name, PipelineTemplate: pipeline.TemplateGeneric}).(workspace.BusinessLine)
		ps, perr := pipeline.NewReader(sc.st).Pipelines(t.Context(), owner, pipeline.Filter{BusinessLine: l.ID})
		if perr != nil || len(ps) != 1 {
			t.Fatalf("pipelines %v %v", ps, perr)
		}
		return l, ps[0]
	}
	lineA, pipeA := newLine("Partners")
	lineB, pipeB := newLine("Product")
	dealA, _ := run("deal.create", deal.CreateDealInput{PipelineID: pipeA.ID, Title: "Partnership"}).(deal.Deal)
	dealB, _ := run("deal.create", deal.CreateDealInput{PipelineID: pipeB.ID, Title: "Licence"}).(deal.Deal)
	anna, _ := run("person.create", contact.CreatePersonInput{Name: "Anna"}).(contact.PersonCreated)
	acme, _ := run("organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).(contact.OrganisationCreated)

	kiritimati, err := deal.Zone("Pacific/Kiritimati")
	if err != nil {
		t.Fatal(err)
	}
	pagoPago, err := deal.Zone("Pacific/Pago_Pago")
	if err != nil {
		t.Fatal(err)
	}
	days := func(d int) string { return time.Now().UTC().AddDate(0, 0, d).Format(time.DateOnly) }
	kiriDay := time.Now().In(kiritimati).Format(time.DateOnly)
	for _, a := range []struct {
		subject, day string
		links        activity.Links
	}{
		{"Kiritimati's today", kiriDay, activity.Links{DealID: &dealA.ID, PersonID: &anna.ID}},
		{"Org call", days(10), activity.Links{OrganisationID: &acme.ID}},
		{"A call", days(11), activity.Links{DealID: &dealA.ID}},
		{"B call", days(12), activity.Links{DealID: &dealB.ID}},
		{"B late", days(-2), activity.Links{DealID: &dealB.ID}},
	} {
		run("activity.create", activity.CreateActivityInput{ActivityFields: activity.ActivityFields{Type: "call", Subject: a.subject, DueDate: a.day}, Links: a.links})
	}
	get := func(path string) map[string]any {
		t.Helper()
		status, body := sc.query(path)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", path, status, body)
		}
		return body
	}
	subjects := func(list []any) []string {
		out := []string{}
		for _, r := range list {
			m, _ := r.(map[string]any)
			s, _ := m["subject"].(string)
			out = append(out, s)
		}
		return out
	}

	for path, want := range map[string][]string{
		"/v1/activities?organisation=" + acme.ID.String():  {"Org call"},
		"/v1/activities?businessLine=" + lineA.ID.String(): {"Kiritimati's today", "Org call", "A call"},
		"/v1/activities?businessLine=" + lineB.ID.String(): {"B late", "Org call", "B call"},
	} {
		if got := subjects(asList(get(path), "activities")); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
	if got := subjects(asList(get("/v1/today?businessLine="+lineA.ID.String()), "overdue")); len(got) != 0 {
		t.Errorf("today of line A: overdue %v, want none of line B", got)
	}
	if got := subjects(asList(get("/v1/today?businessLine="+lineB.ID.String()), "overdue")); !slices.Equal(got, []string{"B late"}) {
		t.Errorf("today of line B: overdue %v", got)
	}

	day, err := time.Parse(time.DateOnly, kiriDay)
	if err != nil {
		t.Fatal(err)
	}
	for zone, loc := range map[string]*time.Location{"Pacific%2FKiritimati": kiritimati, "Pacific%2FPago_Pago": pagoPago} {
		want := deal.DueOf(&day, nil, false, time.Now(), loc)
		if (loc == kiritimati) != (want == deal.DueToday) {
			t.Fatalf("%s: Kiritimati's today is %s", zone, want)
		}
		list := asList(get("/v1/activities?person="+anna.ID.String()+"&tz="+zone), "activities")
		if a, _ := list[0].(map[string]any); len(list) != 1 || a["due"] != string(want) {
			t.Errorf("%s: the activity %v, want due %s", zone, list, want)
		}
		dueToday := subjects(asList(get("/v1/activities?due=today&tz="+zone), "activities"))
		inToday := subjects(asList(get("/v1/today?tz="+zone), "today"))
		if slices.Contains(dueToday, "Kiritimati's today") != (want == deal.DueToday) || slices.Contains(inToday, "Kiritimati's today") != (want == deal.DueToday) {
			t.Errorf("%s: due=today %v, Today %v, the activity being %s", zone, dueToday, inToday, want)
		}

		cards := map[string]map[string]any{}
		for _, d := range asList(get("/v1/deals?tz="+zone), "deals") {
			m, _ := d.(map[string]any)
			cards["list"] = pickDeal(cards["list"], m, dealA.ID.String())
		}
		cards["one"] = get("/v1/deals/" + dealA.ID.String() + "?tz=" + zone)
		for _, col := range asList(get("/v1/pipelines/"+pipeA.ID.String()+"/board?tz="+zone), "stages") {
			c, _ := col.(map[string]any)
			for _, d := range asList(c, "deals") {
				m, _ := d.(map[string]any)
				cards["board"] = pickDeal(cards["board"], m, dealA.ID.String())
			}
		}
		for where, d := range cards {
			next, _ := d["nextActivity"].(map[string]any)
			if next == nil || next["subject"] != "Kiritimati's today" || next["due"] != string(want) {
				t.Errorf("%s, %s: the deal's next activity %v, want due %s", zone, where, next, want)
			}
		}
	}
}

// pickDeal is the deal with the id: m when it is that deal, else what was picked already.
func pickDeal(picked, m map[string]any, id string) map[string]any {
	if m["id"] == id {
		return m
	}
	return picked
}
