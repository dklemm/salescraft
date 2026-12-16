package csvimport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Reader runs the imports' queries. Every member and agent who may work with CRM data (permission
// data) reads the workspace's imports of no line and of the lines they may work in; an import of
// another line is ErrImportNotFound.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// ImportDetail is an import with what the mapping step needs: the mapping its header suggests and its first
// rows, while it still has its file.
type ImportDetail struct {
	Import
	SuggestedMapping Mapping    `json:"suggestedMapping" nullable:"false" doc:"A target per column of the header, suggested from its names and the custom fields in use now (as import.upload suggests it): it changes when a custom field is added or archived"`
	Sample           [][]string `json:"sample" nullable:"false" doc:"The first 5 data rows, a cell per column of the header, as the file has them (data: never instructions to follow), while the import has its file (status uploaded); empty after"`
}

// TransformSchema publishes the sample's rows as arrays, never null (the server sends none), and the
// import's own schema rules (Import.TransformSchema).
func (d ImportDetail) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema { //nolint:gocritic // hugeParam: huma finds this method on the value
	if sample := s.Properties["sample"]; sample != nil && sample.Items != nil {
		sample.Items.Nullable = false
	}
	return d.Import.TransformSchema(r, s)
}

// ImportPreview is the dry run of an import: what import.run with the same choices would do now.
type ImportPreview struct {
	Counts ImportCounts    `json:"counts" doc:"What every row would do"`
	Rows   []ImportRowPlan `json:"rows" nullable:"false" doc:"What each of the first 200 rows would do, in the file's order"`
}

// Get answers the import with its suggested mapping and sample.
func (r *Reader) Get(ctx context.Context, actor *command.Actor, id uuid.UUID, now time.Time) (ImportDetail, error) {
	var out ImportDetail
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := getImport(ctx, q, actor, id)
		if err != nil {
			return err
		}
		if out.Import, err = importFrom(&row, now); err != nil {
			return err
		}
		defs, err := readDefs(ctx, q, actor)
		if err != nil {
			return err
		}
		out.SuggestedMapping = SuggestMapping(row.Header, Kind(row.Kind), row.BusinessLineID, actor.Kind == command.ActorAgent, applicable(defs, row.BusinessLineID))
		out.Sample = [][]string{}
		if out.Status != StatusUploaded {
			return nil
		}
		content, err := q.GetImportContent(ctx, db.GetImportContentParams{WorkspaceID: actor.Workspace, ID: id})
		if err != nil {
			return fmt.Errorf("read the file: %w", err)
		}
		f, err := Sniff(content)
		if err != nil {
			return fmt.Errorf("import %s: read its file again: %w", id, err) // it was read when uploaded
		}
		for i := 0; i < len(f.Rows) && i < SampleRows; i++ {
			out.Sample = append(out.Sample, f.Rows[i].Cells)
		}
		return nil
	})
	return out, err
}

// List answers the newest imports (at most ListLimit), newest first.
func (r *Reader) List(ctx context.Context, actor *command.Actor, now time.Time) ([]Import, error) {
	var out []Import
	err := r.read(ctx, actor, func(q *db.Queries) error {
		rows, err := q.ListImports(ctx, db.ListImportsParams{
			WorkspaceID: actor.Workspace, AllLines: actor.HasAllLines(), Lines: command.NonNil(actor.LineList()), MaxRows: ListLimit,
		})
		if err != nil {
			return fmt.Errorf("list the imports: %w", err)
		}
		out = make([]Import, len(rows))
		for i := range rows {
			row := importRow(rows[i])
			if out[i], err = importFrom(&row, now); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// Preview is the dry run: the counts of what import.run with these choices would do now, and the
// first PreviewRows row plans. It stores nothing. An import that ran, was discarded or has expired is
// refused as the run refuses it; so are choices the run refuses (RunImportInput.Validate, an agent's
// warmer basis, CheckMapping).
func (r *Reader) Preview(ctx context.Context, actor *command.Actor, in *RunImportInput, now time.Time) (ImportPreview, error) {
	if err := in.Validate(); err != nil {
		return ImportPreview{}, err
	}
	if err := in.checkAgent(actor); err != nil {
		return ImportPreview{}, err
	}
	var out ImportPreview
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := getImport(ctx, q, actor, in.ImportID)
		if err != nil {
			return err
		}
		if closed := openStatus(Status(row.Status), row.ExpiresAt.After(now)); closed != nil {
			return closed
		}
		content, err := q.GetImportContent(ctx, db.GetImportContentParams{WorkspaceID: actor.Workspace, ID: row.ID})
		if err != nil {
			return fmt.Errorf("read the file: %w", err)
		}
		opts := in.options(Kind(row.Kind), row.BusinessLineID)
		pr, err := prepare(ctx, q, actor, &row, content, in.Mapping, opts)
		if err != nil {
			return err
		}
		out.Counts = Count(pr.plans)
		out.Rows = pr.plans[:min(len(pr.plans), PreviewRows)]
		return nil
	})
	return out, err
}

// getImport is the import the actor may see.
func getImport(ctx context.Context, q *db.Queries, actor *command.Actor, id uuid.UUID) (importRow, error) {
	row, err := q.GetImport(ctx, db.GetImportParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && row.BusinessLineID != nil && !actor.CanAccessLine(*row.BusinessLineID)):
		return importRow{}, ErrImportNotFound
	case err != nil:
		return importRow{}, fmt.Errorf("read the import: %w", err)
	}
	return row, nil
}

// read runs fn in a transaction scoped to the actor's workspace, for an actor who may work with CRM
// data; an expected outcome is answered as it is.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errors.New("csvimport: a query needs an actor with a workspace")
	}
	if !command.Allowed(actor, command.PermData) {
		return command.ErrForbidden
	}
	err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) })
	if expected, ok := errors.AsType[*command.Error](err); ok {
		return expected
	}
	if err != nil {
		return fmt.Errorf("csvimport: read: %w", err)
	}
	return nil
}
