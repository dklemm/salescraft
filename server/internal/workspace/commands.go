package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// RenameInput is the input of workspace.rename.
type RenameInput struct {
	Name string `json:"name" minLength:"1" maxLength:"100" doc:"The new name; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong name.
func (in RenameInput) Validate() error { return checkName("the name", in.Name, MaxWorkspaceName) }

// Rename renames the actor's workspace (settings permission: owners and admins).
var Rename = command.Define(command.Info{
	Name: "workspace.rename", Permission: command.PermSettings,
	Summary: "Rename the workspace",
}, rename)

func rename(ctx context.Context, tx command.Tx, actor *command.Actor, in RenameInput) (Workspace, []command.EntityRef, error) {
	w, err := tx.Q.LockWorkspace(ctx, actor.Workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, nil, ErrWorkspaceNotFound
	}
	if err != nil {
		return Workspace{}, nil, fmt.Errorf("read the workspace: %w", err)
	}
	err = checkVersion(tx, w.Version)
	if err != nil {
		return Workspace{}, nil, err
	}
	w, err = tx.Q.RenameWorkspace(ctx, db.RenameWorkspaceParams{ID: w.ID, Name: strings.TrimSpace(in.Name)})
	if err != nil {
		return Workspace{}, nil, fmt.Errorf("rename the workspace: %w", err)
	}
	return workspaceFrom(&w), []command.EntityRef{{Type: "workspace", ID: w.ID}}, nil
}

// CreateBusinessLineInput is the input of business_line.create.
type CreateBusinessLineInput struct {
	Name string `json:"name" minLength:"1" maxLength:"100" doc:"Unique in the workspace, whatever its case; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong name.
func (in CreateBusinessLineInput) Validate() error {
	return checkName("the name", in.Name, MaxBusinessLineName)
}

// CreateBusinessLine adds a business line (settings permission: owners and admins). Members with
// access to all lines see it at once; members with a chosen set do not until it is added to theirs.
var CreateBusinessLine = command.Define(command.Info{
	Name: "business_line.create", Permission: command.PermSettings,
	Summary: "Create a business line",
}, createBusinessLine)

func createBusinessLine(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateBusinessLineInput) (BusinessLine, []command.EntityRef, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return BusinessLine{}, nil, fmt.Errorf("business line id: %w", err)
	}
	l, err := tx.Q.CreateBusinessLine(ctx, db.CreateBusinessLineParams{WorkspaceID: actor.Workspace, ID: id, Name: strings.TrimSpace(in.Name)})
	if uniqueViolation(err, "business_lines_name") {
		return BusinessLine{}, nil, ErrBusinessLineNameTaken
	}
	if err != nil {
		return BusinessLine{}, nil, fmt.Errorf("create the business line: %w", err)
	}
	return businessLineFrom(&l), []command.EntityRef{{Type: "business_line", ID: l.ID}}, nil
}
