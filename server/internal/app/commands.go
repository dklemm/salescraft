package app

import (
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Commands is every command the server offers. REST (and later MCP) expose exactly these, and
// api/openapi.yaml is generated from them (`make gen`). Each feature adds its commands here.
func Commands() *command.Registry {
	return command.MustRegistry(workspace.Commands()...)
}

// MountCommands exposes every command of the runner under /v1 (POST /v1/commands/<name>), for actors
// that auth authenticates.
func (a *App) MountCommands(run httpapi.Runner, auth httpapi.Authenticator) {
	httpapi.Mount(a.router, run, auth, a.log)
}
