package app

import (
	"net/http"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The deal queries over REST (docs/SPEC.md R-3.6.8): GET /v1/deals with each filter reaching the
// reader as itself, a page at a time; GET /v1/deals/{id}; GET /v1/pipelines/{id}/board with its
// columns cut to the limit and a cursor per column.
func TestDealQueriesOverREST(t *testing.T) {
	sc := newSessionClient(t)
	owner, err := workspace.ActorFor(t.Context(), sc.st, sc.out.Workspace.ID, sc.out.Owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	run := func(name string, in any) any {
		t.Helper()
		res, rerr := command.NewLayer(sc.st, Commands(sc.svc)).Run(t.Context(), owner, name, in, command.Options{})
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
	p := pipes[0]
	acme, _ := run("organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).(contact.OrganisationCreated)
	anna, _ := run("person.create", contact.CreatePersonInput{Name: "Anna"}).(contact.PersonCreated)
	titles := []string{"A", "B", "C"}
	ids := map[string]uuid.UUID{}
	for i, n := range titles {
		in := deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[i].ID, Title: n, Motion: deal.Motion{AmountMinor: new(int64(100 * (i + 1)))}}
		if n == "B" {
			in.OrganisationID, in.People, in.Tags = &acme.ID, []deal.PersonRole{{PersonID: anna.ID}}, []string{"hot"}
		}
		d, _ := run("deal.create", in).(deal.Deal)
		ids[n] = d.ID
	}
	run("deal.win", deal.Target{DealID: ids["C"]})

	list := func(path string) []string {
		t.Helper()
		status, body := sc.query(path)
		if status != http.StatusOK {
			t.Fatalf("%s: %d %v", path, status, body)
		}
		out := []string{}
		for _, r := range asList(body, "deals") {
			m, _ := r.(map[string]any)
			n, _ := m["title"].(string)
			out = append(out, n)
		}
		return out
	}
	for path, want := range map[string][]string{
		"/v1/deals": {"C", "B", "A"},
		"/v1/deals?businessLine=" + line.ID.String(): {"C", "B", "A"},
		"/v1/deals?businessLine=" + p.ID.String():    {},
		"/v1/deals?pipeline=" + p.ID.String():        {"C", "B", "A"},
		"/v1/deals?pipeline=" + line.ID.String():     {},
		"/v1/deals?stage=" + p.Stages[1].ID.String(): {"B"},
		"/v1/deals?status=won":                       {"C"},
		"/v1/deals?owner=" + owner.ID.String():       {"C", "B", "A"},
		"/v1/deals?owner=" + p.ID.String():           {},
		"/v1/deals?organisation=" + acme.ID.String(): {"B"},
		"/v1/deals?person=" + anna.ID.String():       {"B"},
		"/v1/deals?tag=HOT":                          {"B"},
		"/v1/deals?tag=hot&tag=cold":                 {},
	} {
		if got := list(path); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", path, got, want)
		}
	}
	run("deal.delete", deal.Target{DealID: ids["A"]})
	if got := list("/v1/deals?deleted=true"); !slices.Equal(got, []string{"C", "B", "A"}) {
		t.Errorf("deleted=true: %v", got)
	}
	run("deal.restore", deal.Target{DealID: ids["A"]})
	status, body := sc.query("/v1/deals?limit=2")
	next, _ := body["nextCursor"].(string)
	if status != http.StatusOK || len(asList(body, "deals")) != 2 || next == "" {
		t.Fatalf("first page: %d %v", status, body)
	}
	if got := list("/v1/deals?limit=2&cursor=" + next); !slices.Equal(got, []string{"A"}) {
		t.Errorf("second page: %v", got)
	}
	for path, code := range map[string]string{
		"/v1/deals?cursor=forged":                      "invalid_input",
		"/v1/deals?status=pending":                     "invalid_input",
		"/v1/deals/" + uuid.NewString():                "deal_not_found",
		"/v1/pipelines/" + uuid.NewString() + "/board": "pipeline_not_found",
	} {
		if _, got := sc.query(path); got["code"] != code {
			t.Errorf("%s: %v, want %s", path, got, code)
		}
	}
	if status, body = sc.query("/v1/deals/" + ids["B"].String()); status != http.StatusOK || body["organisationName"] != "Acme" || len(asList(body, "people")) != 1 {
		t.Errorf("a deal: %d %v", status, body)
	}

	// The board: a column per stage; more deals in the first, read two at a time.
	for _, n := range []string{"D", "E"} {
		run("deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: n})
	}
	status, body = sc.query("/v1/pipelines/" + p.ID.String() + "/board?limit=2")
	cols := asList(body, "stages")
	if status != http.StatusOK || len(cols) != len(p.Stages) {
		t.Fatalf("board: %d %v", status, body)
	}
	first, _ := cols[0].(map[string]any)
	next, _ = first["nextCursor"].(string)
	if first["count"] != float64(3) || len(asList(first, "deals")) != 2 || next == "" || len(asList(first, "totals")) != 1 {
		t.Fatalf("first column %v", first)
	}
	if second, _ := cols[1].(map[string]any); second["count"] != float64(1) || second["nextCursor"] != nil {
		t.Errorf("second column %v", second)
	}
	status, body = sc.query("/v1/pipelines/" + p.ID.String() + "/board?limit=2&stage=" + p.Stages[0].ID.String() + "&cursor=" + next)
	cols = asList(body, "stages")
	if status != http.StatusOK || len(cols) != 1 {
		t.Fatalf("the rest of the column: %d %v", status, body)
	}
	rest, _ := cols[0].(map[string]any)
	if cards := asList(rest, "deals"); len(cards) != 1 || rest["nextCursor"] != nil {
		t.Errorf("the rest of the column %v", rest)
	} else if m, _ := cards[0].(map[string]any); m["title"] != "A" {
		t.Errorf("last card %v", m)
	}
	_, body = sc.query("/v1/pipelines/" + p.ID.String() + "/board?tag=hot&owner=" + owner.ID.String())
	if cols = asList(body, "stages"); len(cols) < 2 {
		t.Fatalf("filtered board %v", body)
	}
	if second, _ := cols[1].(map[string]any); len(asList(second, "deals")) != 1 {
		t.Errorf("filtered board %v", body)
	}
	if _, body = sc.query("/v1/pipelines/" + p.ID.String() + "/board?cursor=forged"); body["code"] != "invalid_input" {
		t.Errorf("a forged board cursor: %v", body)
	}
	// A column's cursor continues that column only: without stage, or with another stage, it is
	// refused at query.cursor rather than cutting every column (R-3.6.8).
	for name, q := range map[string]string{
		"without stage":      "&cursor=" + next,
		"with another stage": "&stage=" + p.Stages[1].ID.String() + "&cursor=" + next,
	} {
		status, body = sc.query("/v1/pipelines/" + p.ID.String() + "/board?limit=2" + q)
		errs := asList(body, "errors")
		if status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" || len(errs) != 1 {
			t.Errorf("a cursor %s: %d %v", name, status, body)
			continue
		}
		if e, _ := errs[0].(map[string]any); e["location"] != "query.cursor" {
			t.Errorf("a cursor %s: %v", name, errs)
		}
	}
	// A stage that is not the pipeline's is stage_not_found.
	if status, body = sc.query("/v1/pipelines/" + p.ID.String() + "/board?stage=" + uuid.NewString()); status != http.StatusNotFound || body["code"] != "stage_not_found" {
		t.Errorf("another pipeline's stage: %d %v", status, body)
	}
}

// R-3.6.10 through the commands the server runs: stage.delete with moveDealsTo moves the stage's
// deals to the target stage (app.Commands wires the deals' mover into the pipeline commands).
func TestStageDeleteMovesDealsInTheServersCommands(t *testing.T) {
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
	p := pipes[0]
	d, _ := run("deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &p.Stages[0].ID, Title: "A"}).(deal.Deal)
	run("stage.delete", pipeline.DeleteStageInput{StageID: p.Stages[0].ID, MoveDealsTo: &p.Stages[1].ID})
	got, err := deal.NewReader(sc.st).Deal(t.Context(), owner, d.ID)
	if err != nil || got.StageID != p.Stages[1].ID {
		t.Errorf("the deal after its stage was deleted: %+v %v", got, err)
	}
}

// asList is the list under key, or nil.
func asList(m map[string]any, key string) []any {
	l, _ := m[key].([]any)
	return l
}
