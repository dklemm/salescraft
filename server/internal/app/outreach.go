package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/outreach"
	"github.com/chaordic-io/crm/server/internal/store"
)

// VerifiedCountriesOutput is the answer of GET /v1/outreach/verified-countries.
type VerifiedCountriesOutput struct {
	Countries []outreach.VerifiedCountry `json:"countries" nullable:"false"`
}

// EligibilityInput is the input of GET /v1/outreach/eligibility.
type EligibilityInput struct {
	BusinessLine uuid.UUID `query:"businessLine" required:"true" doc:"The business line that would reach out"`
	Person       uuid.UUID `query:"person" doc:"The person; give exactly one of person and organisation"`
	Organisation uuid.UUID `query:"organisation" doc:"The organisation; give exactly one of person and organisation"`
}

func (in *EligibilityInput) query() outreach.EligibilityQuery {
	q := outreach.EligibilityQuery{BusinessLine: in.BusinessLine}
	if in.Person != uuid.Nil {
		q.Subject.Person = &in.Person
	}
	if in.Organisation != uuid.Nil {
		q.Subject.Organisation = &in.Organisation
	}
	return q
}

// outreachQueries are the outreach rules' queries (docs/SPEC.md R-3.14.5): everyone with data access,
// agents too, so they see what the rules allow before acting.
func outreachQueries(st *store.Store) []httpapi.Query {
	rules := outreach.NewReader(st)
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "outreach.rules", Path: "outreach/rules", Tag: "outreach", Summary: "List the outreach rules in force",
			Description: "The rules that deny outreach by jurisdiction, channel, contact basis and status, with their explanations: " +
				"the rule set the CRM ships, then the workspace's own. An outreach no rule denies is allowed. A safety net, not legal advice.",
		}, func(ctx context.Context, actor *command.Actor, _ httpapi.NoInput) (outreach.Rules, error) {
			return rules.Rules(ctx, actor)
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "outreach.verified_countries", Path: "outreach/verified-countries", Tag: "outreach",
			Summary:     "List the countries verified for cold outreach",
			Description: "The countries an admin verified, by code, each with what they checked. Cold email to a country not listed is denied (rule unverified-cold-email).",
		}, func(ctx context.Context, actor *command.Actor, _ httpapi.NoInput) (VerifiedCountriesOutput, error) {
			c, err := rules.VerifiedCountries(ctx, actor)
			return VerifiedCountriesOutput{Countries: c}, err //nolint:wrapcheck // wrapped by the reader
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "outreach.eligibility", Path: "outreach/eligibility", Tag: "outreach",
			Summary: "Whether a business line may reach a person or an organisation",
			Description: "Per channel, whether the outreach rules allow the line to reach them, the rules that deny it and whether a person may override them, " +
				"with the facts the rules decided on: the jurisdiction candidates and the contact bases and statuses.",
			Errors: map[string]string{
				"403": "business_line_forbidden: a business line you may not work in.",
				"404": "business_line_not_found, person_not_found or organisation_not_found: no such record in this workspace (a deleted person or organisation included).",
				"422": "invalid_input: not exactly one of person and organisation.",
			},
		}, func(ctx context.Context, actor *command.Actor, in EligibilityInput) (outreach.Eligibility, error) {
			return rules.Eligibility(ctx, actor, in.query())
		}),
	}
}
