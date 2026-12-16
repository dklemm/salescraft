package agent_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// join is the values as an enum tag lists them.
func join[S ~string](values []S, extra ...string) string {
	out := make([]string, 0, len(values)+len(extra))
	for _, v := range values {
		out = append(out, string(v))
	}
	return strings.Join(append(out, extra...), ",")
}

// enumTag is the enum tag of the struct field.
func enumTag[T any](field string) string {
	f, ok := reflect.TypeFor[T]().FieldByName(field)
	if !ok {
		panic("no field " + field)
	}
	return f.Tag.Get("enum")
}

// The contract's enums for the policy grid, an agent's status, set_policy's policy and a token's
// scopes are exactly the Go sets they stand for, so a new category, policy, status or scope reaches
// the API contract and the generated clients (make gen) or fails here.
func TestEnumTagsAreTheGoSets(t *testing.T) {
	policies := join(command.Policies)
	for field, tag := range map[string][2]string{ // the tag, then the set
		"PolicyEntry.Category":    {enumTag[agent.PolicyEntry]("Category"), join(command.Categories)},
		"PolicyEntry.Default":     {enumTag[agent.PolicyEntry]("Default"), policies},
		"PolicyEntry.Override":    {enumTag[agent.PolicyEntry]("Override"), policies},
		"PolicyEntry.Policy":      {enumTag[agent.PolicyEntry]("Policy"), policies},
		"SetPolicyInput.Policy":   {enumTag[agent.SetPolicyInput]("Policy"), join(command.Policies, agent.PolicyDefault)},
		"Agent.Status":            {enumTag[agent.Agent]("Status"), join(agent.Statuses)},
		"AgentToken.Scopes":       {enumTag[agent.AgentToken]("Scopes"), join(agent.Scopes)},
		"CreateTokenInput.Scopes": {enumTag[agent.CreateTokenInput]("Scopes"), join(agent.Scopes)},
	} {
		if tag[0] != tag[1] {
			t.Errorf("%s enum %q, want %q", field, tag[0], tag[1])
		}
	}
}

// Each agent and token command's description names its own error codes with their statuses, as the
// commands return them, so the API contract publishes them (docs/SPEC.md R-3.13.3 to R-3.13.5).
func TestCommandsPublishTheirOwnCodes(t *testing.T) {
	notFound := "404 " + pipeline.ErrBusinessLineNotFound.Code
	agentNotFound := "404 " + agent.ErrAgentNotFound.Code
	nameTaken := "409 " + agent.ErrNameTaken.Code
	want := map[string][]string{
		agent.Create.Info().Name:      {nameTaken, notFound},
		agent.Update.Info().Name:      {agentNotFound, nameTaken, notFound},
		agent.Deactivate.Info().Name:  {agentNotFound},
		agent.Reactivate.Info().Name:  {agentNotFound},
		agent.SetPolicy.Info().Name:   {agentNotFound},
		agent.CreateToken.Info().Name: {agentNotFound, "409 " + agent.ErrDeactivated.Code},
		agent.RevokeToken.Info().Name: {"404 " + agent.ErrTokenNotFound.Code},
	}
	for _, c := range agent.Commands() {
		info := c.Info()
		codes, ok := want[info.Name]
		if !ok {
			t.Errorf("%s: no codes to check", info.Name)
		}
		for _, code := range codes {
			if !strings.Contains(info.Description, code) {
				t.Errorf("%s: the description does not name %s: %q", info.Name, code, info.Description)
			}
		}
	}
}
