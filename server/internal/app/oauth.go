package app

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/agent"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/oauth"
	"github.com/chaordic-io/crm/server/internal/store"
)

// OAuthGrantsOutput is the answer of GET /v1/agents/{id}/oauth-grants.
type OAuthGrantsOutput struct {
	Grants []oauth.ClientGrant `json:"grants" nullable:"false"`
}

// OAuthRequestInput is the input of GET /v1/oauth/requests/{id}.
type OAuthRequestInput struct {
	ID uuid.UUID `path:"id" doc:"The connection request's id, from the consent page's address (#request=…)"`
}

// oauthQueries are the OAuth queries (docs/SPEC.md R-3.13.14): owners and admins only.
func oauthQueries(st *store.Store) []httpapi.Query {
	reader := oauth.NewReader(st, nil)
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "oauth_requests.get", Path: "oauth/requests/{id}", Tag: "oauth", Permission: command.PermAgents,
			Summary: "Show a connection request",
			Description: "What the consent page shows of an MCP client's request to connect: the client's name (as the client gave it, never verified), how it made itself known, " +
				"where the browser goes back to and the scopes it asks for. Owners and admins only.",
			Errors: map[string]string{"404": "oauth_request_not_found: no such request, or it expired (10 minutes) or was answered."},
		}, func(ctx context.Context, actor *command.Actor, in OAuthRequestInput) (oauth.ConnectRequest, error) {
			return reader.Request(ctx, actor, in.ID)
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "oauth_grants.list", Path: "agents/{id}/oauth-grants", Tag: "oauth_grant", Permission: command.PermAgents,
			Summary:     "List an agent's connected clients",
			Description: "The MCP clients connected to the agent over OAuth, disconnected ones too, newest first, each with its scopes and when it was last used. Owners and admins only.",
			Errors:      map[string]string{"404": "agent_not_found: no such agent in this workspace."},
		}, func(ctx context.Context, actor *command.Actor, in IDInput) (OAuthGrantsOutput, error) {
			g, err := reader.Grants(ctx, actor, in.ID)
			return OAuthGrantsOutput{Grants: g}, err //nolint:wrapcheck // wrapped by the reader
		}),
	}
}

// origins is where the workspaces are served, from the configuration links are built from.
func (a *App) origins() auth.Origins {
	return auth.Origins(a.cfg.LinkOrigin())
}

// origin is the origin of the workspace a request's host names: its OAuth issuer (docs/SPEC.md
// R-3.13.12). Requests reach it only once ResolveWorkspace found the workspace, so the host names one.
func (a *App) origin(r *http.Request) string {
	o := a.origins()
	slug, _ := o.Slug(r.Host)
	return o.Origin(slug)
}

// newOAuth is the OAuth authorisation server of the workspaces (docs/SPEC.md R-3.13.12 to R-3.13.16).
func (a *App) newOAuth(o *options) *oauth.Server {
	return oauth.New(&oauth.Config{
		Store: o.store, Origin: a.origin, Fetcher: o.fetcher, Logger: a.log, TracerProvider: a.tel.TracerProvider, Now: o.now,
	})
}

// WithClientFetcher is the fetcher of Client ID Metadata Documents (nil, or without it: one that
// reaches public addresses only); tests serve documents on the loopback address.
func WithClientFetcher(f *oauth.Fetcher) Option {
	return func(o *options) { o.fetcher = f }
}

// agentTokens is the one bearer kind of agents' credentials, their API tokens (crm_at_…) and their OAuth
// access tokens (crm_oa_…), with the scope a request needs: one bucket per agent at the rate, whichever
// of its credentials it uses (docs/SPEC.md R-3.13.6). An access token verifies only at the workspace's
// /mcp and the requests it makes (oauth.AtResource).
func agentTokens(o *options, need agent.Scope, rate httpapi.Rate) httpapi.Bearer {
	tokens := agent.NewAuthenticator(o.store, o.now)
	access := oauth.NewAuthenticator(o.store, o.now)
	return httpapi.Bearer{
		Prefix: agentCredentialPrefix,
		Verify: func(ctx context.Context, ws uuid.UUID, token string) (command.Actor, error) {
			switch {
			case strings.HasPrefix(token, agent.TokenPrefix):
				return tokens.Verify(ctx, ws, token, need)
			case strings.HasPrefix(token, oauth.AccessTokenPrefix):
				return access.Verify(ctx, ws, token, need)
			}
			return command.Actor{}, command.ErrUnauthenticated
		},
		Rate: rate,
	}
}

// agentCredentialPrefix is what agents' API tokens and OAuth access tokens start with; capture tokens
// (crmc_) do not.
const agentCredentialPrefix = "crm_"
