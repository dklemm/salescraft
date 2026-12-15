package command

import (
	"errors"
	"fmt"
	"slices"

	"github.com/google/uuid"
)

// ActorKind is who runs a command: a person, an agent, or crmd itself (operator commands).
type ActorKind string

// The kinds of actor.
const (
	ActorUser   ActorKind = "user"
	ActorAgent  ActorKind = "agent"
	ActorSystem ActorKind = "system"
)

// Role is a membership's role in a workspace (docs/SPEC.md §2). Agents act with the member role.
type Role string

// The roles.
const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleMember Role = "member"
)

// Roles are every role, in order of rank. Adapters that list the roles (an enum in the API
// contract) are tested against this list.
var Roles = []Role{RoleOwner, RoleAdmin, RoleMember}

// Valid reports whether r is one of the roles of docs/SPEC.md §2.
func (r Role) Valid() bool {
	return slices.Contains(Roles, r)
}

// LineAccess is which business lines an actor may work in: all of them (including lines created
// later), or a chosen set.
type LineAccess struct {
	All   bool
	Lines []uuid.UUID
}

// AllLines is access to every business line, including ones created later.
func AllLines() LineAccess { return LineAccess{All: true} }

// OnlyLines is access to the given business lines only.
func OnlyLines(lines ...uuid.UUID) LineAccess { return LineAccess{Lines: lines} }

// Allows reports whether the access covers the line.
func (a LineAccess) Allows(line uuid.UUID) bool { return a.All || slices.Contains(a.Lines, line) }

// Actor is the authenticated principal a command runs as, within one workspace. Adapters build it
// when they authenticate a request; the command layer authorises it.
type Actor struct {
	Kind      ActorKind
	ID        uuid.UUID
	Workspace uuid.UUID
	// Role is the actor's role in Workspace; an agent's is RoleMember. System actors have none.
	Role  Role
	Lines LineAccess
	// ApprovedBy is the person who approved the agent's Proposal this command runs for (agents only).
	ApprovedBy *uuid.UUID
}

// HasAllLines reports whether the actor may work in every business line, including lines created
// later: owners, admins and crmd itself always (docs/SPEC.md §2), others when their access is all lines.
func (a *Actor) HasAllLines() bool {
	return a.Kind == ActorSystem || a.Role == RoleOwner || a.Role == RoleAdmin || a.Lines.All
}

// LineList is the lines the actor chose, as the queries' line filters take them: a copy, empty (never
// nil) for an actor with all lines, whom the queries let through by HasAllLines.
func (a *Actor) LineList() []uuid.UUID {
	if len(a.Lines.Lines) == 0 {
		return []uuid.UUID{}
	}
	return slices.Clone(a.Lines.Lines)
}

// CanAccessLine reports whether the actor may work in the business line.
func (a *Actor) CanAccessLine(line uuid.UUID) bool {
	return a.HasAllLines() || a.Lines.Allows(line)
}

// clone is a deep copy: what the copy's holder changes reaches neither the original nor the event.
func (a *Actor) clone() *Actor {
	c := *a
	c.Lines.Lines = slices.Clone(a.Lines.Lines)
	if a.ApprovedBy != nil {
		approver := *a.ApprovedBy
		c.ApprovedBy = &approver
	}
	return &c
}

// errInvalidActor is a bug in the adapter that built the actor, never a client error.
var errInvalidActor = errors.New("command: invalid actor")

func (a *Actor) validate() error {
	if a.Workspace == uuid.Nil {
		return fmt.Errorf("%w: no workspace", errInvalidActor)
	}
	switch a.Kind {
	case ActorSystem:
		if a.ApprovedBy != nil {
			return fmt.Errorf("%w: only agents run commands someone approved", errInvalidActor)
		}
		return nil
	case ActorUser, ActorAgent:
	default:
		return fmt.Errorf("%w: unknown kind %q", errInvalidActor, a.Kind)
	}
	if a.ID == uuid.Nil {
		return fmt.Errorf("%w: no id", errInvalidActor)
	}
	if !a.Role.Valid() {
		return fmt.Errorf("%w: unknown role %q", errInvalidActor, a.Role)
	}
	if a.ApprovedBy != nil && a.Kind != ActorAgent {
		return fmt.Errorf("%w: only agents run commands someone approved", errInvalidActor)
	}
	return nil
}
