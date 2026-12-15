// Package capture is the capture API (docs/SPEC.md §3.9): the capture tokens another app's backend (a
// signup form, Zapier, a script) authenticates with, and the one command it runs, capture.submit, which
// matches or creates the person and the organisation, gives them a relationship with the line whose
// contact basis capture never weakens (MergeBasis), and opens a lead in the line's inbox (or, when the
// token allows it, a deal), all in one transaction with one event.
//
// A token is shown once, when created; the database keeps its SHA-256 and its last 4 characters only
// (R-3.9.1). A request presents it as `Authorization: Bearer crmc_…` on the workspace's host; the
// Authenticator finds it in the request's workspace and answers the integration actor it runs as: its
// id the token's, its one line the token's, its scope capture.submit alone. People and agents may run
// capture.submit too: it is a convenience over the lead and person commands.
package capture

import (
	"github.com/chaordic-io/crm/server/internal/command"
)

// SubmitCommand is the command a capture token may run, and nothing else.
const SubmitCommand = "capture.submit"

// The expected outcomes of this package's commands (docs/SPEC.md §5.3).
var (
	// ErrTokenNotFound: no such capture token in this workspace.
	ErrTokenNotFound = command.NotFound("capture_token_not_found", "no such capture token in this workspace")
	// ErrDealsNotAllowed: the token that runs the capture was not created with allowDeals.
	ErrDealsNotAllowed = command.ErrForbidden.WithDetail("this capture token may create leads only: create a token that allows deals")
	// ErrAgentConsent: an agent's capture names consent, which only the person's own form or a person
	// records (docs/SPEC.md R-3.9.4: agents set no basis but cold).
	ErrAgentConsent = command.ErrForbidden.WithDetail("agents cannot record consent")
	// ErrPipelineOtherLine: the pipeline named is of another business line than the capture's.
	ErrPipelineOtherLine = command.Invalid("capture_pipeline_other_line", "the pipeline is of another business line than the capture's")
)

// Commands are this package's commands.
func Commands() []command.Command {
	return []command.Command{CreateToken, RevokeToken, RenameToken, Submit}
}
