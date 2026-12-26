package command

// Permission is what a command requires of its actor: one row of the table in docs/SPEC.md §2.
type Permission string

// The permissions, one per row of docs/SPEC.md §2.
const (
	// PermBilling: billing, delete the workspace.
	PermBilling Permission = "billing"
	// PermMembers: users, memberships, roles, line access; the sign-in provider (oidc_provider.set,
	// oidc_provider.remove and the sign-in settings, docs/SPEC.md R-4.5.19 to R-4.5.23).
	PermMembers Permission = "members"
	// PermAgents: agents, their credentials and policies.
	PermAgents Permission = "agents"
	// PermSettings: workspace settings, business lines, products, ingest keys, pipelines, stages,
	// custom fields.
	PermSettings Permission = "settings"
	// PermOutreachRules: outreach rules, mark a country verified.
	PermOutreachRules Permission = "outreach_rules"
	// PermData: work with CRM data (people, organisations, leads, deals, activities, notes, lists) in
	// the lines the actor can access. For agents the autonomy policy decides further.
	PermData Permission = "data"
	// PermOutreachOverride: override a denied outreach command, with a reason.
	PermOutreachOverride Permission = "outreach_override"
	// PermReview: approve or reject Proposals, accept or dismiss Insights.
	PermReview Permission = "review"
	// PermAccount: a person's own sign-in: signing in and out, accepting an invite, setting or
	// resetting their password. Every role holds it; agents never (they use API tokens).
	PermAccount Permission = "account"
	// PermOperator: the operator commands of `crmd admin` (create a workspace). No role and no agent
	// holds it, only crmd itself (ActorSystem); no adapter exposes these commands.
	PermOperator Permission = "operator"
	// PermIngest: record a product's event (ingest.record). No role and no agent holds it, only an
	// integration (an ingest key, scoped to that command) and crmd itself; like PermOperator, no REST
	// command route exposes the commands that need it: they run from the ingest endpoint only.
	PermIngest Permission = "ingest"
	// PermAgentAuth: an agent's own credentials, the counterpart of PermAccount for people: exchanging
	// an OAuth authorisation code for its tokens (oauth.token_issue). Held only by agents, whatever their
	// role, and by crmd itself; no person holds it.
	PermAgentAuth Permission = "agent_auth"
)

// permissions is every permission a command may require.
var permissions = map[Permission]bool{
	PermBilling: true, PermMembers: true, PermAgents: true, PermSettings: true, PermOutreachRules: true,
	PermData: true, PermOutreachOverride: true, PermReview: true, PermAccount: true, PermOperator: true,
	PermIngest: true, PermAgentAuth: true,
}

// rolePermissions is the table of docs/SPEC.md §2 for people: the one place it lives. The command
// layer's authorisation chain (RolePermission) and every handler that asks what a role may do read it
// through Allowed.
var rolePermissions = map[Role]map[Permission]bool{
	RoleOwner: {
		PermBilling: true, PermMembers: true, PermAgents: true, PermSettings: true, PermOutreachRules: true,
		PermData: true, PermOutreachOverride: true, PermReview: true, PermAccount: true,
	},
	RoleAdmin: {
		PermMembers: true, PermAgents: true, PermSettings: true, PermOutreachRules: true,
		PermData: true, PermOutreachOverride: true, PermReview: true, PermAccount: true,
	},
	RoleMember: {PermData: true, PermOutreachOverride: true, PermReview: true, PermAccount: true},
}

// agentPermissions is the agent column of docs/SPEC.md §2: everything marked "never" there is the
// agent denylist, whatever role the agent was given.
var agentPermissions = map[Permission]bool{PermData: true, PermAgentAuth: true}

// agentOnlyPermissions are the agent column's permissions no role grants: an agent holds them whatever
// its role (its own credentials, as every role holds PermAccount).
var agentOnlyPermissions = map[Permission]bool{PermAgentAuth: true}

// integrationPermissions are what an integration (a capture token, an ingest key) may hold at most; its
// scope narrows them to the commands it may run (the IntegrationScope check).
var integrationPermissions = map[Permission]bool{PermData: true, PermIngest: true}

// known reports whether p is one of the permissions above.
func (p Permission) known() bool { return permissions[p] }

// Allowed reports whether the actor's role (and, for agents, the denylist) grants the permission.
// crmd itself (ActorSystem) runs operator commands and holds every permission. An integration has no
// role: it holds PermData and PermIngest, and its scope decides which commands it runs.
func Allowed(a *Actor, p Permission) bool {
	switch a.Kind {
	case ActorSystem:
		return p.known()
	case ActorAgent:
		return agentPermissions[p] && (agentOnlyPermissions[p] || rolePermissions[a.Role][p])
	case ActorUser:
		return rolePermissions[a.Role][p]
	case ActorIntegration:
		return integrationPermissions[p]
	default:
		return false
	}
}
