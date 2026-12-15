package command

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

// A dated run is a run of crmd itself on a layer that dates them (WithDatedClock): crmd admin seed-demo runs
// ordinary commands as actor system with the clock set back, so the records, events and audit trail
// it writes look lived in. Handlers set their timestamps with the database's now() (the transaction's
// start), so after the handler the layer moves every timestamp the transaction wrote that equals
// now() to the run's time, in the tenant tables whose columns the app role may update; the output's
// copies of them follow, and the event is written at the run's time (InsertEvent's occurred_at).
// Append-only tables, which the app role may not update, are dated as their rows are written: the
// handler passes Tx.DatedAt to the insert (deal_stage_changes.changed_at).

// datedColumns are the timestamp columns a dated run moves, read from the catalogue once per layer.
type datedColumns struct {
	mu     sync.Mutex
	tables []datedTable
	loaded bool
}

// datedTable is a tenant table and its timestamp columns the app role may update.
type datedTable struct {
	name    string
	columns []string
}

// datedColumnsQuery lists the timestamptz columns of the tenant tables (row-level security forced, a
// workspace_id column) of the current schema that the current role may update, not generated.
const datedColumnsQuery = `
SELECT c.relname::text, a.attname::text
FROM pg_class c
JOIN pg_namespace n ON n.oid = c.relnamespace
JOIN pg_attribute a ON a.attrelid = c.oid
WHERE n.nspname = current_schema() AND c.relkind = 'r' AND c.relrowsecurity AND c.relforcerowsecurity
  AND a.attnum > 0 AND NOT a.attisdropped AND a.attgenerated = '' AND a.atttypid = 'timestamptz'::regtype
  AND has_column_privilege(c.oid, a.attnum, 'UPDATE')
  AND EXISTS (SELECT 1 FROM pg_attribute w WHERE w.attrelid = c.oid AND w.attname = 'workspace_id' AND NOT w.attisdropped)
ORDER BY c.relname, a.attnum`

// load returns the columns, reading them in the transaction the first time.
func (d *datedColumns) load(ctx context.Context, tx pgx.Tx) ([]datedTable, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.loaded {
		return d.tables, nil
	}
	rows, err := tx.Query(ctx, datedColumnsQuery)
	if err != nil {
		return nil, fmt.Errorf("read the timestamp columns: %w", err)
	}
	type column struct{ Table, Column string }
	cols, err := pgx.CollectRows(rows, pgx.RowToStructByPos[column])
	if err != nil {
		return nil, fmt.Errorf("read the timestamp columns: %w", err)
	}
	var tables []datedTable
	for _, c := range cols {
		if n := len(tables); n > 0 && tables[n-1].name == c.Table {
			tables[n-1].columns = append(tables[n-1].columns, c.Column)
			continue
		}
		tables = append(tables, datedTable{name: c.Table, columns: []string{c.Column}})
	}
	d.tables, d.loaded = tables, true
	return tables, nil
}

// redateStatement moves the table's timestamps that equal now() in the rows this transaction wrote
// (xmin) to $1.
func (t *datedTable) redateStatement() string {
	sets := make([]string, len(t.columns))
	wheres := make([]string, len(t.columns))
	for i, c := range t.columns {
		col := pgx.Identifier{c}.Sanitize()
		sets[i] = fmt.Sprintf("%s = CASE WHEN %s = now() THEN $1 ELSE %s END", col, col, col)
		wheres[i] = col + " = now()"
	}
	return fmt.Sprintf("UPDATE %s SET %s WHERE xmin = pg_current_xact_id()::xid AND (%s)",
		pgx.Identifier{t.name}.Sanitize(), strings.Join(sets, ", "), strings.Join(wheres, " OR "))
}

// date dates what the handler of a dated run wrote at the run's time (tx.now): the rows, then the
// output's copies of their timestamps.
func (l *Layer) date(ctx context.Context, tx Tx, cmd Command, out any) (any, error) {
	tables, err := l.dated.load(ctx, tx.SQL)
	if err != nil {
		return nil, err
	}
	batch := &pgx.Batch{}
	var start time.Time
	batch.Queue("SELECT now()").QueryRow(func(row pgx.Row) error { return row.Scan(&start) })
	for i := range tables {
		batch.Queue(tables[i].redateStatement(), tx.now)
	}
	if err := tx.SQL.SendBatch(ctx, batch).Close(); err != nil {
		return nil, fmt.Errorf("date the run's rows: %w", err)
	}
	return redateOutput(cmd, out, start, tx.now)
}

// redateOutput is out with every time in it that is the transaction's start replaced by at, through
// its JSON form (which an output keeps anyway: a replay under an idempotency key decodes it). out
// itself when it holds none.
func redateOutput(cmd Command, out any, start, at time.Time) (any, error) {
	doc, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("encode the output: %w", err)
	}
	redated, changed, err := redateJSON(doc, start, at)
	if err != nil || !changed {
		return out, err
	}
	v := reflect.New(cmd.OutputType())
	if err := json.Unmarshal(redated, v.Interface()); err != nil {
		return nil, fmt.Errorf("decode the dated output: %w", err)
	}
	return v.Elem().Interface(), nil
}

// redateJSON replaces every string of the JSON document that is a time (RFC 3339) equal to from with
// to, written in the same offset, and reports whether it replaced any. Numbers are kept as written.
func redateJSON(doc []byte, from, to time.Time) (out []byte, changed bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	dec.UseNumber()
	var v any
	if err = dec.Decode(&v); err != nil {
		return nil, false, fmt.Errorf("decode the output: %w", err)
	}
	v = redateValue(v, from, to, &changed)
	if !changed {
		return doc, false, nil
	}
	out, err = json.Marshal(v)
	if err != nil {
		return nil, false, fmt.Errorf("encode the dated output: %w", err)
	}
	return out, true, nil
}

func redateValue(v any, from, to time.Time, changed *bool) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = redateValue(e, from, to, changed)
		}
	case []any:
		for i, e := range x {
			x[i] = redateValue(e, from, to, changed)
		}
	case string:
		if t, err := time.Parse(time.RFC3339Nano, x); err == nil && t.Equal(from) {
			*changed = true
			return to.In(t.Location()).Format(time.RFC3339Nano)
		}
	}
	return v
}
