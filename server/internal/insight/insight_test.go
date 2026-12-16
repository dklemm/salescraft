package insight_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/insight"
	"github.com/chaordic-io/crm/server/internal/proposal"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Insights (docs/SPEC.md §3.13 R-3.13.8; docs/proposals/agents.md §3.3, step 06): an agent posts an
// analysis with suggested commands, checked as its own commands would be; a person accepts it, turning
// each suggestion into a pending Proposal of the agent (one event, nothing run), or dismisses it; the
// queries show each reader the insights of the lines they may all work in.

// Posting stores the insight with its suggestions, as the agent wrote them; one event, by the agent;
// nothing suggested runs.
func TestCreate(t *testing.T) {
	e := newEnv(t)
	line := e.newLine(t)
	in := workspaceInsight(suggest(t, "deal.move", noteInput{Text: "moved"}), suggest(t, "deal.lose", lineInput{BusinessLine: line}))
	in.Suggestions[0].Rationale = "Stalled for 30 days"
	in.Title = "  Weekly pipeline review  "
	got := e.post(t, e.bot, in)
	switch {
	case got.AgentID != e.bot.ID || got.AgentName != "Triage" || got.Title != "Weekly pipeline review" || got.Body != in.Body:
		t.Errorf("insight %+v", got)
	case got.ScopeType != insight.ScopeWorkspace || got.ScopeID != nil || got.Severity != insight.SeverityWarning || got.Status != insight.StatusNew:
		t.Errorf("insight scope, severity, status %+v", got)
	case !slices.Equal(got.BusinessLines, []uuid.UUID{line}):
		t.Errorf("lines %v, want the suggestion's", got.BusinessLines)
	case len(got.Suggestions) != 2 || got.Suggestions[0].Command != "deal.move" || got.Suggestions[0].Rationale != "Stalled for 30 days":
		t.Errorf("suggestions %+v", got.Suggestions)
	case len(got.ProposalIDs) != 0 || got.Version != 1 || got.DecidedBy != nil:
		t.Errorf("a new insight %+v", got)
	}
	events := e.events(t)
	if len(events) != 1 || events[0].Command != "insight.create" || events[0].ActorKind != "agent" || events[0].ActorID != e.bot.ID {
		t.Fatalf("events %+v", events)
	}
	if n := e.notes(t); n != 0 || e.count(t, "proposals") != 0 {
		t.Errorf("%d notes and %d proposals: posting ran or proposed a suggestion", n, e.count(t, "proposals"))
	}

	// A scope of a business line, and one of a person, name their record; the line's insight is of it.
	lined := e.post(t, e.bot, &insight.CreateInsightInput{Title: "Line", ScopeType: insight.ScopeBusinessLine, ScopeID: &line, Severity: insight.SeverityInfo})
	if !slices.Equal(lined.BusinessLines, []uuid.UUID{line}) || lined.ScopeID == nil || *lined.ScopeID != line {
		t.Errorf("a line's insight %+v", lined)
	}
}

// The scope's record is found among those the agent may work with, whatever its kind; one that is not
// there, deleted, or of another line is 404 insight_scope_not_found.
func TestScopes(t *testing.T) {
	e := newEnv(t)
	line, other := e.newLine(t), e.newLine(t)
	scoped := e.newAgent(t, "Scoped", line)
	ids := map[insight.ScopeType]uuid.UUID{}
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		ctx := context.Background()
		ids[insight.ScopeBusinessLine] = line
		pipeline, stage := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
		if _, err := q.CreatePipeline(ctx, db.CreatePipelineParams{WorkspaceID: e.ws, ID: pipeline, BusinessLineID: line, Name: "Sales", MotionType: "generic"}); err != nil {
			return err
		}
		ids[insight.ScopePipeline] = pipeline
		if _, err := q.CreateStage(ctx, db.CreateStageParams{WorkspaceID: e.ws, ID: stage, PipelineID: pipeline, Name: "Lead in", WinProbability: 10}); err != nil {
			return err
		}
		ids[insight.ScopeDeal] = uuid.Must(uuid.NewV7())
		if _, err := q.CreateDeal(ctx, db.CreateDealParams{
			WorkspaceID: e.ws, ID: ids[insight.ScopeDeal], BusinessLineID: line, PipelineID: pipeline, StageID: stage, MotionType: "generic",
			Title: "Deal", Currency: "EUR", Tags: []string{}, Custom: []byte("{}"), Rank: "i", CreatedByKind: "system",
		}); err != nil {
			return err
		}
		ids[insight.ScopePerson] = uuid.Must(uuid.NewV7())
		if _, err := q.CreatePerson(ctx, db.CreatePersonParams{WorkspaceID: e.ws, ID: ids[insight.ScopePerson], Name: "Ada", Custom: []byte("{}"), CreatedByKind: "system"}); err != nil {
			return err
		}
		ids[insight.ScopeOrganisation] = uuid.Must(uuid.NewV7())
		if _, err := q.CreateOrganisation(ctx, db.CreateOrganisationParams{WorkspaceID: e.ws, ID: ids[insight.ScopeOrganisation], Name: "Acme", Custom: []byte("{}"), CreatedByKind: "system"}); err != nil {
			return err
		}
		person := ids[insight.ScopePerson]
		ids[insight.ScopeLead] = uuid.Must(uuid.NewV7())
		_, err := q.CreateLead(ctx, db.CreateLeadParams{
			WorkspaceID: e.ws, ID: ids[insight.ScopeLead], BusinessLineID: line, Title: "Lead", Source: "manual",
			PersonID: &person, Attribution: []byte("{}"), Tags: []string{}, Custom: []byte("{}"), CreatedByKind: "system",
		})
		return err
	})
	shared := map[insight.ScopeType]bool{insight.ScopePerson: true, insight.ScopeOrganisation: true}
	for _, typ := range insight.ScopeTypes {
		if typ == insight.ScopeWorkspace {
			continue
		}
		id := ids[typ]
		got := e.post(t, scoped, &insight.CreateInsightInput{Title: string(typ), ScopeType: typ, ScopeID: &id, Severity: insight.SeverityInfo})
		want := []uuid.UUID{line}
		if shared[typ] {
			want = []uuid.UUID{}
		}
		if !slices.Equal(got.BusinessLines, want) {
			t.Errorf("%s: lines %v, want %v", typ, got.BusinessLines, want)
		}
		// A record that is not there, of whatever kind (for an agent of every line: the layer refuses a
		// line the scoped one may not work in before looking).
		missing := uuid.Must(uuid.NewV7())
		_, err := e.layer.Run(t.Context(), e.bot, "insight.create", insight.CreateInsightInput{Title: "x", ScopeType: typ, ScopeID: &missing, Severity: insight.SeverityInfo}, command.Options{})
		wantError(t, err, insight.ErrScopeNotFound)
	}
	// Another line's records: its line is the layer's to refuse, its deal is not there for the agent.
	_, err := e.layer.Run(t.Context(), scoped, "insight.create", insight.CreateInsightInput{Title: "x", ScopeType: insight.ScopeBusinessLine, ScopeID: &other, Severity: insight.SeverityInfo}, command.Options{})
	wantError(t, err, command.ErrLineForbidden)
	pipeline := ids[insight.ScopePipeline]
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		_, xerr := tx.Exec(context.Background(), "UPDATE deals SET deleted_at = now() WHERE id = $1", ids[insight.ScopeDeal])
		return xerr
	})
	deal := ids[insight.ScopeDeal]
	_, err = e.layer.Run(t.Context(), scoped, "insight.create", insight.CreateInsightInput{Title: "x", ScopeType: insight.ScopeDeal, ScopeID: &deal, Severity: insight.SeverityInfo}, command.Options{})
	wantError(t, err, insight.ErrScopeNotFound)
	// A deleted person, organisation or lead is not there either (R-3.13.8: "must exist, not be deleted").
	for typ, table := range map[insight.ScopeType]string{insight.ScopePerson: "people", insight.ScopeOrganisation: "organisations", insight.ScopeLead: "leads"} {
		id := ids[typ]
		e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
			_, xerr := tx.Exec(context.Background(), "UPDATE "+pgx.Identifier{table}.Sanitize()+" SET deleted_at = now() WHERE id = $1", id)
			return xerr
		})
		_, err = e.layer.Run(t.Context(), scoped, "insight.create", insight.CreateInsightInput{Title: "x", ScopeType: typ, ScopeID: &id, Severity: insight.SeverityInfo}, command.Options{})
		if !errors.Is(err, insight.ErrScopeNotFound) {
			t.Errorf("a deleted %s: %v, want insight_scope_not_found", typ, err)
		}
	}
	elsewhere := e.newAgent(t, "Elsewhere", other)
	_, err = e.layer.Run(t.Context(), elsewhere, "insight.create", insight.CreateInsightInput{Title: "x", ScopeType: insight.ScopePipeline, ScopeID: &pipeline, Severity: insight.SeverityInfo}, command.Options{})
	wantError(t, err, insight.ErrScopeNotFound)
}

// Posting refuses what the spec does not allow, writing nothing: a person posting, a scope id for the
// workspace or none for a record, a blank title, more than 20 suggestions, and a suggestion no agent
// can propose, outside its command's schema, of a line the agent may not work in, or denied by its
// policy; each refusal of a suggestion names it.
func TestCreateRefuses(t *testing.T) {
	e := newEnv(t)
	line, other := e.newLine(t), e.newLine(t)
	scoped := e.newAgent(t, "Scoped", line)
	e.setPolicy(t, scoped, "deal.move", command.PolicyDeny)
	scoped.Policy.Overrides = map[string]command.Policy{"deal.move": command.PolicyDeny}
	id := uuid.Must(uuid.NewV7())
	many := make([]insight.Suggestion, insight.MaxSuggestions+1)
	for i := range many {
		many[i] = suggest(t, "note.create", noteInput{Text: "x"})
	}
	run := func(in *insight.CreateInsightInput) error {
		_, err := e.layer.Run(t.Context(), scoped, "insight.create", *in, command.Options{})
		return err
	}
	invalid := command.Invalid(command.CodeInvalidInput, "")
	for what, c := range map[string]struct {
		in     *insight.CreateInsightInput
		want   *command.Error
		naming string
	}{
		"the workspace with a record": {&insight.CreateInsightInput{Title: "x", ScopeType: insight.ScopeWorkspace, ScopeID: &id, Severity: insight.SeverityInfo}, invalid, ""},
		"a deal without its record":   {&insight.CreateInsightInput{Title: "x", ScopeType: insight.ScopeDeal, Severity: insight.SeverityInfo}, invalid, ""},
		"a blank title":               {&insight.CreateInsightInput{Title: "  ", ScopeType: insight.ScopeWorkspace, Severity: insight.SeverityInfo}, invalid, ""},
		"a title with a line break":   {&insight.CreateInsightInput{Title: "a\nb", ScopeType: insight.ScopeWorkspace, Severity: insight.SeverityInfo}, invalid, ""},
		"a body with a NUL":           {&insight.CreateInsightInput{Title: "x", Body: "a\x00", ScopeType: insight.ScopeWorkspace, Severity: insight.SeverityInfo}, invalid, ""},
		"an unknown severity":         {&insight.CreateInsightInput{Title: "x", ScopeType: insight.ScopeWorkspace, Severity: "urgent"}, invalid, ""},
		"an unknown scope":            {&insight.CreateInsightInput{Title: "x", ScopeType: "product", ScopeID: &id, Severity: insight.SeverityInfo}, invalid, ""},
		"21 suggestions":              {workspaceInsight(many...), invalid, ""},
		"an unknown command":          {workspaceInsight(suggest(t, "deal.teleport", noteInput{Text: "x"})), insight.ErrInvalidSuggestion, "suggestion 1 (deal.teleport)"},
		"a command outside data":      {workspaceInsight(suggest(t, "note.create", noteInput{Text: "x"}), suggest(t, "workspace.rename", noteInput{Text: "x"})), insight.ErrInvalidSuggestion, "suggestion 2 (workspace.rename)"},
		"an approval":                 {workspaceInsight(suggest(t, "proposal.approve", proposal.ApproveInput{ProposalID: id})), insight.ErrInvalidSuggestion, "suggestion 1"},
		"an input kept off the log":   {workspaceInsight(suggest(t, "import.upload", secretInput{Content: "a,b"})), insight.ErrInvalidSuggestion, "suggestion 1"},
		"an input outside its schema": {workspaceInsight(suggest(t, "note.create", noteInput{Text: ""})), invalid, "suggestion 1 (note.create)"},
		"an input with another field": {workspaceInsight(suggest(t, "note.create", map[string]any{"text": "x", "extra": 1})), invalid, "suggestion 1"},
		"an input that is no object":  {workspaceInsight(insight.Suggestion{Command: "note.create", Input: json.RawMessage(`["x"]`)}), invalid, "suggestion 1"},
		"an input of the wrong types": {workspaceInsight(suggest(t, "deal.update", map[string]any{"id": "not-a-uuid", "text": "x"})), invalid, "suggestion 1"},
		"another line":                {workspaceInsight(suggest(t, "deal.lose", lineInput{BusinessLine: other})), command.ErrLineForbidden, "suggestion 1 (deal.lose)"},
		"denied by the policy":        {workspaceInsight(suggest(t, "deal.move", noteInput{Text: "x"})), command.ErrAgentPolicyDenied, "suggestion 1 (deal.move)"},
		"denied by default":           {workspaceInsight(suggest(t, "deal.delete", noteInput{Text: "x"})), command.ErrAgentPolicyDenied, "suggestion 1 (deal.delete)"},
		"a rationale too long": {workspaceInsight(insight.Suggestion{
			Command: "note.create", Input: json.RawMessage(`{"text":"x"}`), Rationale: strings.Repeat("r", command.RationaleMaxLength+1),
		}), command.ErrInvalidRationale, "suggestion 1"},
	} {
		err := run(c.in)
		var got *command.Error
		if !errors.Is(err, c.want) || !errors.As(err, &got) || !strings.Contains(got.Detail, c.naming) {
			t.Errorf("%s: error %v, want %s naming %q", what, err, c.want.Code, c.naming)
		}
	}
	// A person writes a note instead.
	_, err := e.layer.Run(t.Context(), e.person(command.RoleOwner), "insight.create", *workspaceInsight(), command.Options{})
	wantError(t, err, insight.ErrAgentsOnly)
	if n := e.count(t, "insights"); n != 0 || len(e.events(t)) != 0 {
		t.Errorf("%d insights, %d events after refusals", n, len(e.events(t)))
	}
}

// Accepting turns each suggestion into a pending proposal of the agent, in order, naming the insight,
// previewed and of the lines it touches: one event, insight.accept, by the person; nothing suggested
// runs until a proposal is approved, which runs it as the agent.
func TestAccept(t *testing.T) {
	e := newEnv(t)
	line := e.newLine(t)
	var note noteOutput
	res, err := e.layer.Run(t.Context(), e.person(command.RoleOwner), "deal.move", noteInput{Text: "draft"}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	note = output[noteOutput](t, res)
	version := int64(1)
	rename := suggest(t, "deal.update", renameInput{ID: note.ID, Text: "final"})
	rename.ExpectedVersion, rename.Rationale = &version, "The contract is signed"
	posted := e.post(t, e.bot, workspaceInsight(suggest(t, "note.create", noteInput{Text: "auto"}), rename, suggest(t, "deal.lose", lineInput{BusinessLine: line})))
	before := len(e.events(t))
	olive := e.person(command.RoleMember)

	res, err = e.accept(olive, posted.ID)
	if err != nil {
		t.Fatal(err)
	}
	out, ok := res.Output.(insight.AcceptedInsight)
	if !ok {
		t.Fatalf("output %T", res.Output)
	}
	got := out.Insight
	if got.Status != insight.StatusAccepted || got.DecidedBy == nil || *got.DecidedBy != olive.ID || got.DecidedAt == nil || got.Version != 2 {
		t.Errorf("accepted insight %+v", got)
	}
	if len(out.Proposals) != 3 {
		t.Fatalf("%d proposals, want one per suggestion", len(out.Proposals))
	}
	ids := make([]uuid.UUID, 0, 3)
	for i, p := range out.Proposals {
		ids = append(ids, p.ID)
		if p.Status != command.ProposalPending || p.AgentID != e.bot.ID || p.Command != posted.Suggestions[i].Command {
			t.Errorf("proposal %d: %+v", i, p)
		}
		if p.InsightID == nil || *p.InsightID != posted.ID {
			t.Errorf("proposal %d names insight %v, want %s", i, p.InsightID, posted.ID)
		}
		if !p.ExpiresAt.Equal(e.clock.Now().Add(command.ProposalTTL)) {
			t.Errorf("proposal %d expires %v", i, p.ExpiresAt)
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	if !slices.Equal(got.ProposalIDs, ids) {
		t.Errorf("insight's proposals %v, want %v", got.ProposalIDs, ids)
	}
	renamed := out.Proposals[1]
	if renamed.Rationale != "The contract is signed" || renamed.ExpectedVersion == nil || *renamed.ExpectedVersion != 1 ||
		len(renamed.Preview.Entities) != 1 || renamed.Preview.Entities[0].ID != note.ID {
		t.Errorf("the rename's proposal %+v", renamed)
	}
	var preview noteOutput
	if err = json.Unmarshal(renamed.Preview.Result, &preview); err != nil || preview.Text != "final" || preview.Version != 2 {
		t.Errorf("the rename's preview %s", renamed.Preview.Result)
	}
	if !slices.Equal(out.Proposals[2].BusinessLines, []uuid.UUID{line}) {
		t.Errorf("the line's proposal lines %v", out.Proposals[2].BusinessLines)
	}
	events := e.events(t)[before:]
	if len(events) != 1 || events[0].Command != "insight.accept" || events[0].ActorKind != "user" || events[0].ID != res.EventID {
		t.Fatalf("events %+v, want insight.accept only", events)
	}
	var refs []command.EntityRef
	if err = json.Unmarshal(events[0].Entities, &refs); err != nil || refs[0].Type != insight.EntityInsight || refs[0].ID != posted.ID {
		t.Errorf("event entities %s", events[0].Entities)
	}
	for _, p := range out.Proposals {
		if !slices.ContainsFunc(refs, func(r command.EntityRef) bool { return r.ID == p.ID }) {
			t.Errorf("event entities %s miss proposal %s", events[0].Entities, p.ID)
		}
	}
	if n := e.notes(t); n != 1 {
		t.Errorf("%d notes: accepting ran a suggestion", n)
	}
	var text string
	e.tx(t, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT text FROM test_notes WHERE id = $1", note.ID).Scan(&text)
	})
	if text != "draft" {
		t.Errorf("the note reads %q: accepting ran the rename", text)
	}

	// Approving one of them runs it as the agent, approved by the person.
	approved, err := e.layer.Run(t.Context(), olive, "proposal.approve", proposal.ApproveInput{ProposalID: renamed.ID}, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if a := output[proposal.Approved](t, approved); a.Proposal.Status != command.ProposalApproved {
		t.Errorf("approved proposal %+v", a.Proposal)
	}
	// The approval queue reads which insight each proposal came from.
	queued, err := proposal.NewReader(e.store, e.clock.Now).Proposal(t.Context(), olive, out.Proposals[0].ID)
	if err != nil || queued.InsightID == nil || *queued.InsightID != posted.ID {
		t.Errorf("proposals.get: %+v (%v), want it naming insight %s", queued, err, posted.ID)
	}

	// A decided insight is decided once.
	_, err = e.accept(olive, posted.ID)
	wantError(t, err, insight.ErrNotNew)
	_, err = e.dismiss(olive, posted.ID, command.Options{})
	wantError(t, err, insight.ErrNotNew)

	// An insight without suggestions is accepted as read: no proposal.
	plain := e.post(t, e.bot, workspaceInsight())
	res, err = e.accept(olive, plain.ID)
	if err != nil {
		t.Fatal(err)
	}
	if a := output[insight.AcceptedInsight](t, res); len(a.Proposals) != 0 || a.Insight.Status != insight.StatusAccepted {
		t.Errorf("accepted %+v", a)
	}
}

// Accepting checks each suggestion again for the agent as it is now and refuses the whole insight,
// writing nothing, when one would no longer run: the agent deactivated, its policy now denying the
// command, its line access narrowed, a record gone or changed since; the person must work in every
// line of the proposals; agents decide no insight; an expected version that moved is 409.
func TestAcceptChecksAgain(t *testing.T) {
	e := newEnv(t)
	line := e.newLine(t)
	olive := e.person(command.RoleOwner)
	missing := uuid.Must(uuid.NewV7())

	nothingWritten := func(what string, id uuid.UUID) {
		t.Helper()
		got, err := e.reader.Insight(t.Context(), olive, id)
		if err != nil || got.Status != insight.StatusNew || len(got.ProposalIDs) != 0 || e.count(t, "proposals") != 0 {
			t.Errorf("%s: insight %+v (%v), %d proposals", what, got, err, e.count(t, "proposals"))
		}
	}

	posted := e.post(t, e.bot, workspaceInsight(suggest(t, "deal.move", noteInput{Text: "x"})))
	e.setStatus(t, e.bot, "deactivated")
	_, err := e.accept(olive, posted.ID)
	wantError(t, err, insight.ErrAgentDeactivated)
	nothingWritten("deactivated", posted.ID)
	e.setStatus(t, e.bot, "active")

	e.setPolicy(t, e.bot, "deal.move", command.PolicyDeny)
	_, err = e.accept(olive, posted.ID)
	wantError(t, err, command.ErrAgentPolicyDenied)
	nothingWritten("denied since", posted.ID)
	e.setPolicy(t, e.bot, "deal.move", command.PolicyAuto) // auto: accepting still proposes it
	if _, err = e.accept(olive, posted.ID); err != nil {
		t.Errorf("an auto command's suggestion: %v", err)
	}

	gone := e.post(t, e.bot, workspaceInsight(suggest(t, "note.create", noteInput{Text: "x"}), suggest(t, "deal.update", renameInput{ID: missing, Text: "x"})))
	_, err = e.accept(olive, gone.ID)
	var refusal *command.Error
	if !errors.As(err, &refusal) || refusal.Code != "note_not_found" || !strings.Contains(refusal.Detail, "suggestion 2 (deal.update)") {
		t.Errorf("a record gone: %v", err)
	}
	if got, _ := e.reader.Insight(t.Context(), olive, gone.ID); got.Status != insight.StatusNew || e.count(t, "proposals") != 1 {
		t.Errorf("a record gone: insight %s, %d proposals (want the earlier insight's only)", got.Status, e.count(t, "proposals"))
	}

	// The agent's access narrowed to another line since it suggested work in this one.
	lined := e.post(t, e.bot, workspaceInsight(suggest(t, "deal.lose", lineInput{BusinessLine: line})))
	e.tx(t, func(q *db.Queries, _ pgx.Tx) error {
		ctx := context.Background()
		if _, uerr := q.UpdateAgent(ctx, db.UpdateAgentParams{WorkspaceID: e.ws, ID: e.bot.ID, Name: "Triage", AllLines: false}); uerr != nil {
			return uerr
		}
		return q.InsertAgentLines(ctx, db.InsertAgentLinesParams{WorkspaceID: e.ws, AgentID: e.bot.ID, Lines: []uuid.UUID{e.newLineIn(q)}})
	})
	_, err = e.accept(olive, lined.ID)
	wantError(t, err, command.ErrLineForbidden)

	// Agents decide no insight; a version that moved is a conflict.
	plain := e.post(t, e.newAgent(t, "Other"), workspaceInsight())
	_, err = e.accept(e.bot, plain.ID)
	wantError(t, err, command.ErrForbidden)
	stale := int64(7)
	_, err = e.dismiss(olive, plain.ID, command.Options{ExpectedVersion: &stale})
	wantError(t, err, command.ErrConflict)
	current := int64(1)
	if _, err = e.dismiss(olive, plain.ID, command.Options{ExpectedVersion: &current}); err != nil {
		t.Errorf("dismiss at the version read: %v", err)
	}
}

// newLineIn stores a business line in the transaction and returns its id.
func (e *env) newLineIn(q *db.Queries) uuid.UUID {
	id := uuid.Must(uuid.NewV7())
	if _, err := q.CreateBusinessLine(context.Background(), db.CreateBusinessLineParams{
		WorkspaceID: e.ws, ID: id, Name: "Line " + id.String(), Colour: "indigo", DefaultCurrency: "EUR",
	}); err != nil {
		panic(err)
	}
	return id
}

// The person accepting must work in every line of the proposals the suggestions become, even those
// only the preview finds.
func TestAcceptNeedsTheProposalsLines(t *testing.T) {
	e := newEnv(t)
	line := e.newLine(t)
	posted := e.post(t, e.bot, workspaceInsight(suggest(t, "deal.lose", lineInput{BusinessLine: line})))
	_, err := e.accept(e.person(command.RoleMember, e.newLine(t)), posted.ID)
	wantError(t, err, insight.ErrNotFound) // the insight is of the line: they never see it
	if _, err = e.accept(e.person(command.RoleMember, line), posted.ID); err != nil {
		t.Errorf("a member of the line: %v", err)
	}

	// A line only the preview finds (the input names none, so the insight is of no line and every
	// member sees it): a member of another line is 403 business_line_forbidden, and nothing is written.
	hidden := e.post(t, e.bot, workspaceInsight(suggest(t, "note.create", noteInput{Text: "x"}), suggest(t, "deal.win", hiddenLineInput{Line: line})))
	if len(hidden.BusinessLines) != 0 {
		t.Fatalf("the insight's lines %v, want none", hidden.BusinessLines)
	}
	proposals := e.count(t, "proposals")
	_, err = e.accept(e.person(command.RoleMember, e.newLine(t)), hidden.ID)
	var refusal *command.Error
	if !errors.Is(err, command.ErrLineForbidden) || !errors.As(err, &refusal) || !strings.Contains(refusal.Detail, "suggestion 2 (deal.win)") {
		t.Errorf("a line only the preview finds: %v, want business_line_forbidden naming suggestion 2", err)
	}
	if got, rerr := e.reader.Insight(t.Context(), e.person(command.RoleOwner), hidden.ID); rerr != nil || got.Status != insight.StatusNew || e.count(t, "proposals") != proposals {
		t.Errorf("after the refusal: insight %+v (%v), %d proposals, want %d", got, rerr, e.count(t, "proposals"), proposals)
	}
	if _, err = e.accept(e.person(command.RoleMember, line), hidden.ID); err != nil {
		t.Errorf("a member of the preview's line: %v", err)
	}
}

// An insight.create an agent's policy sends for approval is posted when a person approves it, its
// suggestions checked against the agent's own policy as it is now (not skipped as the approved run's
// policy is): a regression test for approvals that failed as a server error.
func TestApprovedCreate(t *testing.T) {
	e := newEnv(t)
	olive := e.person(command.RoleOwner)
	e.setPolicy(t, e.bot, "insight.create", command.PolicyPropose)
	e.bot.Policy.Overrides = map[string]command.Policy{"insight.create": command.PolicyPropose}
	propose := func(in *insight.CreateInsightInput) command.Proposal {
		t.Helper()
		res, err := e.layer.Run(t.Context(), e.bot, "insight.create", *in, command.Options{})
		if err != nil {
			t.Fatalf("insight.create: %v", err)
		}
		p, ok := res.Output.(command.Proposal)
		if !ok || !res.Proposed || p.InsightID != nil {
			t.Fatalf("result %+v, want a proposal of no insight", res)
		}
		return p
	}
	approve := func(p command.Proposal) (command.Result, error) {
		return e.layer.Run(t.Context(), olive, "proposal.approve", proposal.ApproveInput{ProposalID: p.ID}, command.Options{})
	}

	p := propose(workspaceInsight(suggest(t, "deal.move", noteInput{Text: "x"}), suggest(t, "note.create", noteInput{Text: "y"})))
	if e.count(t, "insights") != 0 {
		t.Fatal("proposing posted the insight")
	}
	res, err := approve(p)
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if a := output[proposal.Approved](t, res); a.Proposal.Status != command.ProposalApproved {
		t.Errorf("approved %+v", a.Proposal)
	}
	list, err := e.reader.Insights(t.Context(), olive, &insight.Filter{}, nil, 10)
	if err != nil || len(list) != 1 || len(list[0].Suggestions) != 2 || list[0].AgentID != e.bot.ID {
		t.Fatalf("insights %+v (%v), want the approved one with its two suggestions", list, err)
	}

	// A suggestion the agent's policy denies by the time it is approved is refused as the agent's own
	// command would be: an expected refusal, not a server error.
	denied := propose(workspaceInsight(suggest(t, "deal.move", noteInput{Text: "x"})))
	e.setPolicy(t, e.bot, "deal.move", command.PolicyDeny)
	_, err = approve(denied)
	var refusal *command.Error
	if !errors.Is(err, command.ErrAgentPolicyDenied) || !errors.As(err, &refusal) || !strings.Contains(refusal.Detail, "suggestion 1 (deal.move)") {
		t.Errorf("a denied suggestion on approval: %v, want agent_policy_denied naming it", err)
	}
	e.setPolicy(t, e.bot, "deal.move", command.PolicyPropose)

	// An insight.create suggested by another insight: accepting proposes it, approving posts it.
	e.setPolicy(t, e.bot, "insight.create", command.PolicyAuto)
	e.bot.Policy.Overrides = nil
	inner, err := json.Marshal(workspaceInsight(suggest(t, "note.create", noteInput{Text: "z"})))
	if err != nil {
		t.Fatal(err)
	}
	outer := e.post(t, e.bot, workspaceInsight(insight.Suggestion{Command: "insight.create", Input: inner}))
	res, err = e.accept(olive, outer.ID)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	nested := output[insight.AcceptedInsight](t, res).Proposals[0]
	if nested.InsightID == nil || *nested.InsightID != outer.ID {
		t.Errorf("the nested proposal names %v, want %s", nested.InsightID, outer.ID)
	}
	if _, err = approve(nested); err != nil {
		t.Fatalf("approve the suggested insight.create: %v", err)
	}
	if n := e.count(t, "insights"); n != 3 {
		t.Errorf("%d insights, want the approved, the outer and the suggested one", n)
	}
}

// Dismissing marks the insight dismissed with one event; its suggestions never become proposals.
func TestDismiss(t *testing.T) {
	e := newEnv(t)
	posted := e.post(t, e.bot, workspaceInsight(suggest(t, "deal.move", noteInput{Text: "x"})))
	before := len(e.events(t))
	olive := e.person(command.RoleMember)
	res, err := e.dismiss(olive, posted.ID, command.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := output[insight.Insight](t, res)
	if got.Status != insight.StatusDismissed || got.DecidedBy == nil || *got.DecidedBy != olive.ID || len(got.ProposalIDs) != 0 {
		t.Errorf("dismissed %+v", got)
	}
	if events := e.events(t)[before:]; len(events) != 1 || events[0].Command != "insight.dismiss" {
		t.Errorf("events %+v", events)
	}
	if e.count(t, "proposals") != 0 {
		t.Error("dismissing proposed a suggestion")
	}
	_, err = e.accept(olive, posted.ID)
	wantError(t, err, insight.ErrNotNew)
	_, err = e.dismiss(olive, uuid.Must(uuid.NewV7()), command.Options{})
	wantError(t, err, insight.ErrNotFound)
}

// Of two people deciding one insight at once, one wins; the other is refused, and the suggestions
// become proposals once.
func TestConcurrentDecisions(t *testing.T) {
	e := newEnv(t)
	posted := e.post(t, e.bot, workspaceInsight(suggest(t, "deal.move", noteInput{Text: "x"})))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() {
			if i == 0 {
				_, errs[i] = e.accept(e.person(command.RoleMember), posted.ID)
			} else {
				_, errs[i] = e.dismiss(e.person(command.RoleMember), posted.ID, command.Options{})
			}
		})
	}
	wg.Wait()
	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, insight.ErrNotNew):
			t.Errorf("the loser: %v", err)
		}
	}
	if won != 1 || e.count(t, "proposals") > 1 {
		t.Errorf("%d won, %d proposals", won, e.count(t, "proposals"))
	}
}

// The queries: newest first, filtered by status, severity, agent, line and scope, in pages; a reader
// sees only insights of lines they may all work in, and another line's is 404 insight_not_found.
func TestQueries(t *testing.T) {
	e := newEnv(t)
	line, other := e.newLine(t), e.newLine(t)
	closer := e.newAgent(t, "Closer")
	first := e.post(t, e.bot, workspaceInsight())
	lined := e.post(t, closer, &insight.CreateInsightInput{Title: "Line", ScopeType: insight.ScopeBusinessLine, ScopeID: &line, Severity: insight.SeverityCritical})
	elsewhere := e.post(t, e.bot, workspaceInsight(suggest(t, "deal.lose", lineInput{BusinessLine: other})))
	if _, err := e.dismiss(e.person(command.RoleOwner), first.ID, command.Options{}); err != nil {
		t.Fatal(err)
	}
	owner, member := e.person(command.RoleOwner), e.person(command.RoleMember, line)
	ids := func(by *command.Actor, f insight.Filter) []uuid.UUID {
		t.Helper()
		got, err := e.reader.Insights(t.Context(), by, &f, nil, 50)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]uuid.UUID, 0, len(got))
		for _, in := range got {
			out = append(out, in.ID)
		}
		return out
	}
	for name, c := range map[string]struct {
		by   *command.Actor
		f    insight.Filter
		want []uuid.UUID
	}{
		"all, newest first":  {owner, insight.Filter{}, []uuid.UUID{elsewhere.ID, lined.ID, first.ID}},
		"a member's lines":   {member, insight.Filter{}, []uuid.UUID{lined.ID, first.ID}},
		"an agent's lines":   {e.newAgent(t, "Scoped", other), insight.Filter{}, []uuid.UUID{elsewhere.ID, first.ID}},
		"status":             {owner, insight.Filter{Status: insight.StatusDismissed}, []uuid.UUID{first.ID}},
		"severity":           {owner, insight.Filter{Severity: insight.SeverityCritical}, []uuid.UUID{lined.ID}},
		"agent":              {owner, insight.Filter{Agent: e.bot.ID}, []uuid.UUID{elsewhere.ID, first.ID}},
		"line":               {owner, insight.Filter{BusinessLine: other}, []uuid.UUID{elsewhere.ID}},
		"scope type":         {owner, insight.Filter{ScopeType: insight.ScopeBusinessLine}, []uuid.UUID{lined.ID}},
		"scope record":       {owner, insight.Filter{ScopeID: line}, []uuid.UUID{lined.ID}},
		"nothing that fits":  {owner, insight.Filter{ScopeID: other}, []uuid.UUID{}},
		"status and a line":  {member, insight.Filter{Status: insight.StatusNew}, []uuid.UUID{lined.ID}},
		"another line's one": {member, insight.Filter{BusinessLine: other}, []uuid.UUID{}},
	} {
		if got := ids(c.by, c.f); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}

	// Pages continue where they stopped.
	page, err := e.reader.Insights(t.Context(), owner, &insight.Filter{}, nil, 1)
	if err != nil || len(page) != 2 || page[0].ID != elsewhere.ID {
		t.Fatalf("first page %v (%v)", page, err)
	}
	after := insight.CursorOf(&page[0])
	page, err = e.reader.Insights(t.Context(), owner, &insight.Filter{}, &after, 1)
	if err != nil || len(page) != 2 || page[0].ID != lined.ID {
		t.Fatalf("second page %v (%v)", page, err)
	}

	if _, err = e.reader.Insight(t.Context(), member, elsewhere.ID); !errors.Is(err, insight.ErrNotFound) {
		t.Errorf("another line's insight: %v", err)
	}
	got, err := e.reader.Insight(t.Context(), member, lined.ID)
	if err != nil || got.AgentName != "Closer" {
		t.Errorf("the line's insight %+v (%v)", got, err)
	}
	if _, err = e.reader.Insight(t.Context(), member, uuid.Must(uuid.NewV7())); !errors.Is(err, insight.ErrNotFound) {
		t.Errorf("an unknown insight: %v", err)
	}
}

// Property: whatever the agent suggests, accepting makes exactly one pending proposal per suggestion,
// in the suggestions' order, each naming the insight, with one event and nothing run; and the
// suggestions read back exactly as posted.
func TestAcceptProposesEachSuggestionOnce(t *testing.T) {
	e := newEnv(t)
	line := e.newLine(t)
	olive := e.person(command.RoleOwner)
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(0, 6).Draw(rt, "suggestions")
		suggestions := make([]insight.Suggestion, n)
		for i := range suggestions {
			text := rapid.StringMatching(`[a-z]{1,20}`).Draw(rt, "text")
			switch rapid.IntRange(0, 2).Draw(rt, "kind") {
			case 0:
				suggestions[i] = suggest(rt, "deal.move", noteInput{Text: text})
			case 1:
				suggestions[i] = suggest(rt, "note.create", noteInput{Text: text})
			default:
				suggestions[i] = suggest(rt, "deal.lose", lineInput{BusinessLine: line})
			}
			suggestions[i].Rationale = rapid.StringMatching(`[ -~]{0,40}`).Draw(rt, "rationale")
		}
		posted := e.post(rt, e.bot, workspaceInsight(suggestions...))
		if len(posted.Suggestions) != n {
			rt.Fatalf("%d suggestions read back, want %d", len(posted.Suggestions), n)
		}
		notes, events := e.notes(rt), len(e.events(rt))
		res, err := e.accept(olive, posted.ID)
		if err != nil {
			rt.Fatal(err)
		}
		out := output[insight.AcceptedInsight](rt, res)
		if len(out.Proposals) != n || len(out.Insight.ProposalIDs) != n {
			rt.Fatalf("%d proposals, want %d", len(out.Proposals), n)
		}
		for i, p := range out.Proposals {
			if p.Command != suggestions[i].Command || p.Rationale != suggestions[i].Rationale || p.Status != command.ProposalPending ||
				!slices.Contains(out.Insight.ProposalIDs, p.ID) {
				rt.Fatalf("proposal %d %+v for suggestion %+v", i, p, suggestions[i])
			}
		}
		if e.notes(rt) != notes || len(e.events(rt)) != events+1 {
			rt.Fatalf("accepting ran a suggestion or wrote %d events", len(e.events(rt))-events)
		}
	})
}
