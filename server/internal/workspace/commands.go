package workspace

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// RenameInput is the input of workspace.rename.
type RenameInput struct {
	Name string `json:"name" minLength:"1" maxLength:"100" doc:"The new name; surrounding spaces are dropped."`
}

// Validate refuses a blank or overlong name.
func (in RenameInput) Validate() error { return checkName("the name", in.Name) }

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
	if err = tx.CheckExpectedVersion(w.Version); err != nil {
		return Workspace{}, nil, fmt.Errorf("workspace %s: %w", w.ID, err)
	}
	w, err = tx.Q.RenameWorkspace(ctx, db.RenameWorkspaceParams{ID: w.ID, Name: strings.TrimSpace(in.Name)})
	if err != nil {
		return Workspace{}, nil, fmt.Errorf("rename the workspace: %w", err)
	}
	return workspaceFrom(&w), []command.EntityRef{{Type: "workspace", ID: w.ID}}, nil
}
