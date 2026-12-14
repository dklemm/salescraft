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
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Limits of names, in characters.
const (
	MaxWorkspaceName    = 100
	MaxBusinessLineName = 100
	MaxUserName         = 200
)

// The expected outcomes of this package's commands, beyond the command layer's own (docs/SPEC.md §5.3).
var (
	ErrWorkspaceNotFound    = command.NotFound("workspace_not_found", "the workspace does not exist")
	ErrMembershipNotFound   = command.NotFound("membership_not_found", "no such membership in this workspace")
	ErrBusinessLineNotFound = command.NotFound("business_line_not_found", "no such business line in this workspace")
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

// BusinessLine is a business line as the API shows it.
type BusinessLine struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
}

func businessLineFrom(l *db.BusinessLine) BusinessLine {
	return BusinessLine{ID: l.ID, Name: l.Name, Version: l.Version, CreatedAt: l.CreatedAt}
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

// checkName refuses a name that is blank or longer than maxLen characters.
func checkName(what, name string, maxLen int) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return command.Invalid(command.CodeInvalidInput, what+" is blank")
	}
	if utf8.RuneCountInString(name) > maxLen {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%s is longer than %d characters", what, maxLen))
	}
	return nil
}

// uniqueViolation reports whether err is Postgres refusing a duplicate in the named constraint or index.
func uniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}

// checkVersion refuses the command when the caller sent the version it read and the record has
// changed since (docs/SPEC.md §3.12).
func checkVersion(tx command.Tx, current int64) error {
	if expected, ok := tx.ExpectedVersion(); ok && expected != current {
		return command.ErrConflict
	}
	return nil
}

// Commands are this package's commands that adapters expose (REST, and later MCP). The operator
// command that creates a workspace is not among them (CreateCommand).
func Commands() []command.Command {
	return []command.Command{Rename, CreateBusinessLine, ChangeRole, ChangeAccess, Change, RemoveMembership}
}
