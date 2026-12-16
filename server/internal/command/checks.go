package command

import (
	"context"
	"fmt"
	"slices"
)

// Check is one step of authorisation: it returns an *Error (KindForbidden) to refuse the command, or
// nil to let the next check decide. Checks run in order before the transaction starts; the first
// refusal wins and nothing is written. Checks see no database: one that decides on stored facts (the
// outreach rules) is a TxCheck.
type Check func(ctx context.Context, actor *Actor, info Info, in any) error

// DefaultChecks are the checks every command passes: the role's permission, an integration's scope,
// then business-line access. The layers crmd serves through take PolicyChecks (app.NewLayer).
func DefaultChecks() []Check { return []Check{RolePermission, IntegrationScope, BusinessLineAccess} }

// PolicyChecks are DefaultChecks followed by an agent's autonomy policy (AutonomyPolicy), whose
// propose the layer turns into a Proposal (docs/SPEC.md §3.12, R-3.12.4): the chain of every layer crmd
// runs people's and agents' commands through (app.NewLayer), so REST and MCP alike apply it. Feature
// packages' tests run their agents on DefaultChecks.
func PolicyChecks() []Check { return append(DefaultChecks(), AutonomyPolicy) }

// RolePermission refuses an actor whose role, or the agent denylist, does not grant the command's
// permission (docs/SPEC.md §2).
func RolePermission(_ context.Context, actor *Actor, info Info, _ any) error {
	if !Allowed(actor, info.Permission) {
		who := fmt.Sprintf("a %s %s", actor.Role, actor.Kind)
		if actor.Kind == ActorIntegration {
			who = "an integration"
		}
		return ErrForbidden.WithDetail(fmt.Sprintf("%s requires the %q permission, which %s does not have",
			info.Name, info.Permission, who))
	}
	return nil
}

// IntegrationScope refuses an integration (a capture token, an ingest key) any command outside its
// scope. The detail names the command, never the token or key. Other actors pass.
func IntegrationScope(_ context.Context, actor *Actor, info Info, _ any) error {
	if actor.Kind == ActorIntegration && !slices.Contains(actor.Scope, info.Name) {
		return ErrForbidden.WithDetail("this integration may not run " + info.Name)
	}
	return nil
}

// BusinessLineAccess refuses a command whose input names a business line the actor has no access to.
func BusinessLineAccess(_ context.Context, actor *Actor, _ Info, in any) error {
	scoped, ok := in.(LineScoped)
	if !ok {
		return nil
	}
	for _, line := range scoped.BusinessLines() {
		if !actor.CanAccessLine(line) {
			return ErrLineForbidden.WithDetail("you have no access to business line " + line.String())
		}
	}
	return nil
}
