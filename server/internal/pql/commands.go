package pql

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreatePQLRuleInput is the input of pql_rule.create.
type CreatePQLRuleInput struct {
	ProductID  uuid.UUID      `json:"productId"`
	Name       string         `json:"name" minLength:"1" maxLength:"100" doc:"What the rule finds, e.g. Activated team; surrounding spaces are dropped. Shown with the lead's PQL badge"`
	Score      int            `json:"score" minimum:"1" maximum:"100" doc:"The PQL score a match gives the lead"`
	Conditions []PQLCondition `json:"conditions" minItems:"1" maxItems:"10" nullable:"false" doc:"All of them hold for a lead to match"`
	Active     *bool          `json:"active,omitempty" doc:"false: kept, but no lead is evaluated with it; absent: true"`
}

// VersionOf says creating a rule checks no version.
func (CreatePQLRuleInput) VersionOf() string { return command.NoVersion }

// Validate checks the name, the score and the conditions (ValidateConditions).
func (in CreatePQLRuleInput) Validate() error {
	if err := checkName(in.Name); err != nil {
		return err
	}
	if err := checkScore(in.Score); err != nil {
		return err
	}
	return ValidateConditions(in.Conditions)
}

// UpdatePQLRuleInput is the input of pql_rule.update (If-Match: the rule's version): the fields given
// change, the others stay.
type UpdatePQLRuleInput struct {
	RuleID     uuid.UUID      `json:"ruleId"`
	Name       *string        `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"Surrounding spaces are dropped"`
	Score      *int           `json:"score,omitempty" minimum:"1" maximum:"100"`
	Conditions []PQLCondition `json:"conditions,omitempty" minItems:"1" maxItems:"10" doc:"All of them, replacing the rule's"`
	Active     *bool          `json:"active,omitempty"`
}

// Validate checks the fields given.
func (in UpdatePQLRuleInput) Validate() error {
	if in.Name != nil {
		if err := checkName(*in.Name); err != nil {
			return err
		}
	}
	if in.Score != nil {
		if err := checkScore(*in.Score); err != nil {
			return err
		}
	}
	if in.Conditions != nil {
		return ValidateConditions(in.Conditions)
	}
	return nil
}

// PQLRuleTarget is the input of pql_rule.delete.
type PQLRuleTarget struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	RuleID uuid.UUID `json:"ruleId"`
}

// VersionOf says deleting a rule checks no version.
func (PQLRuleTarget) VersionOf() string { return command.NoVersion }

// PQLEvaluation is what a rule change found when it evaluated the product's leads again.
type PQLEvaluation struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	Leads   int `json:"leads" doc:"The product's new and qualified leads evaluated again"`
	Changed int `json:"changed" doc:"Of them, the leads whose PQL rules or score changed"`
}

// EvaluatedPQLRule is the answer of pql_rule.create: the rule, and the evaluation of the product's leads.
type EvaluatedPQLRule struct {
	PQLRule
	Evaluation PQLEvaluation `json:"evaluation"`
}

// UpdatedPQLRule is the answer of pql_rule.update and pql_rule.delete: the rule, what changed, and the
// evaluation of the product's leads.
type UpdatedPQLRule struct {
	EvaluatedPQLRule
	Changes []command.Change `json:"changes" nullable:"false"`
}

// Commands are the PQL rules' commands (permission settings: owners and admins).
func Commands() []command.Command {
	return []command.Command{
		command.Define(command.Info{
			Name: "pql_rule.create", Permission: command.PermSettings,
			Summary: "Create a PQL rule for a product",
			Description: "A rule flags a lead of the product as a PQL, with the rule's score, when all of its conditions hold over the person's " +
				"signals of the product. The product's new and qualified leads are evaluated again at once; later events evaluate their lead " +
				"when they arrive. A match never changes the lead's status.",
		}, createRule),
		command.Define(command.Info{
			Name: "pql_rule.update", Permission: command.PermSettings,
			Summary:     "Change a PQL rule",
			Description: "Changes the fields given; the product's new and qualified leads are evaluated again at once.",
		}, updateRule),
		command.Define(command.Info{
			Name: "pql_rule.delete", Permission: command.PermSettings,
			Summary: "Delete a PQL rule",
			Description: "The rule no longer applies; the product's new and qualified leads are evaluated again at once. Deleting a deleted " +
				"rule changes nothing.",
		}, deleteRule),
	}
}

func createRule(ctx context.Context, tx command.Tx, actor *command.Actor, in CreatePQLRuleInput) (EvaluatedPQLRule, []command.EntityRef, error) {
	p, err := openProduct(ctx, tx, actor, in.ProductID, true)
	if err != nil {
		return EvaluatedPQLRule{}, nil, err
	}
	if p.ArchivedAt != nil {
		return EvaluatedPQLRule{}, nil, pipeline.ErrProductArchived
	}
	conds, err := json.Marshal(in.Conditions)
	if err != nil {
		return EvaluatedPQLRule{}, nil, fmt.Errorf("encode the conditions: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return EvaluatedPQLRule{}, nil, fmt.Errorf("rule id: %w", err)
	}
	active := in.Active == nil || *in.Active
	byKind, byID := contact.Creator(actor)
	row, err := tx.Q.CreatePqlRule(ctx, db.CreatePqlRuleParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: p.BusinessLineID, ProductID: p.ID, Name: strings.TrimSpace(in.Name),
		Score: int16(in.Score), Conditions: conds, Active: active, CreatedByKind: byKind, CreatedByID: byID, //nolint:gosec // G115: Validate keeps the score within 1 to 100
	})
	if err != nil {
		return EvaluatedPQLRule{}, nil, fmt.Errorf("create the rule: %w", err)
	}
	return evaluated(ctx, tx, actor, &row)
}

func updateRule(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdatePQLRuleInput) (UpdatedPQLRule, []command.EntityRef, error) {
	row, err := lockRule(ctx, tx, actor, in.RuleID)
	if err != nil {
		return UpdatedPQLRule{}, nil, err
	}
	if err = tx.CheckExpectedVersion(row.Version); err != nil {
		return UpdatedPQLRule{}, nil, fmt.Errorf("pql rule %s: %w", row.ID, err)
	}
	if row.DeletedAt != nil {
		return UpdatedPQLRule{}, nil, ErrRuleDeleted
	}
	before, err := ruleFrom(&row)
	if err != nil {
		return UpdatedPQLRule{}, nil, err
	}
	params, changes, err := updated(&row, &before, &in)
	if err != nil {
		return UpdatedPQLRule{}, nil, err
	}
	if len(changes) > 0 {
		if row, err = tx.Q.UpdatePqlRule(ctx, params); err != nil {
			return UpdatedPQLRule{}, nil, fmt.Errorf("update the rule: %w", err)
		}
	}
	return updatedRule(ctx, tx, actor, &row, changes)
}

// updated is the rule's stored fields after the update, and the changes it makes.
func updated(row *db.PqlRule, before *PQLRule, in *UpdatePQLRuleInput) (db.UpdatePqlRuleParams, []command.Change, error) {
	p := db.UpdatePqlRuleParams{
		WorkspaceID: row.WorkspaceID, ID: row.ID, Name: row.Name, Score: row.Score, Conditions: row.Conditions, Active: row.Active,
	}
	var changes []command.Change
	if in.Name != nil {
		p.Name = strings.TrimSpace(*in.Name)
		changes = command.AddChange(changes, "name", row.Name, p.Name)
	}
	if in.Score != nil {
		p.Score = int16(*in.Score) //nolint:gosec // G115: Validate keeps the score within 1 to 100
		changes = command.AddChange(changes, "score", int(row.Score), *in.Score)
	}
	if in.Conditions != nil {
		conds, err := json.Marshal(in.Conditions)
		if err != nil {
			return p, nil, fmt.Errorf("encode the conditions: %w", err)
		}
		// Compared as written by the same encoder, so an equal set of conditions is no change.
		was, err := json.Marshal(before.Conditions)
		if err != nil {
			return p, nil, fmt.Errorf("encode the rule's conditions: %w", err)
		}
		if !bytes.Equal(was, conds) {
			p.Conditions = conds
			changes = append(changes, command.Change{Field: "conditions", From: before.Conditions, To: in.Conditions})
		}
	}
	if in.Active != nil {
		p.Active = *in.Active
		changes = command.AddChange(changes, "active", row.Active, *in.Active)
	}
	return p, changes, nil
}

func deleteRule(ctx context.Context, tx command.Tx, actor *command.Actor, in PQLRuleTarget) (UpdatedPQLRule, []command.EntityRef, error) {
	row, err := lockRule(ctx, tx, actor, in.RuleID)
	if err != nil {
		return UpdatedPQLRule{}, nil, err
	}
	var changes []command.Change
	if row.DeletedAt == nil {
		if row, err = tx.Q.DeletePqlRule(ctx, db.DeletePqlRuleParams{WorkspaceID: actor.Workspace, ID: row.ID}); err != nil {
			return UpdatedPQLRule{}, nil, fmt.Errorf("delete the rule: %w", err)
		}
		changes = contact.DeletedChange(nil, row.DeletedAt)
	}
	return updatedRule(ctx, tx, actor, &row, changes)
}

// updatedRule is the answer of an update or a deletion: the rule evaluated (evaluated) and its changes.
func updatedRule(ctx context.Context, tx command.Tx, actor *command.Actor, row *db.PqlRule, changes []command.Change) (UpdatedPQLRule, []command.EntityRef, error) {
	r, refs, err := evaluated(ctx, tx, actor, row)
	if err != nil {
		return UpdatedPQLRule{}, nil, err
	}
	return UpdatedPQLRule{EvaluatedPQLRule: r, Changes: command.NonNil(changes)}, refs, nil
}

// evaluated evaluates the rule's product's leads again and answers the rule with that evaluation. The
// event names the rule, the product and each lead whose PQL rules or score changed.
func evaluated(ctx context.Context, tx command.Tx, actor *command.Actor, row *db.PqlRule) (EvaluatedPQLRule, []command.EntityRef, error) {
	r, err := ruleFrom(row)
	if err != nil {
		return EvaluatedPQLRule{}, nil, err
	}
	ev, changed, err := reevaluate(ctx, tx, actor.Workspace, row.ProductID)
	if err != nil {
		return EvaluatedPQLRule{}, nil, err
	}
	refs := make([]command.EntityRef, 0, 2+len(changed))
	refs = append(refs, command.InLine("pql_rule", row.ID, row.BusinessLineID), command.InLine("product", row.ProductID, row.BusinessLineID))
	for _, id := range changed {
		refs = append(refs, command.InLine("lead", id, row.BusinessLineID))
	}
	return EvaluatedPQLRule{PQLRule: r, Evaluation: ev}, refs, nil
}

// openProduct is the product of a rule the actor may see, its line shared (not archived meanwhile),
// and the product's evaluations held for this transaction alone (LockPqlProduct). With hold, the
// product's row is shared too, so it is not archived meanwhile either (pql_rule.create: a rule is
// never added to an archived product); product.archive takes the row before the line, as here.
func openProduct(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, hold bool) (db.GetPqlProductRow, error) {
	var p db.GetPqlProductRow
	var err error
	if hold {
		var row db.SharePqlProductRowRow
		row, err = tx.Q.SharePqlProductRow(ctx, db.SharePqlProductRowParams{WorkspaceID: actor.Workspace, ID: id})
		p = db.GetPqlProductRow(row)
	} else {
		p, err = tx.Q.GetPqlProduct(ctx, db.GetPqlProductParams{WorkspaceID: actor.Workspace, ID: id})
	}
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(p.BusinessLineID)):
		return db.GetPqlProductRow{}, pipeline.ErrProductNotFound
	case err != nil:
		return db.GetPqlProductRow{}, fmt.Errorf("read the product: %w", err)
	}
	if _, err = contact.ShareLine(ctx, tx, actor, p.BusinessLineID, pipeline.ErrProductNotFound); err != nil {
		return db.GetPqlProductRow{}, err //nolint:wrapcheck // the line's refusal, as it is
	}
	if err = tx.Q.LockPqlProduct(ctx, db.LockPqlProductParams{WorkspaceID: actor.Workspace, ProductID: p.ID}); err != nil {
		return db.GetPqlProductRow{}, fmt.Errorf("hold the product's evaluations: %w", err)
	}
	return p, nil
}

// lockRule is the rule the actor may see, locked, after its product (openProduct): the product's
// evaluations first, then the rule, as every rule command takes them.
func lockRule(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.PqlRule, error) {
	r, err := tx.Q.GetPqlRule(ctx, db.GetPqlRuleParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(r.BusinessLineID)):
		return db.PqlRule{}, ErrRuleNotFound
	case err != nil:
		return db.PqlRule{}, fmt.Errorf("read the rule: %w", err)
	}
	if _, err = openProduct(ctx, tx, actor, r.ProductID, false); err != nil {
		return db.PqlRule{}, err
	}
	r, err = tx.Q.LockPqlRule(ctx, db.LockPqlRuleParams{WorkspaceID: actor.Workspace, ID: id})
	if err != nil {
		return db.PqlRule{}, fmt.Errorf("lock the rule: %w", err)
	}
	return r, nil
}

// activeRules are the product's rules an evaluation applies.
func activeRules(ctx context.Context, q *db.Queries, ws, product uuid.UUID) ([]PQLRule, error) {
	rows, err := q.ListActivePqlRules(ctx, db.ListActivePqlRulesParams{WorkspaceID: ws, ProductID: product})
	if err != nil {
		return nil, fmt.Errorf("read the product's rules: %w", err)
	}
	rules := make([]PQLRule, len(rows))
	for i := range rows {
		if rules[i], err = ruleFrom(&rows[i]); err != nil {
			return nil, err
		}
	}
	return rules, nil
}

// signalsOf reads, by person, the people's signals of the product that an evaluation of the rules at
// now needs (reads): never more than that, so neither an event nor a rule change reads a person's
// whole history. Evaluate gives the same result over them as over all of the person's signals.
func signalsOf(ctx context.Context, q *db.Queries, ws, product uuid.UUID, rules []PQLRule, people []uuid.UUID, now time.Time) (map[uuid.UUID][]Signal, error) {
	if types, _ := Types(rules); len(types) == 0 || len(people) == 0 {
		return map[uuid.UUID][]Signal{}, nil
	}
	p := readsOf(rules)
	p.WorkspaceID, p.ProductID, p.PersonIds, p.Now = ws, product, people, now
	rows, err := q.ListPqlSignals(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("read the signals: %w", err)
	}
	out := make(map[uuid.UUID][]Signal, len(people))
	for i := range rows {
		s := &rows[i]
		out[s.PersonID] = append(out[s.PersonID], Signal{Type: s.Type, OccurredAt: s.OccurredAt, Properties: s.Properties})
	}
	return out, nil
}

// readsOf is what ListPqlSignals reads for the rules' conditions: an event condition one signal of
// its type ever (days 0); a count_at_least condition its count of the newest signals of its type in
// its window (a signal the product dated ahead of now included, as Evaluate counts it); a
// property_at_least condition the signal of its type with the highest numeric value of its property.
// Each read once.
func readsOf(rules []PQLRule) db.ListPqlSignalsParams {
	type window struct {
		typ         string
		days, count int32
	}
	type property struct{ typ, name string }
	var windows []window
	var props []property
	var p db.ListPqlSignalsParams
	for i := range rules {
		for _, c := range rules[i].Conditions {
			switch c.Kind {
			case KindEvent:
				windows = appendNew(windows, window{c.Type, 0, 1})
			case KindCountAtLeast:
				windows = appendNew(windows, window{c.Type, clamped(c.WithinDays, maxReadDays), clamped(c.Count, math.MaxInt32)})
			case KindPropertyAtLeast:
				props = appendNew(props, property{c.Type, c.Property})
			}
		}
	}
	for _, w := range windows {
		p.WindowTypes, p.WindowDays, p.WindowCounts = append(p.WindowTypes, w.typ), append(p.WindowDays, w.days), append(p.WindowCounts, w.count)
	}
	for _, pr := range props {
		p.PropertyTypes, p.PropertyNames = append(p.PropertyTypes, pr.typ), append(p.PropertyNames, pr.name)
	}
	p.WindowTypes, p.WindowDays, p.WindowCounts = command.NonNil(p.WindowTypes), command.NonNil(p.WindowDays), command.NonNil(p.WindowCounts)
	p.PropertyTypes, p.PropertyNames = command.NonNil(p.PropertyTypes), command.NonNil(p.PropertyNames)
	return p
}

// maxReadDays bounds the window a read asks for: far beyond any condition's withinDays (at most
// MaxWithinDays), and small enough that the database's arithmetic on it cannot overflow.
const maxReadDays = 1 << 20

func appendNew[T comparable](s []T, v T) []T {
	if slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

// clamped is n within 0 to limit, as an int32.
func clamped(n, limit int) int32 {
	return int32(min(max(n, 0), limit)) //nolint:gosec // G115: within 0 to limit, which fits an int32
}

// ResultOf is what a lead's last evaluation said, from its stored fields.
func ResultOf(ruleIDs []uuid.UUID, score *int16) Result {
	r := Result{RuleIDs: ruleIDs}
	if score != nil {
		s := int(*score)
		r.Score = &s
	}
	return r
}

// storeResult writes a result to the leads.
func storeResult(ctx context.Context, q *db.Queries, ws uuid.UUID, res Result, leads []uuid.UUID) error {
	var score *int16
	if res.Score != nil {
		s := int16(*res.Score) //nolint:gosec // G115: a rule's score, 1 to 100
		score = &s
	}
	if _, err := q.SetLeadsPql(ctx, db.SetLeadsPqlParams{WorkspaceID: ws, Ids: leads, RuleIds: command.NonNil(res.RuleIDs), PqlScore: score}); err != nil {
		return fmt.Errorf("store the leads' PQL flags: %w", err)
	}
	return nil
}

// reevaluate evaluates the product's new and qualified leads in use with its active rules, at the
// transaction's time, and stores what changed: the evaluation's counts and the leads that changed.
// Leads with the same new result are written together.
func reevaluate(ctx context.Context, tx command.Tx, ws, product uuid.UUID) (PQLEvaluation, []uuid.UUID, error) {
	defer observe(ctx, triggerRuleChange, time.Now())
	leads, err := tx.Q.ListPqlLeads(ctx, db.ListPqlLeadsParams{WorkspaceID: ws, ProductID: &product})
	if err != nil {
		return PQLEvaluation{}, nil, fmt.Errorf("read the product's leads: %w", err)
	}
	if len(leads) == 0 {
		return PQLEvaluation{}, nil, nil
	}
	rules, err := activeRules(ctx, tx.Q, ws, product)
	if err != nil {
		return PQLEvaluation{}, nil, err
	}
	people := make([]uuid.UUID, 0, len(leads))
	for i := range leads {
		people = append(people, *leads[i].PersonID) // ListPqlLeads reads only leads with a person
	}
	now := tx.Now()
	signals, err := signalsOf(ctx, tx.Q, ws, product, rules, people, now)
	if err != nil {
		return PQLEvaluation{}, nil, err
	}
	type group struct {
		res   Result
		leads []uuid.UUID
	}
	var groups []*group
	byKey := map[string]*group{}
	var changed []uuid.UUID
	for i := range leads {
		l := &leads[i]
		res := Evaluate(rules, signals[*l.PersonID], now)
		if res.Equal(ResultOf(l.PqlRuleIds, l.PqlScore)) {
			continue
		}
		key := fmt.Sprint(res.RuleIDs, scoreOf(res)) // a result has a score exactly when it has rules
		g := byKey[key]
		if g == nil {
			g = &group{res: res}
			byKey[key] = g
			groups = append(groups, g)
		}
		g.leads = append(g.leads, l.ID)
		changed = append(changed, l.ID)
	}
	for _, g := range groups {
		if err := storeResult(ctx, tx.Q, ws, g.res, g.leads); err != nil {
			return PQLEvaluation{}, nil, err
		}
	}
	return PQLEvaluation{Leads: len(leads), Changed: len(changed)}, changed, nil
}

func scoreOf(r Result) int {
	if r.Score == nil {
		return 0
	}
	return *r.Score
}

// Share holds the product's evaluations shared until the transaction ends: ingest.record takes it
// before it reads anything it evaluates, so no rule of the product changes meanwhile, while other
// events of the product go on (LockPqlProduct).
func Share(ctx context.Context, tx command.Tx, ws, product uuid.UUID) error {
	if err := tx.Q.SharePqlProduct(ctx, db.SharePqlProductParams{WorkspaceID: ws, ProductID: product}); err != nil {
		return fmt.Errorf("share the product's evaluations: %w", err)
	}
	return nil
}

// EvaluateLead evaluates a lead of the product (ingest.record's, whatever its status) over its
// person's signals with the product's active rules, at the transaction's time, and stores the result
// when it differs from current, what the lead's last evaluation said. It reports whether it changed.
// The caller holds the product's evaluations (Share) and the lead.
func EvaluateLead(ctx context.Context, tx command.Tx, ws, product, lead, person uuid.UUID, current Result) (bool, error) {
	defer observe(ctx, triggerIngest, time.Now())
	rules, err := activeRules(ctx, tx.Q, ws, product)
	if err != nil {
		return false, err
	}
	now := tx.Now()
	signals, err := signalsOf(ctx, tx.Q, ws, product, rules, []uuid.UUID{person}, now)
	if err != nil {
		return false, err
	}
	res := Evaluate(rules, signals[person], now)
	if res.Equal(current) {
		return false, nil
	}
	return true, storeResult(ctx, tx.Q, ws, res, []uuid.UUID{lead})
}
