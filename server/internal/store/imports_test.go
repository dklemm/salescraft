package store_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// The constraints of migration 20 that only the database enforces (docs/SPEC.md R-3.9.7): a leads
// import has a line; an import holds its file exactly while it is uploaded and its result exactly once
// it is done; and the app role changes what a run, a discard and the expiry change (the file, the
// status, the result), never what was uploaded, and deletes no import.
func TestImportConstraints(t *testing.T) {
	s, _ := newStore(t)
	ws := newWorkspace(t, s)
	line, imp := newID(t), newID(t)
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if err := execIn(t, s, ws, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustExec("INSERT INTO business_lines (workspace_id, id, name, colour, default_currency) VALUES ($1, $2, 'Line', 'teal', 'EUR')", ws, line)
	const insert = "INSERT INTO imports (workspace_id, id, kind, business_line_id, file_name, content, content_sha256, size_bytes, encoding, delimiter, header, row_count, created_by_kind, expires_at) " +
		"VALUES ($1, $2, $3, $4, $5, $6, $7, 5, 'utf-8', ',', '{email}', 1, 'system', $8)"
	sum := make([]byte, 32)
	content := []byte("email")
	later := time.Now().Add(time.Hour)
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "leads", nil, "a.csv", content, sum, later), "23514", "a leads import without a line")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "deals", &line, "a.csv", content, sum, later), "23514", "a kind that is none")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "people", nil, " a.csv", content, sum, later), "23514", "a file name with surrounding spaces")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "people", nil, "a.csv", nil, sum, later), "23514", "an upload without its file")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "people", nil, "a.csv", content, sum[:16], later), "23514", "a hash that is no SHA-256")
	wantCode(t, execIn(t, s, ws, insert, ws, uuid.New(), "people", nil, "a.csv", content, sum, later), "23514", "a version 4 id")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "people", nil, strings.Repeat("a", 256), content, sum, later), "23514", "a file name of 256 characters")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "people", nil, "a.csv", []byte{}, sum, later), "23514", "an empty file")
	wantCode(t, execIn(t, s, ws, insert, ws, newID(t), "people", nil, "a.csv", make([]byte, 5242881), sum, later), "23514", "a file over 5 MiB")
	mustExec(insert, ws, newID(t), "people", nil, strings.Repeat("a", 255), content, sum, later)

	// The columns the insert above fixes, one at a time: each bound and list of migration 20.
	const custom = "INSERT INTO imports (workspace_id, id, kind, file_name, content, content_sha256, size_bytes, encoding, delimiter, header, row_count, status, result, created_by_kind, expires_at) " +
		"VALUES ($1, $2, 'people', 'a.csv', $3, $4, $5, $6, $7, $8, $9, $10, $11, 'system', $12)"
	type row struct {
		content  []byte
		size     int
		encoding string
		delim    string
		header   []string
		rows     int
		status   string
		result   *string
	}
	ok := func() row {
		return row{content: content, size: 5, encoding: "utf-8", delim: ",", header: []string{"email"}, rows: 1, status: "uploaded"}
	}
	ins := func(r row) error {
		return execIn(t, s, ws, custom, ws, newID(t), r.content, sum, r.size, r.encoding, r.delim, r.header, r.rows, r.status, r.result, later)
	}
	strp := func(v string) *string { return &v }
	cols := make([]string, 201)
	for i := range cols {
		cols[i] = "c"
	}
	refused := []struct {
		name string
		edit func(*row)
	}{
		{"a size of 0", func(r *row) { r.size = 0 }},
		{"a size over 5 MiB", func(r *row) { r.size = 5242881 }},
		{"an encoding that is none", func(r *row) { r.encoding = "latin-1" }},
		{"a delimiter that is none", func(r *row) { r.delim = "|" }},
		{"an empty header", func(r *row) { r.header = []string{} }},
		{"a header of 201 columns", func(r *row) { r.header = cols }},
		{"a negative row count", func(r *row) { r.rows = -1 }},
		{"a row count over 10000", func(r *row) { r.rows = 10001 }},
		{"an upload with a result", func(r *row) { r.result = strp("{}") }},
		{"done with its file", func(r *row) { r.status, r.result = "done", strp("{}") }},
		{"a result that is no object", func(r *row) { r.status, r.content, r.result = "done", nil, strp("[]") }},
	}
	for _, c := range refused {
		r := ok()
		c.edit(&r)
		wantCode(t, ins(r), "23514", c.name)
	}
	accepted := []struct {
		name string
		edit func(*row)
	}{
		{"a tab delimiter", func(r *row) { r.delim = "\t" }},
		{"a semicolon delimiter", func(r *row) { r.delim = ";" }},
		{"the largest size", func(r *row) { r.size = 5242880 }},
		{"200 columns", func(r *row) { r.header = cols[:200] }},
		{"no rows", func(r *row) { r.rows = 0 }},
		{"10000 rows", func(r *row) { r.rows = 10000 }},
		{"windows-1252", func(r *row) { r.encoding = "windows-1252" }},
		{"utf-16", func(r *row) { r.encoding = "utf-16" }},
	}
	for _, c := range accepted {
		r := ok()
		c.edit(&r)
		if err := ins(r); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
	}
	mustExec(insert, ws, imp, "leads", &line, "leads.csv", content, sum, later)

	wantCode(t, execIn(t, s, ws, "UPDATE imports SET status = 'done', content = NULL WHERE id = $1", imp), "23514", "done without a result")
	wantCode(t, execIn(t, s, ws, "UPDATE imports SET status = 'discarded' WHERE id = $1", imp), "23514", "discarded with its file")
	mustExec("UPDATE imports SET status = 'done', content = NULL, result = '{}', version = 2, updated_at = now() WHERE id = $1", imp)
	for _, sql := range []string{
		"UPDATE imports SET header = '{name}' WHERE id = $1",
		"UPDATE imports SET business_line_id = NULL WHERE id = $1",
		"UPDATE imports SET file_name = 'b.csv' WHERE id = $1",
		"UPDATE imports SET expires_at = now() WHERE id = $1",
	} {
		wantCode(t, execIn(t, s, ws, sql, imp), insufficientPrivilege, sql)
	}
	wantCode(t, execIn(t, s, ws, "DELETE FROM imports WHERE id = $1", imp), insufficientPrivilege, "deleting an import")
}
