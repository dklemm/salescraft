package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The sign-in modes of a workspace (workspaces.sign_in_mode, docs/SPEC.md R-4.5.18).
const (
	// ModePassword: email and password.
	ModePassword = "password"
	// ModeOIDC: only with the workspace's OpenID Connect provider; passwords are refused.
	ModeOIDC = "oidc"
)

// ErrPasswordSignInDisabled is the refusal of a password where the workspace signs in with its
// provider: a password is neither checked nor set there (docs/SPEC.md R-4.5.32). The user's password stays: they may use it in another
// workspace.
var ErrPasswordSignInDisabled = &command.Error{
	Kind: command.KindForbidden, Code: "password_signin_disabled",
	Detail: "this workspace signs in with its provider, not with passwords",
}

// ErrPasswordMode is the refusal of the provider where the workspace signs in with passwords: a
// sign-in, or an invite accepted, with it (docs/SPEC.md R-4.5.24, R-4.5.27).
var ErrPasswordMode = &command.Error{Kind: command.KindForbidden, Code: "password_mode", Detail: "the workspace signs in with passwords"}

// passwordsAllowed refuses passwords in a workspace in oidc mode, read before anything is hashed or
// sent. The commands check again in their transaction (passwordsAllowedTx).
func (s *Service) passwordsAllowed(ctx context.Context, ws uuid.UUID) error {
	var mode string
	err := s.cfg.Store.ReadTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		w, err := q.GetWorkspace(ctx, ws)
		mode = w.SignInMode
		return err //nolint:wrapcheck // wrapped below
	})
	if err != nil {
		return fmt.Errorf("auth: read the sign-in mode: %w", err)
	}
	if mode == ModeOIDC {
		return ErrPasswordSignInDisabled
	}
	return nil
}

// passwordsAllowedTx is passwordsAllowed in a command's transaction, the workspace share-locked: a
// switch to oidc either waits for the command and then ends the session it made, or the command waits
// for the switch and is refused. It comes first in a handler, before any other lock.
func passwordsAllowedTx(ctx context.Context, q *db.Queries, ws uuid.UUID) error {
	mode, err := q.ShareWorkspaceSignInMode(ctx, ws)
	if err != nil {
		return fmt.Errorf("read the sign-in mode: %w", err)
	}
	if mode == ModeOIDC {
		return ErrPasswordSignInDisabled
	}
	return nil
}

// acceptModeTx is the mode check of invite.accept, first in its transaction as passwordsAllowedTx:
// with a password (method password) only in password mode, with the provider (method oidc) only in
// oidc mode.
func acceptModeTx(ctx context.Context, q *db.Queries, ws uuid.UUID, method string) error {
	if method != MethodOIDC {
		return passwordsAllowedTx(ctx, q, ws)
	}
	mode, err := q.ShareWorkspaceSignInMode(ctx, ws)
	if err != nil {
		return fmt.Errorf("read the sign-in mode: %w", err)
	}
	if mode != ModeOIDC {
		return ErrPasswordMode
	}
	return nil
}
