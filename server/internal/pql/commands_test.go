package pql_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/pql"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

func createRule(t *testing.T, e *env, tn *tenant, name string, score int, conds ...pql.PQLCondition) pql.EvaluatedPQLRule {
	t.Helper()
	return mustRun[pql.EvaluatedPQLRule](t, e, tn.owner, "pql_rule.create", pql.CreatePQLRuleInput{ProductID: tn.product, Name: name, Score: score, Conditions: conds})
}

func version(v int64) command.Options { return command.Options{ExpectedVersion: &v} }

// A rule change evaluates the product's new and qualified leads again in its transaction, and stores
// what it finds: the matched rules and the highest score. A match flags the lead; it never changes its
// status, and it bumps no version (docs/SPEC.md R-3.10.9; docs/assumptions/inbound.md#a10). The event
// names the rule, the product and each lead that changed.
func TestRuleCommandsEvaluateTheProductsLeads(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	at := time.Now().Add(-time.Hour)
	ada := e.record(t, tn, "e1", ingest.TypeActivated, "ada", "", at)
	e.record(t, tn, "e2", ingest.TypeUsage, "ada", `{"seats":5}`, at)
	bob := e.record(t, tn, "e3", ingest.TypeActivated, "bob", "", at)
	e.record(t, tn, "e4", ingest.TypeUsage, "bob", `{"seats":2}`, at)
	cyd := e.record(t, tn, "e5", ingest.TypeSignup, "cyd", "", at)
	_, adaVersion := e.pqlOf(t, tn.ws, ada.LeadID)

	res, err := e.run(tn.owner, "pql_rule.create", pql.CreatePQLRuleInput{
		ProductID: tn.product, Name: "  Activated team  ", Score: 70,
		Conditions: []pql.PQLCondition{event(ingest.TypeActivated), atLeast(ingest.TypeUsage, "seats", "3")},
	})
	if err != nil {
		t.Fatal(err)
	}
	team, _ := res.Output.(pql.EvaluatedPQLRule)
	if team.Name != "Activated team" || team.Score != 70 || !team.Active || team.Version != 1 || team.BusinessLineID != tn.line ||
		team.Evaluation != (pql.PQLEvaluation{Leads: 3, Changed: 1}) {
		t.Fatalf("created %+v", team)
	}
	e.wantPQL(t, tn.ws, ada.LeadID, 70, team.ID)
	e.wantPQL(t, tn.ws, bob.LeadID, 0)
	if _, v := e.pqlOf(t, tn.ws, ada.LeadID); v != adaVersion {
		t.Errorf("the lead's version went from %d to %d", adaVersion, v)
	}
	refs := e.eventEntities(t, tn.ws, res.EventID)
	if len(refs) != 3 || refs[0].Type != "pql_rule" || refs[0].ID != team.ID || refs[1].Type != "product" || refs[2].Type != "lead" || refs[2].ID != ada.LeadID {
		t.Errorf("event entities %+v", refs)
	}

	// A second rule: a lead matching both has both, with the higher score.
	activated := createRule(t, e, tn, "Activated", 40, event(ingest.TypeActivated))
	if activated.Evaluation != (pql.PQLEvaluation{Leads: 3, Changed: 2}) {
		t.Errorf("second rule: %+v", activated.Evaluation)
	}
	e.wantPQL(t, tn.ws, ada.LeadID, 70, team.ID, activated.ID)
	e.wantPQL(t, tn.ws, bob.LeadID, 40, activated.ID)
	e.wantPQL(t, tn.ws, cyd.LeadID, 0)
	l := mustRun[lead.UpdatedLead](t, e, tn.owner, "lead.qualify", lead.LeadTarget{LeadID: ada.LeadID})
	if !l.PQL || l.Status != lead.StatusQualified || l.PQLScore == nil || *l.PQLScore != 70 {
		t.Errorf("qualified lead %+v", l.Lead)
	}

	// Update with If-Match: the score changes on every lead the rule matched, qualified ones too.
	up := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: team.ID, Score: ptr(90)}, version(1))
	if up.Version != 2 || len(up.Changes) != 1 || up.Changes[0].Field != "score" || up.Evaluation.Changed != 1 {
		t.Errorf("updated %+v", up)
	}
	e.wantPQL(t, tn.ws, ada.LeadID, 90, team.ID, activated.ID)
	_, err = e.run(tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: team.ID, Score: ptr(80)}, version(1))
	wantCode(t, err, command.ErrConflict.Code)

	// Nothing given changes nothing, and still evaluates.
	same := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{
		RuleID: team.ID, Name: ptr("Activated team"), Conditions: team.Conditions,
	})
	if same.Version != 2 || len(same.Changes) != 0 || same.Evaluation != (pql.PQLEvaluation{Leads: 3, Changed: 0}) {
		t.Errorf("unchanged %+v", same)
	}

	// An inactive rule matches nothing; a disqualified lead keeps what its last evaluation said.
	mustRun[lead.UpdatedLead](t, e, tn.owner, "lead.disqualify", lead.DisqualifyInput{LeadID: bob.LeadID, Reason: lead.ReasonNoResponse})
	off := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: activated.ID, Active: ptr(false)})
	if off.Active || off.Evaluation != (pql.PQLEvaluation{Leads: 2, Changed: 1}) {
		t.Errorf("deactivated %+v", off)
	}
	e.wantPQL(t, tn.ws, ada.LeadID, 90, team.ID)
	e.wantPQL(t, tn.ws, bob.LeadID, 40, activated.ID)

	// New conditions replace the old ones.
	signedUp := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{
		RuleID: activated.ID, Active: ptr(true), Conditions: []pql.PQLCondition{event(ingest.TypeSignup)},
	})
	if len(signedUp.Changes) != 2 || signedUp.Changes[0].Field != "conditions" || signedUp.Changes[1].Field != "active" {
		t.Errorf("changes %+v", signedUp.Changes)
	}
	e.wantPQL(t, tn.ws, cyd.LeadID, 40, activated.ID)

	// Delete: the rule no longer applies; deleting again changes nothing; a deleted rule takes no update.
	del := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.delete", pql.PQLRuleTarget{RuleID: team.ID})
	if del.DeletedAt == nil || len(del.Changes) != 1 || del.Changes[0].Field != "deletedAt" {
		t.Errorf("deleted %+v", del)
	}
	e.wantPQL(t, tn.ws, ada.LeadID, 0)
	again := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.delete", pql.PQLRuleTarget{RuleID: team.ID})
	if len(again.Changes) != 0 || again.Version != del.Version {
		t.Errorf("deleted again %+v", again)
	}
	_, err = e.run(tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: team.ID, Score: ptr(10)})
	wantCode(t, err, pql.ErrRuleDeleted.Code)

	rules, err := e.reader.Rules(t.Context(), tn.member, tn.product, false)
	if err != nil || len(rules) != 1 || rules[0].ID != activated.ID {
		t.Errorf("rules in use: %v %+v", err, rules)
	}
	rules, err = e.reader.Rules(t.Context(), tn.member, tn.product, true)
	if err != nil || len(rules) != 2 || rules[0].ID != team.ID || rules[0].DeletedAt == nil {
		t.Errorf("rules with the deleted: %v %+v", err, rules)
	}
}

// ingest.record evaluates the lead it recorded the event on, in its transaction, whatever the lead's
// status: an event can make a lead a PQL, or no longer one once a time window passes it by
// (docs/SPEC.md R-3.10.9).
func TestIngestEvaluatesTheEventsLead(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	busy := createRule(t, e, tn, "Busy week", 60, countAtLeast(ingest.TypeUsage, 3, 7))
	now := time.Now()

	first := e.record(t, tn, "u1", ingest.TypeUsage, "ada", "", now.Add(-10*24*time.Hour))
	e.record(t, tn, "u2", ingest.TypeUsage, "ada", "", now.Add(-2*24*time.Hour))
	e.record(t, tn, "u3", ingest.TypeUsage, "ada", "", now.Add(-24*time.Hour))
	e.wantPQL(t, tn.ws, first.LeadID, 0)
	e.record(t, tn, "u4", ingest.TypeUsage, "ada", "", now)
	e.wantPQL(t, tn.ws, first.LeadID, 60, busy.ID)

	// A converted or disqualified lead is evaluated when its events arrive, too.
	other := e.record(t, tn, "s1", ingest.TypeSignup, "bob", "", now)
	mustRun[lead.UpdatedLead](t, e, tn.owner, "lead.disqualify", lead.DisqualifyInput{LeadID: other.LeadID, Reason: lead.ReasonNotAFit})
	for i := range 3 {
		e.record(t, tn, fmt.Sprintf("b%d", i), ingest.TypeUsage, "bob", "", now)
	}
	e.wantPQL(t, tn.ws, other.LeadID, 60, busy.ID)

	// A duplicate event changes nothing, the flag included.
	keyActor := &command.Actor{Kind: command.ActorIntegration, ID: tn.key, Workspace: tn.ws, Lines: command.OnlyLines(tn.line), Scope: []string{ingest.RecordCommand}}
	_, err := e.run(keyActor, ingest.RecordCommand, ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: ingest.ProductEvent{
		ID: "u4", Type: ingest.TypeUsage, OccurredAt: now, User: ingest.ProductUser{ExternalID: "ada", Email: "ada@example.com"},
	}})
	wantCode(t, err, ingest.ErrDuplicateEvent.Code)
	e.wantPQL(t, tn.ws, first.LeadID, 60, busy.ID)
}

// The refusals of the rule commands, each with its code; a refused command writes nothing.
func TestRuleCommandRefusals(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	r := createRule(t, e, tn, "Signed up", 10, event(ingest.TypeSignup))
	good := pql.CreatePQLRuleInput{ProductID: tn.product, Name: "Rule", Score: 50, Conditions: []pql.PQLCondition{event(ingest.TypeSignup)}}

	agent := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: tn.ws, Role: command.RoleAdmin, Lines: command.AllLines()}
	for _, a := range []*command.Actor{tn.member, agent} {
		_, err := e.run(a, "pql_rule.create", good)
		wantCode(t, err, command.ErrForbidden.Code)
		_, err = e.run(a, "pql_rule.delete", pql.PQLRuleTarget{RuleID: r.ID})
		wantCode(t, err, command.ErrForbidden.Code)
	}
	for name, in := range map[string]pql.CreatePQLRuleInput{
		"blank name":      {ProductID: tn.product, Name: "  ", Score: 50, Conditions: good.Conditions},
		"score 0":         {ProductID: tn.product, Name: "Rule", Score: 0, Conditions: good.Conditions},
		"score 101":       {ProductID: tn.product, Name: "Rule", Score: 101, Conditions: good.Conditions},
		"no conditions":   {ProductID: tn.product, Name: "Rule", Score: 50},
		"bad condition":   {ProductID: tn.product, Name: "Rule", Score: 50, Conditions: []pql.PQLCondition{countAtLeast("usage", 0, 7)}},
		"control in name": {ProductID: tn.product, Name: "Ru\x00le", Score: 50, Conditions: good.Conditions},
	} {
		_, err := e.run(tn.owner, "pql_rule.create", in)
		if ce, ok := errors.AsType[*command.Error](err); !ok || ce.Code != command.CodeInvalidInput {
			t.Errorf("%s: %v", name, err)
		}
	}
	_, err := e.run(tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: r.ID, Conditions: []pql.PQLCondition{event("Nope")}})
	wantCode(t, err, command.CodeInvalidInput)

	_, err = e.run(tn.owner, "pql_rule.create", pql.CreatePQLRuleInput{ProductID: uuid.Must(uuid.NewV7()), Name: "Rule", Score: 50, Conditions: good.Conditions})
	wantCode(t, err, pipeline.ErrProductNotFound.Code)
	_, err = e.run(tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: uuid.Must(uuid.NewV7()), Score: ptr(5)})
	wantCode(t, err, pql.ErrRuleNotFound.Code)

	// Another workspace's product and rule are not found.
	stranger := e.newTenant(t)
	_, err = e.run(stranger.owner, "pql_rule.create", good)
	wantCode(t, err, pipeline.ErrProductNotFound.Code)
	_, err = e.run(stranger.owner, "pql_rule.delete", pql.PQLRuleTarget{RuleID: r.ID})
	wantCode(t, err, pql.ErrRuleNotFound.Code)

	// An archived product takes no new rule; its rules still change. An archived line takes neither.
	mustRun[pipeline.UpdatedProduct](t, e, tn.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: tn.product})
	_, err = e.run(tn.owner, "pql_rule.create", good)
	wantCode(t, err, pipeline.ErrProductArchived.Code)
	mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: r.ID, Score: ptr(20)})
	mustRun[workspace.UpdatedBusinessLine](t, e, tn.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: tn.line})
	_, err = e.run(tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: r.ID, Score: ptr(30)})
	wantCode(t, err, pipeline.ErrBusinessLineArchived.Code)

	rules, err := e.reader.Rules(t.Context(), tn.owner, tn.product, true)
	if err != nil || len(rules) != 1 || rules[0].Score != 20 || rules[0].Version != 2 {
		t.Errorf("after the refusals: %v %+v", err, rules)
	}
}

// A member restricted to another line sees neither the product's rules nor its preview; the preview is
// for owners and admins (docs/SPEC.md R-3.10.10).
func TestQueriesKeepToTheReadersLines(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	createRule(t, e, tn, "Signed up", 10, event(ingest.TypeSignup))
	restricted := person(tn.ws, command.RoleMember)
	restricted.Lines = command.OnlyLines(tn.other)
	_, err := e.reader.Rules(t.Context(), restricted, tn.product, false)
	wantCode(t, err, pipeline.ErrProductNotFound.Code)
	_, err = e.reader.Preview(t.Context(), tn.member, tn.product, []pql.PQLCondition{event(ingest.TypeSignup)}, time.Now())
	wantCode(t, err, command.ErrForbidden.Code)
	_, err = e.reader.Preview(t.Context(), tn.owner, uuid.Must(uuid.NewV7()), []pql.PQLCondition{event(ingest.TypeSignup)}, time.Now())
	wantCode(t, err, pipeline.ErrProductNotFound.Code)
	_, err = e.reader.Preview(t.Context(), tn.owner, tn.product, nil, time.Now())
	wantCode(t, err, command.CodeInvalidInput)
}

// The match preview counts the product's new and qualified leads the conditions hold for now, as the
// rule editor shows before saving, and stores nothing.
func TestPreviewCountsMatchingLeads(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	at := time.Now().Add(-time.Hour)
	ada := e.record(t, tn, "e1", ingest.TypeUsage, "ada", `{"seats":4}`, at)
	e.record(t, tn, "e2", ingest.TypeUsage, "bob", `{"seats":1}`, at)
	cyd := e.record(t, tn, "e3", ingest.TypeUsage, "cyd", `{"seats":9}`, at)
	mustRun[lead.UpdatedLead](t, e, tn.owner, "lead.disqualify", lead.DisqualifyInput{LeadID: cyd.LeadID, Reason: lead.ReasonSpam})

	p, err := e.reader.Preview(t.Context(), tn.owner, tn.product, []pql.PQLCondition{atLeast(ingest.TypeUsage, "seats", "3")}, time.Now())
	if err != nil || p != (pql.PQLPreview{Leads: 2, Matching: 1}) {
		t.Errorf("preview %v %+v", err, p)
	}
	e.wantPQL(t, tn.ws, ada.LeadID, 0)
}

// Rule changes and events of one product, run at once, neither deadlock nor leave a lead behind: every
// new or qualified lead ends with what an evaluation of the rules and signals now in the database says.
// (Whether they take turns is TestRuleChangesWaitForEventsInFlight's.)
func TestRuleChangesAndEventsTakeTurns(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	users := []string{"ada", "bob", "cyd", "dee"}
	for _, u := range users {
		e.record(t, tn, "first-"+u, ingest.TypeSignup, u, "", time.Now())
	}
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := range 6 {
		wg.Go(func() {
			_, err := e.run(tn.owner, "pql_rule.create", pql.CreatePQLRuleInput{
				ProductID: tn.product, Name: fmt.Sprint("Rule ", i), Score: 10 + i,
				Conditions: []pql.PQLCondition{event(ingest.TypeActivated), countAtLeast(ingest.TypeUsage, 1+i%3, 7)},
			})
			errs <- err
		})
		for _, u := range users {
			wg.Go(func() {
				keyActor := &command.Actor{Kind: command.ActorIntegration, ID: tn.key, Workspace: tn.ws, Lines: command.OnlyLines(tn.line), Scope: []string{ingest.RecordCommand}}
				typ := ingest.TypeUsage
				if i == 0 {
					typ = ingest.TypeActivated
				}
				_, err := e.run(keyActor, ingest.RecordCommand, ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: ingest.ProductEvent{
					ID: fmt.Sprint(u, i), Type: typ, OccurredAt: time.Now(), User: ingest.ProductUser{ExternalID: u, Email: u + "@example.com"},
				}})
				errs <- err
			})
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	// What an evaluation now finds: no lead changes.
	recheck := mustRun[pql.UpdatedPQLRule](t, e, tn.owner, "pql_rule.update", pql.UpdatePQLRuleInput{RuleID: firstRule(t, e, tn), Name: ptr("Rule 0")})
	if recheck.Evaluation != (pql.PQLEvaluation{Leads: len(users), Changed: 0}) {
		t.Errorf("a fresh evaluation changed %d leads", recheck.Evaluation.Changed)
	}
}

// holdInput is the input of the stand-in for an event in flight.
type holdInput struct {
	ProductID uuid.UUID `json:"productId"`
}

// A rule change waits for the events of its product in flight (pql.Share, as ingest.record takes it),
// so its evaluation sees their signals and theirs see its rule; events of the product go on side by
// side.
func TestRuleChangesWaitForEventsInFlight(t *testing.T) {
	started, release := make(chan struct{}, 2), make(chan struct{})
	hold := command.Define(command.Info{Name: "test.hold_evaluations", Permission: command.PermData, Summary: "Hold a product's evaluations (test)"},
		func(ctx context.Context, tx command.Tx, actor *command.Actor, in holdInput) (holdInput, []command.EntityRef, error) {
			if err := pql.Share(ctx, tx, actor.Workspace, in.ProductID); err != nil {
				return holdInput{}, nil, err
			}
			started <- struct{}{}
			<-release
			return in, nil, nil
		})
	e := newEnv(t, hold)
	tn := e.newTenant(t)
	unhold := sync.OnceFunc(func() { close(release) })
	t.Cleanup(unhold) // a failing test lets the holders go before the database goes
	held := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := e.run(tn.owner, "test.hold_evaluations", holdInput{ProductID: tn.product})
			held <- err
		}()
	}
	for range 2 {
		select {
		case <-started:
		case <-time.After(10 * time.Second):
			t.Fatal("two events of the product did not go on side by side")
		}
	}
	created := make(chan error, 1)
	go func() {
		_, err := e.run(tn.owner, "pql_rule.create", pql.CreatePQLRuleInput{ProductID: tn.product, Name: "Signed up", Score: 10, Conditions: []pql.PQLCondition{event(ingest.TypeSignup)}})
		created <- err
	}()
	select {
	case err := <-created:
		t.Fatalf("the rule change did not wait for the events in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	unhold()
	for range 2 {
		if err := <-held; err != nil {
			t.Fatal(err)
		}
	}
	select {
	case err := <-created:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the rule change did not go on once the events were recorded")
	}
}

// ingest.record waits while a rule change of its product is in flight (it shares what the rule
// commands hold alone: LockPqlProduct's advisory lock, taken here directly).
func TestEventsWaitForRuleChangesInFlight(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	locked, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	unlock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(func() { // a failing test lets go of the lock before the database goes
		unlock()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	go func() {
		done <- e.store.WithTenant(context.Background(), tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), "SELECT pg_advisory_xact_lock(hashtextextended('pql:' || $1::uuid::text || ':' || $2::uuid::text, 0))", tn.ws, tn.product)
			close(locked)
			<-release
			return err
		})
	}()
	<-locked
	keyActor := &command.Actor{Kind: command.ActorIntegration, ID: tn.key, Workspace: tn.ws, Lines: command.OnlyLines(tn.line), Scope: []string{ingest.RecordCommand}}
	recorded := make(chan error, 1)
	go func() {
		_, err := e.run(keyActor, ingest.RecordCommand, ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: ingest.ProductEvent{
			ID: "e1", Type: ingest.TypeSignup, OccurredAt: time.Now(), User: ingest.ProductUser{ExternalID: "ada", Email: "ada@example.com"},
		}})
		recorded <- err
	}()
	select {
	case err := <-recorded:
		t.Fatalf("ingest.record did not wait for the rule change in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-recorded:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ingest.record did not go on once the rule change was done")
	}
}

func firstRule(t *testing.T, e *env, tn *tenant) uuid.UUID {
	t.Helper()
	rules, err := e.reader.Rules(t.Context(), tn.owner, tn.product, false)
	if err != nil || len(rules) == 0 {
		t.Fatalf("rules: %v %+v", err, rules)
	}
	return rules[0].ID
}

// Each evaluation is timed in crm_pql_evaluation_seconds by what started it, when the request's
// context has the metrics (docs/SPEC.md R-3.10.9).
func TestEvaluationsAreTimed(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	reader := sdkmetric.NewManualReader()
	ctx := pql.WithMetrics(context.Background(), pql.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))))
	in := pql.CreatePQLRuleInput{ProductID: tn.product, Name: "Signed up", Score: 10, Conditions: []pql.PQLCondition{event(ingest.TypeSignup)}}
	if _, err := e.layer.Run(ctx, tn.owner, "pql_rule.create", in, command.Options{}); err != nil {
		t.Fatal(err)
	}
	keyActor := &command.Actor{Kind: command.ActorIntegration, ID: tn.key, Workspace: tn.ws, Lines: command.OnlyLines(tn.line), Scope: []string{ingest.RecordCommand}}
	ev := ingest.ProductEvent{ID: "e1", Type: ingest.TypeSignup, OccurredAt: time.Now(), User: ingest.ProductUser{ExternalID: "ada", Email: "ada@example.com"}}
	if _, err := e.layer.Run(ctx, keyActor, ingest.RecordCommand, ingest.RecordInput{ProductID: tn.product, BusinessLineID: tn.line, Event: ev}, command.Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.reader.Preview(ctx, tn.owner, tn.product, in.Conditions, time.Now()); err != nil {
		t.Fatal(err)
	}
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	counts := map[string]uint64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			h, ok := m.Data.(metricdata.Histogram[float64])
			if m.Name != "crm_pql_evaluation_seconds" || !ok {
				continue
			}
			for _, p := range h.DataPoints {
				v, _ := p.Attributes.Value("trigger")
				counts[v.AsString()] += p.Count
			}
		}
	}
	if counts["rule_change"] != 1 || counts["ingest"] != 1 || counts["preview"] != 1 {
		t.Errorf("evaluations timed %v", counts)
	}
	// Without the metrics in the context nothing is recorded, and nothing fails.
	if _, err := e.reader.Preview(t.Context(), tn.owner, tn.product, in.Conditions, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// pql_rule.create waits for a product.archive in flight (which holds the product's row, as the
// UPDATE here does) and then refuses: a rule is never added to an archived product (docs/SPEC.md
// R-3.10.8).
func TestCreateWaitsForAnArchiveInFlight(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	locked, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	unlock := sync.OnceFunc(func() { close(release) })
	t.Cleanup(func() { // a failing test lets go of the row before the database goes
		unlock()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	go func() {
		done <- e.store.WithTenant(context.Background(), tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
			_, err := tx.Exec(context.Background(), "UPDATE products SET archived_at = now() WHERE workspace_id = $1 AND id = $2", tn.ws, tn.product)
			close(locked)
			<-release
			return err
		})
	}()
	<-locked
	created := make(chan error, 1)
	go func() {
		_, err := e.run(tn.owner, "pql_rule.create", pql.CreatePQLRuleInput{ProductID: tn.product, Name: "Signed up", Score: 10, Conditions: []pql.PQLCondition{event(ingest.TypeSignup)}})
		created <- err
	}()
	select {
	case err := <-created:
		t.Fatalf("pql_rule.create did not wait for the archive in flight: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	select {
	case err := <-created:
		wantCode(t, err, pipeline.ErrProductArchived.Code)
	case <-time.After(10 * time.Second):
		t.Fatal("pql_rule.create did not go on once the archive was done")
	}
}
