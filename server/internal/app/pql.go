package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/pql"
	"github.com/chaordic-io/crm/server/internal/store"
)

// PQLRulesInput is the input of the list of a product's PQL rules.
type PQLRulesInput struct {
	ID      uuid.UUID `path:"id" doc:"The product's id"`
	Deleted bool      `query:"deleted" doc:"true: deleted ones too"`
}

// PQLRulesOutput is the answer of GET /v1/products/{id}/pql-rules.
type PQLRulesOutput struct {
	PQLRules []pql.PQLRule `json:"pqlRules" nullable:"false"`
}

// PQLPreviewInput is the input of the PQL match preview.
type PQLPreviewInput struct {
	ID         uuid.UUID `path:"id" doc:"The product's id"`
	Conditions string    `query:"conditions" required:"true" minLength:"2" maxLength:"8192" doc:"The rule's conditions as JSON, as pql_rule.create takes them: an array of 1 to 10 conditions"` // the number is pql.MaxConditions (TestPQLPreviewSaysHowManyConditions)
}

// pqlQueries are the PQL rules' queries (docs/SPEC.md R-3.10.10).
func pqlQueries(st *store.Store) []httpapi.Query {
	rules := pql.NewReader(st)
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "pql_rules.list", Path: "products/{id}/pql-rules", Tag: "pql_rule", Summary: "List a product's PQL rules",
			Description: "The product's PQL rules, oldest first; deleted ones only with deleted=true. Everyone who may work in the product's business line may read them.",
			Errors: map[string]string{
				"404": "product_not_found: no such product (a product of a business line you may not work in included).",
			},
		}, func(ctx context.Context, actor *command.Actor, in PQLRulesInput) (PQLRulesOutput, error) {
			r, err := rules.Rules(ctx, actor, in.ID, in.Deleted)
			return PQLRulesOutput{PQLRules: r}, err //nolint:wrapcheck // wrapped by the reader
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "pql_rules.preview", Path: "products/{id}/pql-rules/preview", Tag: "pql_rule", Permission: command.PermSettings,
			Summary: "Preview the leads PQL conditions match",
			Description: "How many of the product's new and qualified leads a rule with these conditions would match now, before it is saved. " +
				"Nothing is stored. Owners and admins only.",
			Errors: map[string]string{
				"404": "product_not_found: no such product.",
				"422": "invalid_input at query.conditions: not a JSON array of valid conditions.",
			},
		}, func(ctx context.Context, actor *command.Actor, in PQLPreviewInput) (pql.PQLPreview, error) {
			conds, err := previewConditions(in.Conditions)
			if err != nil {
				return pql.PQLPreview{}, err
			}
			p, err := rules.Preview(ctx, actor, in.ID, conds, time.Now())
			if invalid, ok := errors.AsType[*command.Error](err); ok && invalid.Kind == command.KindInvalid {
				return pql.PQLPreview{}, httpapi.InvalidParam("query.conditions", invalid.Detail)
			}
			return p, err //nolint:wrapcheck // wrapped by the reader
		}),
	}
}

// conditionsSchema is the schema of pql_rule.create's conditions, which the preview's are checked
// against as create's body is: the same type, so the same keys (exactly), bounds and patterns.
var conditionsRegistry, conditionsSchema = func() (huma.Registry, *huma.Schema) {
	reg := huma.NewMapRegistry("#/components/schemas/", huma.DefaultSchemaNamer)
	return reg, reg.Schema(reflect.TypeFor[[]pql.PQLCondition](), true, "")
}()

// previewConditions reads the preview's conditions as pql_rule.create reads its body: JSON, valid
// against the conditions' schema, then decoded; else 422 invalid_input at query.conditions.
func previewConditions(raw string) ([]pql.PQLCondition, error) {
	const loc = "query.conditions"
	refused := httpapi.InvalidParam(loc, "a JSON array of conditions, each {kind, type, ...} as pql_rule.create takes them")
	var parsed any
	if json.Unmarshal([]byte(raw), &parsed) != nil {
		return nil, refused //nolint:wrapcheck // the problem the query answers, as it is
	}
	res := &huma.ValidateResult{}
	huma.Validate(conditionsRegistry, conditionsSchema, huma.NewPathBuffer([]byte(loc), len(loc)), huma.ModeWriteToServer, parsed, res)
	if len(res.Errors) > 0 {
		return nil, httpapi.InvalidParam(loc, res.Errors[0].Error()) //nolint:wrapcheck // the problem the query answers, as it is
	}
	var conds []pql.PQLCondition
	if json.Unmarshal([]byte(raw), &conds) != nil {
		return nil, refused //nolint:wrapcheck // the problem the query answers, as it is
	}
	return conds, nil
}

// withPQLMetrics puts the PQL evaluations' metrics in each request's context, so the evaluations of
// the commands and queries it runs are timed (pql.Metrics).
func withPQLMetrics(m *pql.Metrics) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(w, r.WithContext(pql.WithMetrics(r.Context(), m)))
		})
	}
}
