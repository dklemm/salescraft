package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// SignInMethods is how people sign in to a workspace (GET /v1/auth/methods), read before anyone is signed
// in: the sign-in page shows the password form, or only "Sign in with <name>" (docs/SPEC.md §4.5).
type SignInMethods struct {
	Mode string `json:"mode" enum:"password,oidc" doc:"password: email and password; oidc: only with the workspace's provider"`
	// OIDC is the workspace's provider, when it has one (absent, not null: huma describes no null object).
	OIDC *SignInProviderName `json:"oidc,omitempty" doc:"The workspace's OpenID Connect provider; absent when it has none"`
}

// SignInProviderName is what the sign-in page shows of the workspace's provider.
type SignInProviderName struct {
	DisplayName string `json:"displayName" doc:"The name on the button: Sign in with <displayName>"`
}

// Methods is how people sign in to the workspace: its mode, and its provider's name if it has one.
func (s *Service) Methods(ctx context.Context, ws uuid.UUID) (SignInMethods, error) {
	var out SignInMethods
	err := s.cfg.Store.ReadTenant(ctx, ws, func(q *db.Queries, _ pgx.Tx) error {
		row, err := q.GetSignInMethods(ctx, ws)
		if errors.Is(err, pgx.ErrNoRows) {
			return workspace.ErrWorkspaceNotFound
		}
		if err != nil {
			return fmt.Errorf("read the sign-in methods: %w", err)
		}
		out.Mode = row.SignInMode
		if row.OidcDisplayName != nil {
			out.OIDC = &SignInProviderName{DisplayName: *row.OidcDisplayName}
		}
		return nil
	})
	if errors.Is(err, workspace.ErrWorkspaceNotFound) {
		return SignInMethods{}, workspace.ErrWorkspaceNotFound
	}
	if err != nil {
		return SignInMethods{}, fmt.Errorf("auth: %w", err)
	}
	return out, nil
}

// Origin is where the workspace with this slug is served (Origins.Origin): the origin of its links and
// of the redirect URI its OpenID Connect provider sends people back to.
func (s *Service) Origin(slug string) string { return s.cfg.Origins.Origin(slug) }
