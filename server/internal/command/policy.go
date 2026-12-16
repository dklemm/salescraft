package command

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

// Policy is what an agent's autonomy policy does with a command or a query (docs/SPEC.md §3.13): run
// it, turn it into a Proposal for a person to approve, or refuse it.
type Policy string

// The policies of docs/SPEC.md §3.13.
const (
	PolicyAuto    Policy = "auto"
	PolicyPropose Policy = "propose"
	PolicyDeny    Policy = "deny"
)

// Policies are every policy. Adapters that list them (an enum in the API contract) are tested against
// this list.
var Policies = []Policy{PolicyAuto, PolicyPropose, PolicyDeny}

// Valid reports whether p is one of the policies of docs/SPEC.md §3.13.
func (p Policy) Valid() bool { return slices.Contains(Policies, p) }

// Category groups the data commands and the queries by what they do to the CRM; each category has the
// default policy of docs/SPEC.md §3.13 (R-3.13.1).
type Category string

// The categories.
const (
	// CategoryRead: every query, the analysis tools.
	CategoryRead Category = "read"
	// CategoryNote: writing, changing and pinning notes.
	CategoryNote Category = "note"
	// CategoryActivity: planning, logging and completing activities, logging an outbound touch.
	CategoryActivity Category = "activity"
	// CategoryLeadCreate: creating leads (also by a capture).
	CategoryLeadCreate Category = "lead_create"
	// CategoryEnrich: creating and completing people and organisations, their links and relationships,
	// a lead's details and score, who works on a deal, prospect lists and their members.
	CategoryEnrich Category = "enrich"
	// CategoryMove: moving a deal to a stage, a lead to another status.
	CategoryMove Category = "move"
	// CategoryValue: changing a deal (its value among its fields).
	CategoryValue Category = "value"
	// CategoryClose: winning, losing or reopening a deal.
	CategoryClose Category = "close"
	// CategoryConvert: converting a lead into a deal.
	CategoryConvert Category = "convert"
	// CategoryMerge: merging two people or two organisations.
	CategoryMerge Category = "merge"
	// CategoryDelete: deleting a record.
	CategoryDelete Category = "delete"
	// CategoryOther: everything else, and any command missing from the table: the safe side.
	CategoryOther Category = "other"
)

// categoryDefaults is the default policy of each category (docs/SPEC.md §3.13).
var categoryDefaults = map[Category]Policy{
	CategoryRead: PolicyAuto, CategoryNote: PolicyAuto, CategoryActivity: PolicyAuto,
	CategoryLeadCreate: PolicyAuto, CategoryEnrich: PolicyAuto,
	CategoryMove: PolicyPropose, CategoryValue: PolicyPropose, CategoryClose: PolicyPropose,
	CategoryConvert: PolicyPropose, CategoryMerge: PolicyPropose,
	CategoryDelete: PolicyDeny,
	CategoryOther:  PolicyPropose,
}

// Categories are every category, in the order the policy grid shows them.
var Categories = []Category{
	CategoryRead, CategoryNote, CategoryActivity, CategoryLeadCreate, CategoryEnrich, CategoryMove,
	CategoryValue, CategoryClose, CategoryConvert, CategoryMerge, CategoryDelete, CategoryOther,
}

// Default is the category's default policy.
func (c Category) Default() Policy {
	if p, ok := categoryDefaults[c]; ok {
		return p
	}
	return categoryDefaults[CategoryOther]
}

// policyCategories is the one table that maps every data command (permission PermData) and every
// query to its category (docs/proposals/agents.md §3.1). A registry test fails when a data command or a
// query of the server has no entry here, or when an entry names neither. A command missing from it
// (only possible in tests) counts as CategoryOther.
//
// Commands the defaults of docs/SPEC.md §3.13 do not name are placed on the side the table's comments
// give (assumed 2026-12-16, not confirmed; docs/assumptions/agents.md#a13).
var policyCategories = map[string]Category{
	// Notes and activities: auto.
	"note.create": CategoryNote, "note.update": CategoryNote, "note.pin": CategoryNote, "note.restore": CategoryNote,
	"activity.create": CategoryActivity, "activity.update": CategoryActivity, "activity.complete": CategoryActivity,
	"activity.reopen": CategoryActivity, "activity.restore": CategoryActivity,
	"touch.log": CategoryActivity,

	// Lead creation and enrichment: auto.
	"lead.create": CategoryLeadCreate, "capture.submit": CategoryLeadCreate,
	"lead.update": CategoryEnrich, "lead.set_score": CategoryEnrich,
	"person.create": CategoryEnrich, "person.update": CategoryEnrich,
	"person.link_organisation": CategoryEnrich, "person.unlink_organisation": CategoryEnrich,
	"organisation.create": CategoryEnrich, "organisation.update": CategoryEnrich,
	"relationship.create": CategoryEnrich, "relationship.update": CategoryEnrich,
	"deal.add_person": CategoryEnrich, "deal.remove_person": CategoryEnrich,
	"prospect_list.create": CategoryEnrich, "prospect_list.update": CategoryEnrich,
	"prospect_list.add_members": CategoryEnrich, "prospect_list.remove_members": CategoryEnrich,
	"prospect_list.set_member_status": CategoryEnrich,

	// Stage moves, value changes, won and lost, conversions, merges: propose.
	"deal.move": CategoryMove, "lead.qualify": CategoryMove, "lead.disqualify": CategoryMove, "lead.reopen": CategoryMove,
	"deal.update": CategoryValue,
	"deal.win":    CategoryClose, "deal.lose": CategoryClose, "deal.reopen": CategoryClose,
	"lead.convert": CategoryConvert,
	"person.merge": CategoryMerge, "organisation.merge": CategoryMerge,

	// Deletes: deny.
	"deal.delete": CategoryDelete, "person.delete": CategoryDelete, "organisation.delete": CategoryDelete,
	"lead.delete": CategoryDelete, "activity.delete": CategoryDelete, "note.delete": CategoryDelete,
	"relationship.delete": CategoryDelete,

	// The rest: propose. Creating a deal, restoring a deleted record, archiving a list and importing a
	// file change more than the record an agent names.
	"deal.create": CategoryOther, "deal.restore": CategoryOther, "person.restore": CategoryOther,
	"organisation.restore": CategoryOther, "lead.restore": CategoryOther,
	"prospect_list.archive": CategoryOther, "prospect_list.unarchive": CategoryOther,
	"import.upload": CategoryOther, "import.run": CategoryOther, "import.discard": CategoryOther,

	// Every query reads: auto.
	"forecast": CategoryRead, "win_loss": CategoryRead,
	"members.list": CategoryRead, "business_lines.list": CategoryRead, "products.list": CategoryRead,
	"ingest_keys.list": CategoryRead, "capture_tokens.list": CategoryRead, "pipelines.list": CategoryRead,
	"lost_reasons.list": CategoryRead, "custom_fields.list": CategoryRead, "people.list": CategoryRead,
	"people.get": CategoryRead, "organisations.list": CategoryRead, "organisations.get": CategoryRead,
	"deals.list": CategoryRead, "deals.get": CategoryRead, "pipelines.board": CategoryRead,
	"pipeline.snapshot": CategoryRead, "activity_types.list": CategoryRead, "activities.list": CategoryRead,
	"today.get": CategoryRead, "timeline.get": CategoryRead, "search.get": CategoryRead,
	"prospect_lists.list": CategoryRead, "prospect_lists.members": CategoryRead, "leads.list": CategoryRead,
	"leads.counts": CategoryRead, "leads.get": CategoryRead, "signals.list": CategoryRead,
	"invites.list": CategoryRead, "currencies.list": CategoryRead, "pql_rules.list": CategoryRead,
	"pql_rules.preview": CategoryRead, "imports.list": CategoryRead, "imports.get": CategoryRead,
	"imports.preview": CategoryRead, "agents.list": CategoryRead, "agents.get": CategoryRead,
	"agent_tokens.list": CategoryRead, "proposals.list": CategoryRead, "proposals.get": CategoryRead,
	"outreach.rules": CategoryRead, "outreach.verified_countries": CategoryRead, "outreach.eligibility": CategoryRead,
}

// PolicyTable is a copy of the table of categories, by command or query name: for the registry test
// and the policy grid (agents.get).
func PolicyTable() map[string]Category { return maps.Clone(policyCategories) }

// CategoryOf is the category of the named command or query: its entry in the table, else CategoryOther.
func CategoryOf(name string) Category {
	if c, ok := policyCategories[name]; ok {
		return c
	}
	return CategoryOther
}

// DefaultPolicy is the policy an agent without an override has for the named command or query.
func DefaultPolicy(name string) Policy { return CategoryOf(name).Default() }

// AgentPolicy is an agent's autonomy policy: its overrides of the defaults, by command or query name.
// Adapters read it with the agent's line access on every request, so a changed policy applies from the
// next one. A nil *AgentPolicy is the defaults.
type AgentPolicy struct {
	// Agent is the agent's name, for the refusals' detail.
	Agent string
	// Overrides are the agent's policies that differ from the defaults. A read takes only PolicyAuto
	// or PolicyDeny: proposing a read means nothing.
	Overrides map[string]Policy
}

// For is the agent's policy for the named command or query: its override, else the default.
func (p *AgentPolicy) For(name string) Policy {
	if p != nil {
		if o, ok := p.Overrides[name]; ok {
			return o
		}
	}
	return DefaultPolicy(name)
}

func (p *AgentPolicy) clone() *AgentPolicy {
	if p == nil {
		return nil
	}
	c := *p
	c.Overrides = maps.Clone(p.Overrides)
	return &c
}

// validate refuses an override that is no policy, or a read set to propose: a bug in the adapter
// that read the policy (agent.set_policy refuses both).
func (p *AgentPolicy) validate() error {
	if p == nil {
		return nil
	}
	for name, o := range p.Overrides {
		switch {
		case !o.Valid():
			return fmt.Errorf("%w: unknown policy %q for %s", errInvalidActor, o, name)
		case o == PolicyPropose && CategoryOf(name) == CategoryRead:
			return fmt.Errorf("%w: a read (%s) cannot be proposed", errInvalidActor, name)
		}
	}
	return nil
}

// agentName is how a refusal names the agent.
func (p *AgentPolicy) agentName() string {
	if p == nil || p.Agent == "" {
		return "this agent"
	}
	return "agent " + p.Agent
}

// The refusals of the autonomy policy.
var (
	// ErrAgentPolicyDenied: the agent's policy denies the command or query.
	ErrAgentPolicyDenied = &Error{Kind: KindForbidden, Code: "agent_policy_denied", Detail: "the agent's policy denies this"}
	// ErrProposeInstead: the agent's policy says a person approves the command first. The layer turns
	// it into a Proposal (R-3.12.4); only a chain that has no layer behind it would see it as a refusal.
	ErrProposeInstead = &Error{Kind: KindForbidden, Code: "approval_required", Detail: "the agent's policy needs a person's approval for this"}
)

// AutonomyPolicy applies an agent's autonomy policy (docs/SPEC.md §3.13) to a data command: deny
// refuses it (ErrAgentPolicyDenied), propose returns ErrProposeInstead, which the layer turns into a
// Proposal, auto lets the next check decide. A run of an approved Proposal (ApprovedBy set) skips the policy: the person decided. People,
// crmd itself, integrations, and commands outside PermData (an agent's own credentials, PermAgentAuth)
// pass.
func AutonomyPolicy(_ context.Context, actor *Actor, info Info, _ any) error {
	if actor.Kind != ActorAgent || info.Permission != PermData || actor.ApprovedBy != nil {
		return nil
	}
	switch actor.Policy.For(info.Name) {
	case PolicyDeny:
		return ErrAgentPolicyDenied.WithDetail(fmt.Sprintf("%s is denied for %s (policy)", info.Name, actor.Policy.agentName()))
	case PolicyPropose:
		return ErrProposeInstead.WithDetail(fmt.Sprintf("%s needs a person's approval for %s (policy)", info.Name, actor.Policy.agentName()))
	default:
		return nil
	}
}

// QueryPolicy applies an agent's autonomy policy to a query, for the adapters that serve queries: a
// query the policy denies is ErrAgentPolicyDenied; everyone else, and every other policy, passes (a
// read is never proposed). An actor the command path would refuse as a bug of its adapter (R-3.13.2: a
// policy on anyone but an agent, a policy value that is none of the three, a proposed read) is refused
// here the same way, never let through.
func QueryPolicy(actor *Actor, queryID string) error {
	if err := actor.validate(); err != nil {
		return fmt.Errorf("query %s: %w", queryID, err)
	}
	if actor.Kind != ActorAgent || actor.Policy.For(queryID) != PolicyDeny {
		return nil
	}
	return ErrAgentPolicyDenied.WithDetail(fmt.Sprintf("%s is denied for %s (policy)", queryID, actor.Policy.agentName()))
}
