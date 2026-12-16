package app

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/csvimport"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/store"
)

// ImportInput is the input of the import's detail.
type ImportInput struct {
	ID uuid.UUID `path:"id" doc:"The import's id"`
}

// ImportsOutput is the answer of GET /v1/imports.
type ImportsOutput struct {
	Imports []csvimport.Import `json:"imports" nullable:"false"`
}

// ImportPreviewInput is the input of the import's dry run: import.run's choices as query parameters.
type ImportPreviewInput struct {
	ID                 uuid.UUID            `path:"id" doc:"The import's id"`
	Mapping            string               `query:"mapping" required:"true" minLength:"2" maxLength:"20000" doc:"The column mapping as JSON, as import.run takes it: an array of a target per column of the header"`
	ContactBasis       contact.Basis        `query:"contactBasis" enum:"cold,inbound,consent,existing_customer,referral" doc:"As import.run's; absent: cold"`
	Duplicates         csvimport.Duplicates `query:"duplicates" enum:"fill_empty,skip,overwrite" doc:"As import.run's; absent: fill_empty"`
	RelationshipStatus contact.Status       `query:"relationshipStatus" enum:"prospect,active,customer,former,partner,do_not_contact" doc:"As import.run's; absent: prospect"`
	Tags               []string             `query:"tag" maxItems:"50" doc:"As import.run's tags, the parameter repeated for each"`
}

// importQueries are the imports' queries (docs/SPEC.md R-3.9.10).
func importQueries(st *store.Store) []httpapi.Query {
	imports := csvimport.NewReader(st)
	notFound := map[string]string{"404": "import_not_found: no such import (an import of a business line you may not work in included)."}
	return []httpapi.Query{
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "imports.list", Path: "imports", Tag: "import", Permission: command.PermData, Summary: "List the latest imports",
			Description: "The workspace's 20 newest imports, newest first: those of no business line and those of the lines you may work in.",
		}, func(ctx context.Context, actor *command.Actor, _ httpapi.NoInput) (ImportsOutput, error) {
			list, err := imports.List(ctx, actor, time.Now())
			return ImportsOutput{Imports: list}, err //nolint:wrapcheck // wrapped by the reader
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "imports.get", Path: "imports/{id}", Tag: "import", Permission: command.PermData, Summary: "Read an import",
			Description: "The import, the column mapping its header suggests and, while it has its file, its first 5 rows.",
			Errors:      notFound,
		}, func(ctx context.Context, actor *command.Actor, in ImportInput) (csvimport.ImportDetail, error) {
			return imports.Get(ctx, actor, in.ID, time.Now())
		}),
		httpapi.DefineQuery(&httpapi.QueryInfo{
			ID: "imports.preview", Path: "imports/{id}/preview", Tag: "import", Permission: command.PermData,
			Summary: "Preview an import (the dry run)",
			Description: "What import.run with these choices would do now: the counts, and what each of the first 200 rows would do (create, update, " +
				"unchanged, skip or error, with the errors' columns and codes). Nothing is stored; the run applies exactly this.",
			Conflict: "The import's file is gone: it ran (import_done), was discarded (import_discarded) or expired (import_expired).",
			Errors: map[string]string{
				"404": "import_not_found: no such import (an import of a business line you may not work in included).",
				"422": "invalid_input at query.mapping: not a JSON array of strings; import_mapping_invalid: a mapping the import cannot run with.",
			},
		}, func(ctx context.Context, actor *command.Actor, in ImportPreviewInput) (csvimport.ImportPreview, error) {
			m, ok := mappingOf(in.Mapping)
			if !ok {
				return csvimport.ImportPreview{}, httpapi.InvalidParam("query.mapping", "a JSON array of a target per column, as import.run takes it")
			}
			run := csvimport.RunImportInput{
				ImportID: in.ID, Mapping: m, ContactBasis: in.ContactBasis, Duplicates: in.Duplicates,
				RelationshipStatus: in.RelationshipStatus, Tags: in.Tags,
			}
			p, err := imports.Preview(ctx, actor, &run, time.Now())
			if invalid, ok := errors.AsType[*command.Error](err); ok && invalid.Kind == command.KindInvalid && invalid.Code == command.CodeInvalidInput {
				return csvimport.ImportPreview{}, httpapi.InvalidParam("query", invalid.Detail)
			}
			return p, err //nolint:wrapcheck // wrapped by the reader
		}),
	}
}

// mappingOf reads the preview's mapping: a JSON array of strings, as import.run takes it; a null item,
// which json.Unmarshal would read as "" (leave the column out), is not one (docs/SPEC.md R-3.9.11).
func mappingOf(raw string) (csvimport.Mapping, bool) {
	var items []*string
	if json.Unmarshal([]byte(raw), &items) != nil || items == nil {
		return nil, false
	}
	m := make(csvimport.Mapping, len(items))
	for i, t := range items {
		if t == nil {
			return nil, false
		}
		m[i] = *t
	}
	return m, true
}

// The outcomes crm_import_rows_total counts: what each row of a run did (docs/SPEC.md R-3.9.11).
var importOutcomes = []string{"create", "update", "unchanged", "skip", "error"}

// importsMetered is a Runner that counts the rows of the runs of import.run by outcome.
type importsMetered struct {
	httpapi.Runner
	rows metric.Int64Counter
}

// meterImports counts the rows of the runs of import.run through run in crm_import_rows_total{outcome};
// nil mp is no meter. A refused or failed run, and a replay, imported no row and counts none.
func meterImports(run httpapi.Runner, mp metric.MeterProvider) httpapi.Runner {
	if mp == nil {
		mp = metricnoop.NewMeterProvider()
	}
	meter := mp.Meter("github.com/chaordic-io/crm/server/internal/csvimport")
	// The instrument's name is a constant: creating it cannot fail, and a no-op one is kept if it did.
	rows, _ := meter.Int64Counter("crm_import_rows_total", metric.WithDescription("Rows of the CSV imports run, by outcome (create, update, unchanged, skip, error)"))
	return &importsMetered{Runner: run, rows: rows}
}

// Run runs the command, counting the rows when it is a run of import.run that ran.
func (m *importsMetered) Run(ctx context.Context, actor *command.Actor, name string, input any, opts command.Options) (command.Result, error) {
	res, err := m.Runner.Run(ctx, actor, name, input, opts)
	if name != csvimport.RunCommand || err != nil || res.Replayed {
		return res, err //nolint:wrapcheck // the layer's answer, as it is
	}
	out, ok := res.Output.(csvimport.Import)
	if !ok || out.Result == nil {
		return res, nil
	}
	c := out.Result.Counts
	for i, n := range []int{c.Create, c.Update, c.Unchanged, c.Skip, c.Error} {
		if n > 0 {
			m.rows.Add(ctx, int64(n), metric.WithAttributes(attribute.String("outcome", importOutcomes[i])))
		}
	}
	return res, nil
}
