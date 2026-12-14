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

// CanAccessLine reports whether the actor may work in the business line. Owners, admins and crmd
// itself always have every line (docs/SPEC.md §2).
func (a *Actor) CanAccessLine(line uuid.UUID) bool {
	if a.Kind == ActorSystem || a.Role == RoleOwner || a.Role == RoleAdmin {
		return true
	}
	return a.Lines.Allows(line)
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
	switch a.Role {
	case RoleOwner, RoleAdmin, RoleMember:
	default:
		return fmt.Errorf("%w: unknown role %q", errInvalidActor, a.Role)
	}
	if a.ApprovedBy != nil && a.Kind != ActorAgent {
		return fmt.Errorf("%w: only agents run commands someone approved", errInvalidActor)
	}
	return nil
}
