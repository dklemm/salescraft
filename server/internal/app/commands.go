package app

import (
	"github.com/go-chi/chi/v5"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Commands is every command the server offers. REST (and later MCP) expose exactly these, and
// api/openapi.yaml is generated from them (`make gen`). Each feature adds its commands here. The
// invite commands run with authSvc, which may be nil where only the definitions are needed.
func Commands(authSvc *auth.Service) *command.Registry {
	return command.MustRegistry(append(workspace.Commands(), auth.Commands(authSvc)...)...)
}

// MountCommands exposes every command of the runner under /v1 (POST /v1/commands/<name>), for actors
// that authn authenticates.
func (a *App) MountCommands(run httpapi.Runner, authn httpapi.Authenticator) {
	httpapi.Mount(a.router, run, authn, a.log)
}

// MountAPI exposes the API under /v1: every request is for the workspace its host names; commands
// run for the session cookie's user (with the CSRF token for writes), and sign-in is under /v1/auth.
func (a *App) MountAPI(run httpapi.Runner, svc *auth.Service) {
	a.router.Group(func(r chi.Router) {
		r.Use(httpapi.ResolveWorkspace(svc.ResolveWorkspace, a.log))
		httpapi.Mount(r, run, httpapi.SessionAuthenticator(svc), a.log)
		httpapi.MountAuth(r, svc, a.log)
	})
}
