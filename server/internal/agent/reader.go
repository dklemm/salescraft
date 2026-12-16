package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// PolicyEntry is one row of an agent's policy grid: a data command or a query, its category and
// default, the agent's override if it has one, and the policy that applies.
type PolicyEntry struct {
	Name     string           `json:"name" doc:"The command's or query's name, e.g. deal.move or deals.list"`
	Kind     string           `json:"kind" enum:"command,query"`
	Category command.Category `json:"category" enum:"read,note,activity,lead_create,enrich,move,value,close,convert,merge,delete,other"`
	Default  command.Policy   `json:"default" enum:"auto,propose,deny" doc:"The category's default"`
	Override command.Policy   `json:"override,omitempty" enum:"auto,propose,deny" doc:"The agent's own policy; absent: the default applies"`
	Policy   command.Policy   `json:"policy" enum:"auto,propose,deny" doc:"What applies: the override, else the default"`
}

// AgentDetail is an agent with its policy grid (agents.get).
type AgentDetail struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is
	Agent
	Policy []PolicyEntry `json:"policy" nullable:"false" doc:"Every data command and query, by category in the grid's order, then by name"`
}

// Grid is the policy grid of an agent with the overrides: every data command and query of the server
// (command.PolicyTable), by category in the order of command.Categories, then by name.
func Grid(overrides map[string]command.Policy) []PolicyEntry {
	table := command.PolicyTable()
	out := make([]PolicyEntry, 0, len(table))
	for name, category := range table {
		e := PolicyEntry{Name: name, Kind: "command", Category: category, Default: category.Default()}
		if category == command.CategoryRead {
			e.Kind = "query"
		}
		e.Override = overrides[name]
		e.Policy = cmp.Or(e.Override, e.Default)
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b PolicyEntry) int {
		return cmp.Or(
			cmp.Compare(slices.Index(command.Categories, a.Category), slices.Index(command.Categories, b.Category)),
			cmp.Compare(a.Name, b.Name),
		)
	})
	return out
}

// Reader runs the agents' queries: owners and admins only (permission agents, else
// command.ErrForbidden).
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

func (r *Reader) read(ctx context.Context, actor *command.Actor, fn store.TxFunc) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errors.New("agent: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermAgents) {
		return command.ErrForbidden
	}
	if err := r.store.WithTenant(ctx, actor.Workspace, fn); err != nil {
		return fmt.Errorf("agent: read: %w", err)
	}
	return nil
}

// Agents lists the workspace's agents, deactivated ones too, by name.
func (r *Reader) Agents(ctx context.Context, actor *command.Actor) ([]Agent, error) {
	out := []Agent{}
	err := r.read(ctx, actor, func(q *db.Queries, _ pgx.Tx) error {
		rows, err := q.ListAgents(ctx, actor.Workspace)
		if err != nil {
			return fmt.Errorf("list the agents: %w", err)
		}
		lines, err := q.ListAgentLines(ctx, db.ListAgentLinesParams{WorkspaceID: actor.Workspace})
		if err != nil {
			return fmt.Errorf("list the agents' lines: %w", err)
		}
		byAgent := map[uuid.UUID][]uuid.UUID{}
		for _, l := range lines {
			byAgent[l.AgentID] = append(byAgent[l.AgentID], l.BusinessLineID)
		}
		for i := range rows {
			out = append(out, agentFrom(&rows[i], workspace.SortLines(byAgent[rows[i].ID])))
		}
		return nil
	})
	return out, err
}

// Agent is an agent with its policy grid; ErrAgentNotFound when the workspace has no such agent.
func (r *Reader) Agent(ctx context.Context, actor *command.Actor, id uuid.UUID) (AgentDetail, error) {
	var out AgentDetail
	err := r.read(ctx, actor, func(q *db.Queries, _ pgx.Tx) error {
		a, lines, err := getAgent(ctx, q, actor.Workspace, id)
		if err != nil {
			return err
		}
		overrides, err := readOverrides(ctx, q, actor.Workspace, a.ID)
		if err != nil {
			return err
		}
		out = AgentDetail{Agent: agentFrom(&a, lines), Policy: Grid(overrides)}
		return nil
	})
	return out, err
}

// Tokens lists an agent's API tokens, revoked and expired ones too, newest first; ErrAgentNotFound
// when the workspace has no such agent.
func (r *Reader) Tokens(ctx context.Context, actor *command.Actor, agentID uuid.UUID) ([]AgentToken, error) {
	out := []AgentToken{}
	err := r.read(ctx, actor, func(q *db.Queries, _ pgx.Tx) error {
		if _, _, err := getAgent(ctx, q, actor.Workspace, agentID); err != nil {
			return err
		}
		rows, err := q.ListAgentTokens(ctx, db.ListAgentTokensParams{WorkspaceID: actor.Workspace, AgentID: agentID})
		if err != nil {
			return fmt.Errorf("list the agent's tokens: %w", err)
		}
		for i := range rows {
			out = append(out, tokenFrom(&rows[i]))
		}
		return nil
	})
	return out, err
}

func getAgent(ctx context.Context, q *db.Queries, ws, id uuid.UUID) (db.Agent, []uuid.UUID, error) {
	a, err := q.GetAgent(ctx, db.GetAgentParams{WorkspaceID: ws, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return db.Agent{}, nil, ErrAgentNotFound
	case err != nil:
		return db.Agent{}, nil, fmt.Errorf("read the agent: %w", err)
	}
	lines, err := readLines(ctx, q, &a)
	return a, lines, err
}
