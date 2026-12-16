package oauth

import "github.com/chaordic-io/crm/server/internal/command"

// The expected outcomes of this package's commands and queries (docs/SPEC.md §5.3).
var (
	// ErrRequestNotFound: no authorisation request of this workspace has this id, or it expired or
	// was decided already.
	ErrRequestNotFound = command.NotFound("oauth_request_not_found", "this connection request is not valid any more: it expired or was answered; start connecting again from the app")
	// ErrGrantNotFound: no such connected client in this workspace.
	ErrGrantNotFound = command.NotFound("oauth_grant_not_found", "no such connected client in this workspace")
	// errGrantInvalid: a code or refresh token that cannot be exchanged (unknown, used, expired, of a
	// revoked grant or a deactivated agent, or not matching the request): the token endpoint's
	// invalid_grant.
	errGrantInvalid = command.Invalid("invalid_grant", "the code or refresh token is not valid")
)
