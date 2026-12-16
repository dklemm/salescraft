package app

import (
	"context"
	"fmt"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
)

// AgentsOutput is the answer of GET /v1/agents.
type AgentsOutput struct {
	Agents []agent.Agent `json:"agents" nullable:"false"`
}

// AgentTokensOutput is the answer of GET /v1/agents/{id}/tokens.
type AgentTokensOutput struct {
	Tokens []agent.AgentToken `json:"tokens" nullable:"false"`
}

// agentQueries are the agents' queries (docs/SPEC.md R-3.13.3): owners and admins only.
func agentQueries(st *store.Store) []httpapi.Query {
	agents := agent.NewReader(st)
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "agents.list", Path: "agents", Tag: "agent", Permission: command.PermAgents, Summary: "List the agents",
			Description: "The workspace's agents, deactivated ones too, by name, each with its business-line access and status. Owners and admins only.",
		}, func(ctx context.Context, actor *command.Actor, _ httpapi.NoInput) (AgentsOutput, error) {
			a, err := agents.Agents(ctx, actor)
			return AgentsOutput{Agents: a}, err //nolint:wrapcheck // wrapped by the reader
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "agents.get", Path: "agents/{id}", Tag: "agent", Permission: command.PermAgents, Summary: "Show an agent with its policy",
			Description: "An agent and its policy grid: every data command and query with its category, the category's default, the agent's override if any, and the policy that applies. Owners and admins only.",
			Errors:      map[string]string{"404": "agent_not_found: no such agent in this workspace."},
		}, func(ctx context.Context, actor *command.Actor, in IDInput) (agent.AgentDetail, error) {
			return agents.Agent(ctx, actor, in.ID)
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "agent_tokens.list", Path: "agents/{id}/tokens", Tag: "agent_token", Permission: command.PermAgents,
			Summary:     "List an agent's API tokens",
			Description: "The agent's tokens, revoked and expired ones too, newest first, each with its scopes, its token's last 4 characters and when it was last used (never the token). Owners and admins only.",
			Errors:      map[string]string{"404": "agent_not_found: no such agent in this workspace."},
		}, func(ctx context.Context, actor *command.Actor, in IDInput) (AgentTokensOutput, error) {
			t, err := agents.Tokens(ctx, actor, in.ID)
			return AgentTokensOutput{Tokens: t}, err //nolint:wrapcheck // wrapped by the reader
		}),
	}
}

// autonomyRunner applies an agent's autonomy policy (command.AutonomyPolicy, docs/SPEC.md R-3.13.2) to
// every command an agent runs over the API, before the layer's own checks. The layer's default chain
// takes the check over with the propose path (agents/03); until then this keeps an agent that
// authenticated with a token from running what its policy denies or proposes.
type autonomyRunner struct {
	httpapi.Runner
}

// Run refuses an agent's command its policy does not let run, then runs it.
func (r autonomyRunner) Run(ctx context.Context, actor *command.Actor, name string, input any, opts command.Options) (command.Result, error) {
	if actor != nil && actor.Kind == command.ActorAgent {
		if cmd, ok := r.Registry().Lookup(name); ok {
			if err := command.AutonomyPolicy(ctx, actor, cmd.Info(), input); err != nil {
				return command.Result{}, fmt.Errorf("command %s: %w", name, err)
			}
		}
	}
	return r.Runner.Run(ctx, actor, name, input, opts) //nolint:wrapcheck // the layer says what failed
}

// agentBearers are the bearer kinds of agents' API tokens: for the commands (crm:write) and the
// queries (crm:read), each at its rate per agent (docs/SPEC.md R-3.13.5, R-3.13.6).
func agentBearers(o *options) (commands, queries []httpapi.Bearer) {
	if o.store == nil {
		return nil, nil
	}
	auth := agent.NewAuthenticator(o.store, o.now)
	commands = []httpapi.Bearer{{
		Prefix: agent.TokenPrefix, Verify: auth.Verifier(agent.ScopeWrite),
		Rate: httpapi.Rate{PerMinute: agent.CommandsPerMinute, Burst: agent.CommandBurst},
	}}
	queries = []httpapi.Bearer{{
		Prefix: agent.TokenPrefix, Verify: auth.Verifier(agent.ScopeRead),
		Rate: httpapi.Rate{PerMinute: agent.ReadsPerMinute, Burst: agent.ReadBurst},
	}}
	return commands, queries
}
