package app

import (
	"net/http"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The activity queries over REST (docs/SPEC.md R-3.7.1, R-3.7.8 to R-3.7.10): GET /v1/activity-types,
// GET /v1/activities with its filters and pages, GET /v1/today and GET /v1/timeline, each in the
// reader's time zone (tz), which must be an IANA name; and the deal queries' flags in that zone.
func TestActivityQueriesOverREST(t *testing.T) {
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
	line, _ := run("business_line.create", workspace.CreateBusinessLineInput{Name: "Partners", PipelineTemplate: pipeline.TemplateGeneric}).(workspace.BusinessLine)
	pipes, err := pipeline.NewReader(sc.st).Pipelines(t.Context(), owner, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(pipes) != 1 {
		t.Fatalf("pipelines %v %v", pipes, err)
	}
	d, _ := run("deal.create", deal.CreateDealInput{PipelineID: pipes[0].ID, Title: "Partnership"}).(deal.Deal)
	anna, _ := run("person.create", contact.CreatePersonInput{Name: "Anna"}).(contact.PersonCreated)
	run("activity_type.create", activity.CreateActivityTypeInput{Key: "demo", Label: "Demo"})
	yesterday := time.Now().UTC().AddDate(0, 0, -1).Format(time.DateOnly)
	for i, s := range []string{"First", "Second", "Third"} {
		run("activity.create", activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: "call", Subject: s, DueDate: time.Now().UTC().AddDate(0, 0, 10+i).Format(time.DateOnly)},
			Links:          activity.Links{DealID: &d.ID},
		})
	}
	late, _ := run("activity.create", activity.CreateActivityInput{
		ActivityFields: activity.ActivityFields{Type: "task", Subject: "Late", DueDate: yesterday}, Links: activity.Links{PersonID: &anna.ID},
	}).(activity.Activity)
	run("note.create", activity.CreateNoteInput{Body: "Hello", Links: activity.Links{DealID: &d.ID}})

	subjectsOf := func(path string) ([]string, map[string]any) {
		t.Helper()
		status, body := sc.query(path)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", path, status, body)
		}
		out := []string{}
		for _, r := range asList(body, "activities") {
			m, _ := r.(map[string]any)
			s, _ := m["subject"].(string)
			out = append(out, s)
		}
		return out, body
	}
	if status, body := sc.query("/v1/activity-types"); status != http.StatusOK || len(asList(body, "activityTypes")) != 6 {
		t.Errorf("activity types: %d %v", status, body)
	}
	for path, want := range map[string][]string{
		"/v1/activities":                                 {"Late", "First", "Second", "Third"},
		"/v1/activities?due=overdue":                     {"Late"},
		"/v1/activities?due=upcoming&tz=Europe%2FZurich": {"First", "Second", "Third"},
		"/v1/activities?due=done":                        {},
		"/v1/activities?deal=" + d.ID.String():           {"First", "Second", "Third"},
		"/v1/activities?person=" + anna.ID.String():      {"Late"},
		"/v1/activities?assignee=" + owner.ID.String():   {"Late", "First", "Second", "Third"},
		"/v1/activities?assignee=" + uuid.NewString():    {},
	} {
		if got, _ := subjectsOf(path); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
	first, body := subjectsOf("/v1/activities?limit=3")
	next, _ := body["nextCursor"].(string)
	if len(first) != 3 || next == "" {
		t.Fatalf("first page %v %v", first, body)
	}
	if rest, _ := subjectsOf("/v1/activities?limit=3&cursor=" + url.QueryEscape(next)); !slices.Equal(rest, []string{"Third"}) {
		t.Errorf("second page %v", rest)
	}

	status, body := sc.query("/v1/today?tz=Pacific%2FAuckland")
	if overdue := asList(body, "overdue"); status != http.StatusOK || len(overdue) != 1 {
		t.Errorf("today: %d %v", status, body)
	}
	if missing := asList(body, "dealsWithoutNextActivity"); len(missing) != 0 {
		t.Errorf("deals without a next activity: %v", missing)
	}
	run("activity.complete", activity.CompleteActivityInput{ActivityID: late.ID})

	status, body = sc.query("/v1/timeline?entityType=deal&entityId=" + d.ID.String() + "&limit=1")
	items, planned := asList(body, "items"), asList(body, "planned")
	next, _ = body["nextCursor"].(string)
	if status != http.StatusOK || len(items) != 1 || len(planned) != 3 || next == "" {
		t.Fatalf("timeline: %d %v", status, body)
	}
	if it, _ := items[0].(map[string]any); it["kind"] != "note" {
		t.Errorf("the newest item %v", it)
	}
	_, body = sc.query("/v1/timeline?entityType=deal&entityId=" + d.ID.String() + "&limit=1&cursor=" + url.QueryEscape(next))
	if items = asList(body, "items"); len(items) != 1 || len(asList(body, "planned")) != 0 {
		t.Errorf("timeline, second page: %v", body)
	} else if it, _ := items[0].(map[string]any); it["kind"] != "event" {
		t.Errorf("the second item %v", it)
	} else if actor, _ := it["actor"].(map[string]any); actor["name"] != "Olive" || actor["kind"] != "user" {
		t.Errorf("the event's actor %v", actor)
	}

	if status, body = sc.query("/v1/deals/" + d.ID.String() + "?tz=America%2FNew_York"); status != http.StatusOK || body["nextActivity"] == nil || body["nextActivityMissing"] != false {
		t.Errorf("a deal's flags: %d %v", status, body)
	}
	for path, loc := range map[string]string{
		"/v1/activities?tz=Mars%2FOlympus":                            "query.tz",
		"/v1/today?tz=Local":                                          "query.tz",
		"/v1/deals?tz=nowhere":                                        "query.tz",
		"/v1/deals/" + d.ID.String() + "?tz=nowhere":                  "query.tz",
		"/v1/pipelines/" + pipes[0].ID.String() + "/board?tz=nowhere": "query.tz",
		"/v1/timeline?entityType=deal":                                "query.entityId",
		// Leads have a timeline since inbound/02 (R-3.7.9; docs/decisions/2026-12-15-leads-reach-crm-core-through-exported-in-transaction-entry-p.md), so another kind stands for one that is none.
		"/v1/timeline?entityType=quote&entityId=" + d.ID.String(): "query.entityType",
		"/v1/activities?due=later":                                "query.due",
		"/v1/activities?cursor=forged":                            "query.cursor",
	} {
		status, body = sc.query(path)
		errs := asList(body, "errors")
		if status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" || len(errs) == 0 {
			t.Errorf("%s: %d %v", path, status, body)
			continue
		}
		if e, _ := errs[0].(map[string]any); e["location"] != loc {
			t.Errorf("%s: %v, want at %s", path, errs, loc)
		}
	}
	if _, body = sc.query("/v1/timeline?entityType=person&entityId=" + uuid.NewString()); body["code"] != "person_not_found" {
		t.Errorf("an unknown person's timeline: %v", body)
	}
}
