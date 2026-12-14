package command

// Permission is what a command requires of its actor: one row of the table in docs/SPEC.md §2.
type Permission string

// The permissions, one per row of docs/SPEC.md §2.
const (
	// PermBilling: billing, delete the workspace.
	PermBilling Permission = "billing"
	// PermMembers: users, memberships, roles, line access.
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
)

// permissions is every permission a command may require.
var permissions = map[Permission]bool{
	PermBilling: true, PermMembers: true, PermAgents: true, PermSettings: true, PermOutreachRules: true,
	PermData: true, PermOutreachOverride: true, PermReview: true, PermAccount: true, PermOperator: true,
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
var agentPermissions = map[Permission]bool{PermData: true}

// known reports whether p is one of the permissions above.
func (p Permission) known() bool { return permissions[p] }

// Allowed reports whether the actor's role (and, for agents, the denylist) grants the permission.
// crmd itself (ActorSystem) runs operator commands and holds every permission.
func Allowed(a *Actor, p Permission) bool {
	switch a.Kind {
	case ActorSystem:
		return p.known()
	case ActorAgent:
		return agentPermissions[p] && rolePermissions[a.Role][p]
	case ActorUser:
		return rolePermissions[a.Role][p]
	default:
		return false
	}
}
