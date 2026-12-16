// Package agent is the agents of a workspace (docs/SPEC.md §3.13, R-3.13.3 to R-3.13.6): the
// principals the team's own AI agents authenticate as, their business-line access, their autonomy
// policy (the overrides of command/policy.go's defaults) and their API tokens.
//
// An agent always acts with the member role, in all business lines or a chosen set; everything an
// agent may never do (the "never" column of §2) the command layer refuses whatever its policy. Owners
// and admins create and change agents (permission agents). A token is shown once, when created; the
// database keeps its SHA-256 and its last 4 characters only. A request presents it as
// `Authorization: Bearer crm_at_…` on the workspace's host; the Authenticator finds it in the request's
// workspace and answers the agent's actor, read as it is now, so a changed policy, line access or
// status applies from the next request.
package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Limits of an agent's fields.
const (
	MaxName        = 100
	MaxDescription = 1000
	// MaxChosenLines is the most business lines a chosen set may name, as for members.
	MaxChosenLines = workspace.MaxChosenLines
)

// Status is whether an agent's credentials work.
type Status string

// The statuses of an agent.
const (
	StatusActive      Status = "active"
	StatusDeactivated Status = "deactivated"
)

// Statuses are the statuses of an agent, as the contract offers them.
var Statuses = []Status{StatusActive, StatusDeactivated}

// The expected outcomes of this package's commands (docs/SPEC.md §5.3).
var (
	// ErrAgentNotFound: no such agent in this workspace.
	ErrAgentNotFound = command.NotFound("agent_not_found", "no such agent in this workspace")
	// ErrNameTaken: another agent of the workspace has this name, whatever its case.
	ErrNameTaken = &command.Error{Kind: command.KindConflict, Code: "agent_name_taken", Detail: "another agent has this name"}
	// ErrDeactivated: the agent is deactivated, so it gets no new credentials until it is reactivated.
	ErrDeactivated = &command.Error{Kind: command.KindConflict, Code: "agent_deactivated", Detail: "the agent is deactivated; reactivate it first"}
)

// Agent is an agent as the API shows it.
type Agent struct {
	ID            uuid.UUID           `json:"id"`
	Name          string              `json:"name"`
	Description   string              `json:"description"`
	AllLines      bool                `json:"allLines" doc:"true: every business line, including lines created later"`
	BusinessLines []uuid.UUID         `json:"businessLines" nullable:"false" doc:"The chosen lines when allLines is false; empty otherwise"`
	Status        Status              `json:"status" enum:"active,deactivated" doc:"deactivated: its tokens authenticate nothing until it is reactivated"`
	Version       int64               `json:"version"`
	CreatedAt     time.Time           `json:"createdAt"`
	CreatedBy     contact.Attribution `json:"createdBy"`
}

func agentFrom(a *db.Agent, lines []uuid.UUID) Agent {
	if a.AllLines || lines == nil {
		lines = []uuid.UUID{}
	}
	return Agent{
		ID: a.ID, Name: a.Name, Description: a.Description, AllLines: a.AllLines, BusinessLines: lines,
		Status: Status(a.Status), Version: a.Version, CreatedAt: a.CreatedAt,
		CreatedBy: contact.Attribution{Kind: command.ActorKind(a.CreatedByKind), ID: a.CreatedByID},
	}
}

// ref is the event's reference to an agent: of the workspace, not of a line.
func ref(id uuid.UUID) command.EntityRef { return command.EntityRef{Type: "agent", ID: id} }

// UpdatedAgent is the answer of the commands that change an agent: the agent and what changed.
type UpdatedAgent struct {
	Agent
	Changes []command.Change `json:"changes" nullable:"false"`
}

func checkName(name string) error {
	if err := command.CheckLine("the name", name, MaxName); err != nil {
		return fmt.Errorf("check the name: %w", err)
	}
	return nil
}

func checkDescription(d string) error {
	if err := command.CheckText("the description", d, MaxDescription); err != nil {
		return fmt.Errorf("check the description: %w", err)
	}
	return nil
}

// CreateAgentInput is the input of agent.create.
type CreateAgentInput struct {
	Name        string      `json:"name" minLength:"1" maxLength:"100" doc:"Unique in the workspace, whatever its case, e.g. Triage; surrounding spaces are dropped"`
	Description string      `json:"description,omitempty" maxLength:"1000" doc:"What the agent does, for the people who approve its proposals"`
	AllLines    bool        `json:"allLines,omitempty" doc:"Every business line, including lines created later"`
	Lines       []uuid.UUID `json:"businessLines,omitempty" maxItems:"100" doc:"The chosen lines, when allLines is false: one or more"`
}

// Validate refuses a blank name, a description with control characters, and access that is neither
// all lines nor a chosen set.
func (in CreateAgentInput) Validate() error {
	if err := checkName(in.Name); err != nil {
		return err
	}
	if err := checkDescription(in.Description); err != nil {
		return err
	}
	if err := workspace.CheckAccess(in.AllLines, in.Lines); err != nil {
		return fmt.Errorf("check the access: %w", err)
	}
	return nil
}

// BusinessLines are the lines the input names: the actor must have access to each.
func (in CreateAgentInput) BusinessLines() []uuid.UUID { return in.Lines }

// VersionOf says creating an agent checks no version.
func (CreateAgentInput) VersionOf() string { return command.NoVersion }

// Create creates an agent (R-3.13.3).
var Create = command.Define(command.Info{
	Name: "agent.create", Permission: command.PermAgents,
	Summary: "Create an agent",
	Description: "A principal your own AI agent authenticates as, with an API token (agent_token.create). It acts with the member role, " +
		"in all business lines or the chosen ones, under the default autonomy policy until agent.set_policy changes it. " +
		"A name another agent of the workspace has, whatever its case, is 409 agent_name_taken; a line not of the workspace is 404 business_line_not_found.",
}, create)

func create(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateAgentInput) (Agent, []command.EntityRef, error) {
	lines, err := workspace.ChosenLines(ctx, tx, actor.Workspace, in.Lines)
	if err != nil {
		return Agent{}, nil, fmt.Errorf("the chosen lines: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Agent{}, nil, fmt.Errorf("agent id: %w", err)
	}
	kind, by := contact.Creator(actor)
	a, err := tx.Q.CreateAgent(ctx, db.CreateAgentParams{
		WorkspaceID: actor.Workspace, ID: id, Name: strings.TrimSpace(in.Name), Description: in.Description,
		AllLines: in.AllLines, CreatedByKind: kind, CreatedByID: by,
	})
	if store.UniqueViolation(err, "agents_name") {
		return Agent{}, nil, ErrNameTaken
	}
	if err != nil {
		return Agent{}, nil, fmt.Errorf("create the agent: %w", err)
	}
	if err := insertLines(ctx, tx, &a, lines); err != nil {
		return Agent{}, nil, err
	}
	return agentFrom(&a, lines), []command.EntityRef{ref(a.ID)}, nil
}

// UpdateAgentInput is the input of agent.update: the fields given change, the others stay.
type UpdateAgentInput struct {
	AgentID     uuid.UUID   `json:"agentId"`
	Name        *string     `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"Unique in the workspace, whatever its case; surrounding spaces are dropped"`
	Description *string     `json:"description,omitempty" maxLength:"1000"`
	AllLines    *bool       `json:"allLines,omitempty" doc:"true: every business line, including lines created later; false: the businessLines given"`
	Lines       []uuid.UUID `json:"businessLines,omitempty" maxItems:"100" doc:"The chosen lines: one or more. With allLines absent or false, they replace the agent's access"`
}

// access is the access the input sets, if it sets one.
func (in *UpdateAgentInput) access() (allLines, set bool) {
	switch {
	case in.AllLines != nil:
		return *in.AllLines, true
	case len(in.Lines) > 0:
		return false, true
	}
	return false, false
}

// Validate refuses a blank name, a description with control characters, and access that is neither
// all lines nor a chosen set.
func (in UpdateAgentInput) Validate() error {
	if in.Name != nil {
		if err := checkName(*in.Name); err != nil {
			return err
		}
	}
	if in.Description != nil {
		if err := checkDescription(*in.Description); err != nil {
			return err
		}
	}
	if all, set := in.access(); set {
		if err := workspace.CheckAccess(all, in.Lines); err != nil {
			return fmt.Errorf("check the access: %w", err)
		}
	}
	return nil
}

// BusinessLines are the lines the input names: the actor must have access to each.
func (in UpdateAgentInput) BusinessLines() []uuid.UUID { return in.Lines }

// VersionOf names the record If-Match carries the version of.
func (UpdateAgentInput) VersionOf() string { return "agent" }

// Update renames an agent, changes its description or its business-line access (If-Match: the
// agent's version; R-3.13.3).
var Update = command.Define(command.Info{
	Name: "agent.update", Permission: command.PermAgents,
	Summary: "Change an agent",
	Description: "Its name, description or business-line access; a changed access applies from the agent's next request. " +
		"An unknown agent is 404 agent_not_found, a line not of the workspace 404 business_line_not_found, and a name another agent has, whatever its case, 409 agent_name_taken.",
}, update)

func update(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateAgentInput) (UpdatedAgent, []command.EntityRef, error) {
	a, lines, err := lockAgent(ctx, tx, actor, in.AgentID)
	if err != nil {
		return UpdatedAgent{}, nil, err
	}
	before := agentFrom(&a, lines)
	after := before
	if in.Name != nil {
		after.Name = strings.TrimSpace(*in.Name)
	}
	if in.Description != nil {
		after.Description = *in.Description
	}
	if all, set := in.access(); set {
		chosen, lerr := workspace.ChosenLines(ctx, tx, actor.Workspace, in.Lines)
		if lerr != nil {
			return UpdatedAgent{}, nil, fmt.Errorf("the chosen lines: %w", lerr)
		}
		after.AllLines, after.BusinessLines = all, chosen
	}
	changes := command.AddChange([]command.Change{}, "name", before.Name, after.Name)
	changes = command.AddChange(changes, "description", before.Description, after.Description)
	changes = command.AddChange(changes, "allLines", before.AllLines, after.AllLines)
	if !slices.Equal(before.BusinessLines, after.BusinessLines) {
		changes = append(changes, command.Change{Field: "businessLines", From: before.BusinessLines, To: after.BusinessLines})
	}
	if len(changes) == 0 {
		return UpdatedAgent{Agent: before, Changes: changes}, []command.EntityRef{ref(a.ID)}, nil
	}
	a, err = tx.Q.UpdateAgent(ctx, db.UpdateAgentParams{
		WorkspaceID: actor.Workspace, ID: a.ID, Name: after.Name, Description: after.Description, AllLines: after.AllLines,
	})
	if store.UniqueViolation(err, "agents_name") {
		return UpdatedAgent{}, nil, ErrNameTaken
	}
	if err != nil {
		return UpdatedAgent{}, nil, fmt.Errorf("update the agent: %w", err)
	}
	if !slices.Equal(before.BusinessLines, after.BusinessLines) || before.AllLines != after.AllLines {
		if err := tx.Q.DeleteAgentLines(ctx, db.DeleteAgentLinesParams{WorkspaceID: actor.Workspace, AgentID: a.ID}); err != nil {
			return UpdatedAgent{}, nil, fmt.Errorf("replace the chosen lines: %w", err)
		}
		if err := insertLines(ctx, tx, &a, after.BusinessLines); err != nil {
			return UpdatedAgent{}, nil, err
		}
	}
	return UpdatedAgent{Agent: agentFrom(&a, after.BusinessLines), Changes: changes}, []command.EntityRef{ref(a.ID)}, nil
}

// AgentInput names an agent: the input of agent.deactivate and agent.reactivate.
type AgentInput struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is
	AgentID uuid.UUID `json:"agentId"`
}

// VersionOf names the record If-Match carries the version of.
func (AgentInput) VersionOf() string { return "agent" }

// Deactivate deactivates an agent (If-Match: the agent's version): from its next request on, its
// tokens are 401 unauthenticated. Deactivating a deactivated agent changes nothing (R-3.13.4).
var Deactivate = command.Define(command.Info{
	Name: "agent.deactivate", Permission: command.PermAgents,
	Summary:     "Deactivate an agent",
	Description: "Its tokens stop working at once (401 unauthenticated) and it gets no new ones until it is reactivated; its tokens, policy and history stay. An unknown agent is 404 agent_not_found.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in AgentInput) (UpdatedAgent, []command.EntityRef, error) {
	return setStatus(ctx, tx, actor, in.AgentID, StatusDeactivated)
})

// Reactivate reactivates a deactivated agent (If-Match: the agent's version): its tokens that are
// neither revoked nor expired work again. Reactivating an active agent changes nothing (R-3.13.4).
var Reactivate = command.Define(command.Info{
	Name: "agent.reactivate", Permission: command.PermAgents,
	Summary:     "Reactivate an agent",
	Description: "Its tokens that are neither revoked nor expired work again. An unknown agent is 404 agent_not_found.",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in AgentInput) (UpdatedAgent, []command.EntityRef, error) {
	return setStatus(ctx, tx, actor, in.AgentID, StatusActive)
})

func setStatus(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, status Status) (UpdatedAgent, []command.EntityRef, error) {
	a, lines, err := lockAgent(ctx, tx, actor, id)
	if err != nil {
		return UpdatedAgent{}, nil, err
	}
	changes := command.AddChange([]command.Change{}, "status", Status(a.Status), status)
	if len(changes) > 0 {
		if a, err = tx.Q.SetAgentStatus(ctx, db.SetAgentStatusParams{WorkspaceID: actor.Workspace, ID: a.ID, Status: string(status)}); err != nil {
			return UpdatedAgent{}, nil, fmt.Errorf("set the agent's status: %w", err)
		}
	}
	return UpdatedAgent{Agent: agentFrom(&a, lines), Changes: changes}, []command.EntityRef{ref(a.ID)}, nil
}

// PolicyDefault is the value of agent.set_policy that removes the agent's override: the command or
// query returns to its category's default.
const PolicyDefault = "default"

// SetPolicyInput is the input of agent.set_policy.
type SetPolicyInput struct {
	AgentID uuid.UUID `json:"agentId"`
	Command string    `json:"command" minLength:"1" maxLength:"100" doc:"A data command or a query of the server, by name (e.g. deal.move, deals.list): agents.get lists them"`
	Policy  string    `json:"policy" enum:"auto,propose,deny,default" doc:"auto: runs; propose: a person approves it first; deny: refused; default: the category's default. A query takes only auto, deny or default"`
}

// Validate refuses a name that is no data command or query of the server, a policy that is none, and
// a read set to propose (R-3.13.2).
func (in SetPolicyInput) Validate() error {
	if _, ok := command.PolicyTable()[in.Command]; !ok {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%q is no data command or query of the server", in.Command))
	}
	p := command.Policy(in.Policy)
	switch {
	case in.Policy == PolicyDefault:
	case !p.Valid():
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("policy %q is not auto, propose, deny or default", in.Policy))
	case p == command.PolicyPropose && command.CategoryOf(in.Command) == command.CategoryRead:
		return command.Invalid(command.CodeInvalidInput, in.Command+" is a read: it takes auto or deny, never propose")
	}
	return nil
}

// VersionOf names the record If-Match carries the version of.
func (SetPolicyInput) VersionOf() string { return "agent" }

// SetPolicy sets an agent's policy for one data command or query (If-Match: the agent's version),
// or returns it to the default; it applies from the agent's next request (R-3.13.2, R-3.13.3).
var SetPolicy = command.Define(command.Info{
	Name: "agent.set_policy", Permission: command.PermAgents,
	Summary: "Set an agent's policy for a command or query",
	Description: "auto, propose or deny for one data command or query, or default to return it to its category's default. " +
		"Whatever the policy, an agent never runs what the agent column of the roles table denies it. An unknown agent is 404 agent_not_found.",
}, setPolicy)

func setPolicy(ctx context.Context, tx command.Tx, actor *command.Actor, in SetPolicyInput) (UpdatedAgent, []command.EntityRef, error) {
	a, lines, err := lockAgent(ctx, tx, actor, in.AgentID)
	if err != nil {
		return UpdatedAgent{}, nil, err
	}
	overrides, err := readOverrides(ctx, tx.Q, actor.Workspace, a.ID)
	if err != nil {
		return UpdatedAgent{}, nil, err
	}
	before := PolicyDefault
	if o, ok := overrides[in.Command]; ok {
		before = string(o)
	}
	changes := command.AddChange([]command.Change{}, "policy."+in.Command, before, in.Policy)
	if len(changes) == 0 {
		return UpdatedAgent{Agent: agentFrom(&a, lines), Changes: changes}, []command.EntityRef{ref(a.ID)}, nil
	}
	if in.Policy == PolicyDefault {
		err = tx.Q.DeleteAgentPolicy(ctx, db.DeleteAgentPolicyParams{WorkspaceID: actor.Workspace, AgentID: a.ID, Command: in.Command})
	} else {
		err = tx.Q.UpsertAgentPolicy(ctx, db.UpsertAgentPolicyParams{WorkspaceID: actor.Workspace, AgentID: a.ID, Command: in.Command, Policy: in.Policy})
	}
	if err != nil {
		return UpdatedAgent{}, nil, fmt.Errorf("set the policy: %w", err)
	}
	if a, err = tx.Q.BumpAgentVersion(ctx, db.BumpAgentVersionParams{WorkspaceID: actor.Workspace, ID: a.ID}); err != nil {
		return UpdatedAgent{}, nil, fmt.Errorf("record the policy's change: %w", err)
	}
	return UpdatedAgent{Agent: agentFrom(&a, lines), Changes: changes}, []command.EntityRef{ref(a.ID)}, nil
}

// lockAgent locks an agent of the workspace, checks the version the caller read (If-Match) and reads
// its chosen lines.
func lockAgent(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Agent, []uuid.UUID, error) {
	a, err := tx.Q.LockAgent(ctx, db.LockAgentParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return db.Agent{}, nil, fmt.Errorf("agent %s: %w", id, ErrAgentNotFound)
	case err != nil:
		return db.Agent{}, nil, fmt.Errorf("read the agent: %w", err)
	}
	if err = tx.CheckExpectedVersion(a.Version); err != nil {
		return db.Agent{}, nil, fmt.Errorf("agent %s: %w", id, err)
	}
	lines, err := readLines(ctx, tx.Q, &a)
	if err != nil {
		return db.Agent{}, nil, err
	}
	return a, lines, nil
}

// readLines is the agent's chosen lines, sorted; empty with all lines.
func readLines(ctx context.Context, q *db.Queries, a *db.Agent) ([]uuid.UUID, error) {
	if a.AllLines {
		return []uuid.UUID{}, nil
	}
	rows, err := q.ListAgentLines(ctx, db.ListAgentLinesParams{WorkspaceID: a.WorkspaceID, AgentID: &a.ID})
	if err != nil {
		return nil, fmt.Errorf("read the agent's lines: %w", err)
	}
	lines := make([]uuid.UUID, len(rows))
	for i := range rows {
		lines[i] = rows[i].BusinessLineID
	}
	return workspace.SortLines(lines), nil
}

// readOverrides is the agent's policy overrides, by name.
func readOverrides(ctx context.Context, q *db.Queries, ws, agentID uuid.UUID) (map[string]command.Policy, error) {
	rows, err := q.ListAgentPolicies(ctx, db.ListAgentPoliciesParams{WorkspaceID: ws, AgentID: agentID})
	if err != nil {
		return nil, fmt.Errorf("read the agent's policy: %w", err)
	}
	out := make(map[string]command.Policy, len(rows))
	for _, r := range rows {
		out[r.Command] = command.Policy(r.Policy)
	}
	return out, nil
}

func insertLines(ctx context.Context, tx command.Tx, a *db.Agent, lines []uuid.UUID) error {
	if a.AllLines || len(lines) == 0 {
		return nil
	}
	if err := tx.Q.InsertAgentLines(ctx, db.InsertAgentLinesParams{WorkspaceID: a.WorkspaceID, AgentID: a.ID, Lines: lines}); err != nil {
		return fmt.Errorf("store the chosen lines: %w", err)
	}
	return nil
}

// Commands are this package's commands.
func Commands() []command.Command {
	return []command.Command{Create, Update, Deactivate, Reactivate, SetPolicy, CreateToken, RevokeToken}
}
