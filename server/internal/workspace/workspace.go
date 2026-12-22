// Package workspace holds workspaces, their business lines and their members (docs/SPEC.md §2, §3.1):
// the commands that change them, the queries that read them, and the operator command that creates a
// workspace with its first owner (`crmd admin create-workspace`).
//
// The rules it keeps:
//   - owners and admins always have every business line (all_lines, enforced by the database too);
//   - a workspace always keeps at least one owner;
//   - only owners give or take the owner role (and remove an owner);
//   - "all lines" is a flag on the membership, so it covers lines created later.
//
// What a role may do at all is the permission table in the command package (command.Allowed), which
// the command layer checks before any handler here runs.
package workspace

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Limits of names, in characters.
const (
	MaxWorkspaceName = 100
	// MaxBusinessLineName is pipeline.MaxName: a line's first pipeline is named after the line
	// (R-3.2.2), so a line name always fits a pipeline name.
	MaxBusinessLineName = pipeline.MaxName
	MaxUserName         = 200
)

// The expected outcomes of this package's commands, beyond the command layer's own (docs/SPEC.md §5.3).
var (
	ErrWorkspaceNotFound  = command.NotFound("workspace_not_found", "the workspace does not exist")
	ErrMembershipNotFound = command.NotFound("membership_not_found", "no such membership in this workspace")
	// ErrBusinessLineNotFound and ErrBusinessLineArchived are declared once, in package pipeline, which
	// locks lines for the catalogue's commands (this package imports it, not the other way round).
	ErrBusinessLineNotFound = pipeline.ErrBusinessLineNotFound
	ErrBusinessLineArchived = pipeline.ErrBusinessLineArchived
	// ErrBusinessLineNameTaken: another business line of the workspace has this name (in any case).
	ErrBusinessLineNameTaken = &command.Error{Kind: command.KindConflict, Code: "business_line_name_taken", Detail: "another business line has this name"}
	// ErrSlugTaken: another workspace has this slug.
	ErrSlugTaken = &command.Error{Kind: command.KindConflict, Code: "workspace_slug_taken", Detail: "another workspace has this slug"}
	// ErrLastOwner: the command would leave the workspace without an owner.
	ErrLastOwner = &command.Error{Kind: command.KindConflict, Code: "last_owner", Detail: "a workspace keeps at least one owner: make someone else owner first"}
	// ErrOwnerRoleForbidden: only owners give or take the owner role, or remove an owner.
	ErrOwnerRoleForbidden = command.ErrForbidden.WithDetail("only an owner can give or take the owner role, or remove an owner")
	// ErrAccessFixedForRole: owners and admins always have every business line.
	ErrAccessFixedForRole = command.Invalid("access_fixed_for_role", "owners and admins always have all business lines; make them a member first")
)

// Workspace is a workspace as the API shows it.
type Workspace struct {
	ID            uuid.UUID `json:"id"`
	Slug          string    `json:"slug"`
	Name          string    `json:"name"`
	DefaultLocale string    `json:"defaultLocale"`
	Version       int64     `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
}

func workspaceFrom(w *db.Workspace) Workspace {
	return Workspace{ID: w.ID, Slug: w.Slug, Name: w.Name, DefaultLocale: w.DefaultLocale, Version: w.Version, CreatedAt: w.CreatedAt}
}

// Access is a membership's access per business line: all lines (including lines created later), or
// the chosen set in BusinessLines.
type Access struct {
	AllLines      bool        `json:"allLines"`
	BusinessLines []uuid.UUID `json:"businessLines" nullable:"false"`
}

// lineAccess is the command layer's form of the access.
func (a Access) lineAccess() command.LineAccess {
	if a.AllLines {
		return command.AllLines()
	}
	return command.OnlyLines(slices.Clone(a.BusinessLines)...)
}

// Membership is a membership as the API shows it: the user, the role and the access.
type Membership struct {
	ID        uuid.UUID    `json:"id"`
	UserID    uuid.UUID    `json:"userId"`
	Role      command.Role `json:"role" enum:"owner,admin,member"`
	Access    Access       `json:"access"`
	Version   int64        `json:"version"`
	CreatedAt time.Time    `json:"createdAt"`
}

func membershipFrom(m *db.Membership, lines []uuid.UUID) Membership {
	if lines == nil || m.AllLines {
		lines = []uuid.UUID{}
	}
	return Membership{
		ID: m.ID, UserID: m.UserID, Role: command.Role(m.Role),
		Access: Access{AllLines: m.AllLines, BusinessLines: lines}, Version: m.Version, CreatedAt: m.CreatedAt,
	}
}

// checkName refuses a workspace name that is blank or longer than MaxWorkspaceName characters.
func checkName(what, name string) error {
	if err := command.CheckName(what, name, MaxWorkspaceName); err != nil {
		return fmt.Errorf("check %s: %w", what, err)
	}
	return nil
}

// checkLineName refuses a business line name that is blank or longer than MaxBusinessLineName
// characters.
func checkLineName(what, name string) error {
	if err := command.CheckName(what, name, MaxBusinessLineName); err != nil {
		return fmt.Errorf("check %s: %w", what, err)
	}
	return nil
}

// Commands are this package's commands that adapters expose (REST, and later MCP). The operator
// command that creates a workspace is not among them (CreateCommand).
func Commands() []command.Command {
	return []command.Command{
		Rename, CreateBusinessLine, UpdateBusinessLine, ArchiveBusinessLine, RestoreBusinessLine,
		ChangeRole, ChangeAccess, Change, RemoveMembership, Unblock,
	}
}
