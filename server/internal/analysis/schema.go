package analysis

import (
	"context"
	"fmt"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CatalogColumn is a column of a view the query tool reads.
type CatalogColumn struct {
	Name        string `json:"name"`
	Type        string `json:"type" doc:"Postgres's name of its type"`
	Description string `json:"description,omitempty"`
}

// CatalogView is a view the query tool reads, with its columns in order.
type CatalogView struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Columns     []CatalogColumn `json:"columns" nullable:"false"`
}

// ViewCatalog describes what the query tool reads: the views of the schema analytics, by name.
type ViewCatalog struct {
	Views []CatalogView `json:"views" nullable:"false"`
}

// Schema answers the views the query tool reads, from the database's catalog (so always the views
// as they are), for an actor with the data permission. It names views and columns, never data.
func (r *Reader) Schema(ctx context.Context, actor *command.Actor) (ViewCatalog, error) {
	var rows []db.AnalyticsSchemaColumnsRow
	err := r.read(ctx, actor, func(q *db.Queries) error {
		var err error
		rows, err = q.AnalyticsSchemaColumns(ctx)
		if err != nil {
			return fmt.Errorf("analysis: the views: %w", err)
		}
		return nil
	})
	if err != nil {
		return ViewCatalog{}, err
	}
	out := ViewCatalog{Views: []CatalogView{}}
	for _, row := range rows {
		if n := len(out.Views); n == 0 || out.Views[n-1].Name != row.ViewName {
			out.Views = append(out.Views, CatalogView{Name: row.ViewName, Description: row.ViewDescription, Columns: []CatalogColumn{}})
		}
		v := &out.Views[len(out.Views)-1]
		v.Columns = append(v.Columns, CatalogColumn{Name: row.ColumnName, Type: row.ColumnType, Description: row.ColumnDescription})
	}
	return out, nil
}
