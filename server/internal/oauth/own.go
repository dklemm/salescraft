package oauth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The commands only this package runs, on a layer of its own that no adapter exposes (as sign-in's
// are the auth service's): registering a client and storing an authorisation request, as crmd itself
// (the caller is not authenticated yet), and exchanging a code for tokens and revoking them, as the
// grant's agent (permission agent_auth).

// RegisterInput is the input of oauth_client.register.
type RegisterInput struct {
	ClientName   string
	RedirectURIs []string
}

// Registered is a client that registered dynamically.
type Registered struct {
	ClientID     uuid.UUID `json:"clientId"`
	ClientName   string    `json:"clientName"`
	RedirectURIs []string  `json:"redirectUris"`
	CreatedAt    time.Time `json:"createdAt"`
}

// RequestInput is the input of oauth_request.create: a request that passed its checks.
type RequestInput struct {
	ClientID      string
	ClientKind    ClientKind
	ClientName    string
	RedirectURI   string
	Scopes        []string
	State         string
	CodeChallenge string
	Resource      string
}

// EventArguments leaves out the client's state, which is its own.
func (in RequestInput) EventArguments() any { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	in.State = ""
	return in
}

// IssueInput is the input of oauth.token_issue: the token request of the authorization_code grant.
type IssueInput struct {
	Code         string
	CodeVerifier string
	RedirectURI  string
	ClientID     string
	Resource     string
}

// EventArguments keeps the client and where it asked for: never the code or its verifier. A value
// that is not plain text (a NUL, invalid UTF-8) is recorded empty: the reuse of a code is answered
// before the values are compared, and its revocation must not fail on what the client sent.
func (in IssueInput) EventArguments() any { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	text := func(s string) string {
		if plainText(s) {
			return s
		}
		return ""
	}
	return struct {
		ClientID    string `json:"clientId"`
		RedirectURI string `json:"redirectUri"`
		Resource    string `json:"resource"`
	}{text(in.ClientID), text(in.RedirectURI), text(in.Resource)}
}

// Issued is the answer of oauth.token_issue: the tokens, or Revoked when the code had been used
// already, which revoked the grant.
type Issued struct {
	GrantID      uuid.UUID `json:"grantId"`
	Scopes       []string  `json:"scopes"`
	Revoked      bool      `json:"revoked,omitempty"`
	AccessToken  string    `json:"accessToken,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	ExpiresIn    int       `json:"expiresIn,omitempty"`
}

// EventResult drops the tokens.
func (o Issued) EventResult() any { //nolint:gocritic // hugeParam: the command layer finds this method on the output value
	o.AccessToken, o.RefreshToken = "", ""
	return o
}

// RevokeInput is the input of oauth.token_revoke: the grant of a token the client revoked (RFC 7009),
// or (Reused) of a refresh token presented again after it was rotated, which someone else may hold.
type RevokeInput struct {
	GrantID uuid.UUID
	Reused  bool `json:"reused,omitempty"`
}

func ownCommands(now func() time.Time) []command.Command {
	return []command.Command{
		command.Define(command.Info{Name: "oauth_client.register", Permission: command.PermOperator, Summary: "Register a client (RFC 7591)"},
			func(ctx context.Context, tx command.Tx, actor *command.Actor, in RegisterInput) (Registered, []command.EntityRef, error) {
				t := now()
				if err := tx.Q.DeleteUnusedOAuthClients(ctx, db.DeleteUnusedOAuthClientsParams{WorkspaceID: actor.Workspace, Before: t.Add(-UnusedClientLifetime)}); err != nil {
					return Registered{}, nil, fmt.Errorf("oauth: clear unused clients: %w", err)
				}
				c, err := tx.Q.CreateOAuthClient(ctx, db.CreateOAuthClientParams{
					WorkspaceID: actor.Workspace, ID: uuid.Must(uuid.NewV7()), ClientName: in.ClientName, RedirectUris: in.RedirectURIs,
				})
				if err != nil {
					return Registered{}, nil, fmt.Errorf("oauth: store the client: %w", err)
				}
				out := Registered{ClientID: c.ID, ClientName: c.ClientName, RedirectURIs: c.RedirectUris, CreatedAt: c.CreatedAt}
				return out, []command.EntityRef{{Type: "oauth_client", ID: c.ID}}, nil
			}),
		command.Define(command.Info{Name: "oauth_request.create", Permission: command.PermOperator, Summary: "Store an authorisation request"},
			func(ctx context.Context, tx command.Tx, actor *command.Actor, in RequestInput) (ConnectRequest, []command.EntityRef, error) {
				t := now()
				if err := tx.Q.DeleteStaleOAuthRequests(ctx, db.DeleteStaleOAuthRequestsParams{WorkspaceID: actor.Workspace, Before: t}); err != nil {
					return ConnectRequest{}, nil, fmt.Errorf("oauth: clear stale requests: %w", err)
				}
				var state *string
				if in.State != "" {
					state = &in.State
				}
				r, err := tx.Q.CreateOAuthRequest(ctx, db.CreateOAuthRequestParams{
					WorkspaceID: actor.Workspace, ID: uuid.Must(uuid.NewV7()), ClientID: in.ClientID, ClientKind: string(in.ClientKind),
					ClientName: in.ClientName, RedirectUri: in.RedirectURI, Scopes: in.Scopes, State: state, CodeChallenge: in.CodeChallenge,
					Resource: in.Resource, CreatedAt: t, ExpiresAt: t.Add(RequestLifetime),
				})
				if err != nil {
					return ConnectRequest{}, nil, fmt.Errorf("oauth: store the request: %w", err)
				}
				return requestFrom(&r), []command.EntityRef{{Type: "oauth_request", ID: r.ID}}, nil
			}),
		command.Define(command.Info{Name: "oauth.token_issue", Permission: command.PermAgentAuth, Summary: "Exchange an authorisation code for tokens"},
			func(ctx context.Context, tx command.Tx, actor *command.Actor, in IssueInput) (Issued, []command.EntityRef, error) {
				return issue(ctx, tx.Q, actor, &in, now())
			}),
		command.Define(command.Info{Name: "oauth.token_revoke", Permission: command.PermAgentAuth, Summary: "Revoke a grant's tokens (RFC 7009)"},
			func(ctx context.Context, tx command.Tx, actor *command.Actor, in RevokeInput) (ClientGrant, []command.EntityRef, error) {
				g, err := revokeGrant(ctx, tx.Q, actor.Workspace, in.GrantID, now())
				if err != nil {
					return ClientGrant{}, nil, err
				}
				if g.AgentID != actor.ID {
					return ClientGrant{}, nil, fmt.Errorf("oauth: agent %s revoked a grant of agent %s", actor.ID, g.AgentID)
				}
				return grantFrom(&g), []command.EntityRef{grantRef(g.ID), agentRef(g.AgentID)}, nil
			}),
	}
}

// issue exchanges the code for tokens: the code of this workspace, unused, unexpired, for this client,
// redirect URI (when the request names one) and resource (likewise), of a live grant of the actor's
// active agent, with the verifier of its PKCE challenge. A code used before revokes its grant (Revoked).
func issue(ctx context.Context, q *db.Queries, actor *command.Actor, in *IssueInput, now time.Time) (Issued, []command.EntityRef, error) {
	hash, ok := ParseSecret(CodePrefix, in.Code)
	if !ok {
		return Issued{}, nil, errGrantInvalid
	}
	code, err := q.LockOAuthCodeByHash(ctx, db.LockOAuthCodeByHashParams{WorkspaceID: actor.Workspace, CodeHash: hash})
	if errors.Is(err, pgx.ErrNoRows) {
		return Issued{}, nil, errGrantInvalid
	}
	if err != nil {
		return Issued{}, nil, fmt.Errorf("oauth: read the code: %w", err)
	}
	g, err := q.LockOAuthGrant(ctx, db.LockOAuthGrantParams{WorkspaceID: actor.Workspace, ID: code.GrantID})
	if err != nil {
		return Issued{}, nil, fmt.Errorf("oauth: read the grant: %w", err)
	}
	refs := []command.EntityRef{grantRef(g.ID), agentRef(g.AgentID)}
	if g.AgentID != actor.ID {
		return Issued{}, nil, fmt.Errorf("oauth: agent %s exchanged a code of agent %s", actor.ID, g.AgentID)
	}
	if code.UsedAt != nil {
		// A code used twice: someone else may hold it. Everything issued for it stops working.
		if rerr := q.RevokeOAuthGrant(ctx, db.RevokeOAuthGrantParams{WorkspaceID: actor.Workspace, ID: g.ID, Now: now}); rerr != nil {
			return Issued{}, nil, fmt.Errorf("oauth: revoke the grant: %w", rerr)
		}
		return Issued{GrantID: g.ID, Scopes: g.Scopes, Revoked: true}, refs, nil
	}
	switch {
	case !now.Before(code.ExpiresAt), g.RevokedAt != nil, g.ClientID != in.ClientID,
		in.RedirectURI != "" && in.RedirectURI != code.RedirectUri,
		in.Resource != "" && !sameResource(in.Resource, code.Resource),
		!VerifyPKCE(in.CodeVerifier, code.CodeChallenge):
		return Issued{}, nil, errGrantInvalid
	}
	live, err := agentActive(ctx, q, actor.Workspace, g.AgentID)
	if err != nil {
		return Issued{}, nil, err
	}
	if !live {
		return Issued{}, nil, errGrantInvalid
	}
	if err = q.UseOAuthCode(ctx, db.UseOAuthCodeParams{WorkspaceID: actor.Workspace, ID: code.ID, Now: now}); err != nil {
		return Issued{}, nil, fmt.Errorf("oauth: use the code: %w", err)
	}
	access, refresh, err := issueTokens(ctx, q, actor.Workspace, g.ID, code.Resource, g.Scopes, g.Scopes, now)
	if err != nil {
		return Issued{}, nil, err
	}
	if err := q.TouchOAuthGrant(ctx, db.TouchOAuthGrantParams{WorkspaceID: actor.Workspace, ID: g.ID, Now: now, StaleBefore: now.Add(-touchInterval)}); err != nil {
		return Issued{}, nil, fmt.Errorf("oauth: record the grant's use: %w", err)
	}
	return Issued{
		GrantID: g.ID, Scopes: g.Scopes, AccessToken: access, RefreshToken: refresh, ExpiresIn: int(AccessTokenLifetime.Seconds()),
	}, refs, nil
}

// agentActive reports whether the workspace's agent is active.
func agentActive(ctx context.Context, q *db.Queries, ws, id uuid.UUID) (bool, error) {
	a, err := q.GetAgent(ctx, db.GetAgentParams{WorkspaceID: ws, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("oauth: read the agent: %w", err)
	}
	return agent.Status(a.Status) == agent.StatusActive, nil
}

// issueTokens stores a new access token (with the scopes accessScopes, the grant's or fewer) and
// refresh token (with the grant's, refreshScopes) of the grant for the resource and answers them. It
// first deletes the grant's codes and tokens that expired, so a grant in use keeps a handful of rows.
// The grant is locked (LockOAuthGrant) by the caller.
func issueTokens(ctx context.Context, q *db.Queries, ws, grant uuid.UUID, resource string, accessScopes, refreshScopes []string, now time.Time) (access, refresh string, _ error) {
	if err := q.DeleteExpiredOAuthTokens(ctx, db.DeleteExpiredOAuthTokensParams{WorkspaceID: ws, GrantID: grant, Before: now}); err != nil {
		return "", "", fmt.Errorf("oauth: clear expired tokens: %w", err)
	}
	if err := q.DeleteExpiredOAuthCodes(ctx, db.DeleteExpiredOAuthCodesParams{WorkspaceID: ws, GrantID: grant, Before: now}); err != nil {
		return "", "", fmt.Errorf("oauth: clear expired codes: %w", err)
	}
	access, accessHash := newSecret(AccessTokenPrefix)
	refresh, refreshHash := newSecret(RefreshTokenPrefix)
	for _, t := range []struct {
		kind     string
		hash     []byte
		scopes   []string
		lifetime time.Duration
	}{{"access", accessHash, accessScopes, AccessTokenLifetime}, {"refresh", refreshHash, refreshScopes, RefreshTokenLifetime}} {
		if err := q.CreateOAuthToken(ctx, db.CreateOAuthTokenParams{
			WorkspaceID: ws, ID: uuid.Must(uuid.NewV7()), GrantID: grant, Kind: t.kind, TokenHash: t.hash, Resource: resource,
			Scopes: t.scopes, CreatedAt: now, ExpiresAt: now.Add(t.lifetime),
		}); err != nil {
			return "", "", fmt.Errorf("oauth: store the %s token: %w", t.kind, err)
		}
	}
	return access, refresh, nil
}

// sameResource reports whether a resource a client named is the one stored: the same URL, a trailing
// slash aside.
func sameResource(given, stored string) bool {
	return strings.TrimSuffix(given, "/") == strings.TrimSuffix(stored, "/")
}
