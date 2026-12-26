package oidc

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The expected outcomes of switching the sign-in mode (docs/SPEC.md R-4.5.31).
var (
	// ErrOwnerOnly: only an owner switches the mode.
	ErrOwnerOnly = command.ErrForbidden.WithDetail("only an owner switches the workspace's sign-in mode")
	// ErrModeNeedsProvider: a switch to oidc in a workspace without a provider.
	ErrModeNeedsProvider = &command.Error{
		Kind: command.KindConflict, Code: "oidc_not_configured",
		Detail: "the workspace has no sign-in provider: set one up first",
	}
	// ErrOwnerNotLinked: the owner switching to oidc has never signed in with the provider, so a wrong
	// setting could lock everyone out.
	ErrOwnerNotLinked = &command.Error{
		Kind: command.KindConflict, Code: "owner_not_linked",
		Detail: "sign in with the provider once first (Settings → Sign-in, Check), so a wrong setting cannot lock you out",
	}
)

// SetSignInModeInput is the input of workspace.set_sign_in_mode.
type SetSignInModeInput struct {
	Mode string `json:"mode" enum:"password,oidc" doc:"password: email and password; oidc: only with the workspace's provider"`
}

// Validate refuses a mode that is none.
func (in SetSignInModeInput) Validate() error {
	if in.Mode != ModePassword && in.Mode != ModeOIDC {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("mode %q is not password or oidc", in.Mode))
	}
	return nil
}

// SignInModeOutput is what workspace.set_sign_in_mode returns.
type SignInModeOutput struct {
	Mode string `json:"mode" enum:"password,oidc"`
	// Version is the workspace's, which its next change sends as If-Match.
	Version int64 `json:"version" doc:"The workspace's version after the switch: the If-Match of its next change"`
	// EndedSessions is how many password sessions the switch to oidc ended.
	EndedSessions int64 `json:"endedSessions" doc:"The password sessions a switch to oidc ended: everyone's but the owner's who switched"`
}

// SetSignInMode is workspace.set_sign_in_mode: owners only (permission members, then the role), or crmd
// itself for `crmd admin sign-in-mode` (SwitchMode).
var SetSignInMode = command.Define(command.Info{
	Name: "workspace.set_sign_in_mode", Permission: command.PermMembers,
	Summary: "Switch how the workspace signs in",
	Description: "Switches the workspace between passwords (mode password) and its OpenID Connect provider (mode oidc); owners only (403 forbidden). " +
		"To oidc: the workspace needs a provider (409 oidc_not_configured) and the owner an identity at it, from a test sign-in (purpose link) (409 owner_not_linked); " +
		"every password session of the workspace ends but the owner's, and from then on passwords are refused here (403 password_signin_disabled). " +
		"To password: always allowed; sessions made with the provider go on until they end. Switching to the mode the workspace has changes nothing. If-Match on the workspace's version.",
}, setSignInMode)

func setSignInMode(ctx context.Context, tx command.Tx, actor *command.Actor, in SetSignInModeInput) (SignInModeOutput, []command.EntityRef, error) {
	if actor.Kind != command.ActorSystem && actor.Role != command.RoleOwner {
		return SignInModeOutput{}, nil, ErrOwnerOnly
	}
	w, err := tx.Q.LockWorkspace(ctx, actor.Workspace)
	if err != nil {
		return SignInModeOutput{}, nil, fmt.Errorf("read the workspace: %w", err)
	}
	if err = tx.CheckExpectedVersion(w.Version); err != nil {
		return SignInModeOutput{}, nil, fmt.Errorf("workspace %s: %w", w.ID, err)
	}
	refs := []command.EntityRef{{Type: "workspace", ID: w.ID}}
	if w.SignInMode == in.Mode {
		return SignInModeOutput{Mode: w.SignInMode, Version: w.Version}, refs, nil
	}
	var ended int64
	if in.Mode == ModeOIDC {
		if rerr := readyForProvider(ctx, tx.Q, actor); rerr != nil {
			return SignInModeOutput{}, nil, rerr
		}
		// crmd itself (uuid.Nil) keeps no one's sessions.
		ended, err = tx.Q.DeleteWorkspacePasswordSessions(ctx, db.DeleteWorkspacePasswordSessionsParams{WorkspaceID: w.ID, KeepUserID: actor.ID})
		if err != nil {
			return SignInModeOutput{}, nil, fmt.Errorf("end the password sessions: %w", err)
		}
	}
	w, err = tx.Q.SetWorkspaceSignInMode(ctx, db.SetWorkspaceSignInModeParams{ID: w.ID, SignInMode: in.Mode})
	if err != nil {
		return SignInModeOutput{}, nil, fmt.Errorf("set the sign-in mode: %w", err)
	}
	return SignInModeOutput{Mode: w.SignInMode, Version: w.Version, EndedSessions: ended}, refs, nil
}

// readyForProvider refuses a switch to oidc without a provider, or by an owner who has no identity at
// its issuer. crmd itself needs none: the operator switches without signing in.
func readyForProvider(ctx context.Context, q *db.Queries, actor *command.Actor) error {
	p, err := q.GetOIDCProvider(ctx, actor.Workspace)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrModeNeedsProvider
	}
	if err != nil {
		return fmt.Errorf("read the provider: %w", err)
	}
	if actor.Kind == command.ActorSystem {
		return nil
	}
	_, err = q.GetUserIdentityAtIssuer(ctx, db.GetUserIdentityAtIssuerParams{UserID: actor.ID, Issuer: p.Issuer})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrOwnerNotLinked
	}
	if err != nil {
		return fmt.Errorf("read the owner's identity: %w", err)
	}
	return nil
}

// SwitchMode runs workspace.set_sign_in_mode as crmd itself (actor kind system) in the workspace:
// `crmd admin sign-in-mode`, the way back to passwords when the provider breaks. A switch to oidc still
// needs a provider, but no owner's identity.
func SwitchMode(ctx context.Context, st *store.Store, ws uuid.UUID, mode string, opts ...command.LayerOption) (SignInModeOutput, error) {
	layer := command.NewLayer(st, command.MustRegistry(SetSignInMode), opts...)
	res, err := layer.Run(ctx, &command.Actor{Kind: command.ActorSystem, Workspace: ws}, SetSignInMode.Info().Name, SetSignInModeInput{Mode: mode}, command.Options{})
	if err != nil {
		return SignInModeOutput{}, err //nolint:wrapcheck // the layer's errors carry the command's name already
	}
	out, ok := res.Output.(SignInModeOutput)
	if !ok {
		return SignInModeOutput{}, fmt.Errorf("oidc: %s: output is %T", SetSignInMode.Info().Name, res.Output)
	}
	return out, nil
}
