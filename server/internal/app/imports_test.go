package app

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/csvimport"
)

// A CSV import over REST: import.upload takes a file over 1 MiB (its own body limit), the queries
// list, show and preview it, the mapping as JSON in the query, refused at query.mapping when it is no
// list of targets; import.run counts its rows in crm_import_rows_total (docs/SPEC.md R-3.9.10, R-3.9.11).
func TestImportsOverREST(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	sc := newSessionClient(t, func(f *fixture) { f.app.tel.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)) })
	var b strings.Builder
	b.WriteString("Email,Name,Notes\n")
	for b.Len() < 1<<20 {
		b.WriteString("someone@example.com,Someone," + strings.Repeat("n", 200) + "\n")
	}
	b.WriteString("not-an-email,Nobody,\n")
	status, body := sc.post("import.upload", map[string]any{
		"kind": "people", "fileName": "people.csv", "content": base64.StdEncoding.EncodeToString([]byte(b.String())),
	})
	if status != http.StatusOK || body["status"] != "uploaded" {
		t.Fatalf("import.upload of %d bytes: %d %v", b.Len(), status, body)
	}
	id, _ := body["id"].(string)
	if m, _ := body["suggestedMapping"].([]any); len(m) != 3 || m[0] != "person.email" || m[1] != "person.name" || m[2] != "" {
		t.Errorf("suggested %v", body["suggestedMapping"])
	}

	if status, body = sc.query("/v1/imports"); status != http.StatusOK || len(listOf(body, "imports")) != 1 {
		t.Errorf("GET /v1/imports: %d %v", status, body)
	}
	if status, body = sc.query("/v1/imports/" + id); status != http.StatusOK || len(listOf(body, "sample")) != 5 {
		t.Errorf("GET /v1/imports/{id}: %d %v", status, body)
	}
	mapping := url.QueryEscape(`["person.email","person.name",""]`)
	status, body = sc.query("/v1/imports/" + id + "/preview?mapping=" + mapping + "&tag=expo&duplicates=skip")
	counts, _ := body["counts"].(map[string]any)
	if status != http.StatusOK || counts["create"] != float64(1) || counts["error"] != float64(1) {
		t.Fatalf("preview: %d %v", status, body)
	}
	for _, bad := range []string{`{"a":1}`, `["person.email",1]`, `[person.email]`, `["person.email",null]`} {
		status, body = sc.query("/v1/imports/" + id + "/preview?mapping=" + url.QueryEscape(bad))
		errs := listOf(body, "errors")
		var first map[string]any
		if len(errs) > 0 {
			first, _ = errs[0].(map[string]any)
		}
		if status != http.StatusUnprocessableEntity || first["location"] != "query.mapping" {
			t.Errorf("mapping %s: %d %v", bad, status, body)
		}
	}
	if status, body = sc.query("/v1/imports/" + id + "/preview?mapping=" + url.QueryEscape(`["person.title"]`)); status != http.StatusUnprocessableEntity || body["code"] != "import_mapping_invalid" {
		t.Errorf("a mapping without identity: %d %v", status, body)
	}
	// Choices the run's own rules refuse (more columns than a mapping has) are refused at the query.
	wide := url.QueryEscape(`["person.email"` + strings.Repeat(`,""`, csvimport.MaxColumns) + `]`)
	status, body = sc.query("/v1/imports/" + id + "/preview?mapping=" + wide)
	if errs := listOf(body, "errors"); status != http.StatusUnprocessableEntity || body["code"] != "invalid_input" || len(errs) != 1 {
		t.Errorf("a mapping of %d columns: %d %v", csvimport.MaxColumns+1, status, body)
	} else if first, _ := errs[0].(map[string]any); first["location"] != "query" {
		t.Errorf("a mapping of %d columns refused at %v", csvimport.MaxColumns+1, first["location"])
	}
	// The preview takes at most as many tags as the run, counted as sent.
	tags := strings.Repeat("&tag=t", 50) + "&tag=t"
	if status, body = sc.query("/v1/imports/" + id + "/preview?mapping=" + mapping + tags); status != http.StatusUnprocessableEntity {
		t.Errorf("51 tags: %d %v", status, body)
	}

	// The run, its replay and a run refused as done: the replay and the refusal count no rows.
	run := map[string]any{"importId": id, "mapping": []string{"person.email", "person.name", ""}, "duplicates": "skip"}
	status, body = sc.postKeyed("import.run", "run-once", run)
	if status != http.StatusOK || body["status"] != "done" {
		t.Fatalf("import.run: %d %v", status, body)
	}
	if status, body = sc.postKeyed("import.run", "run-once", run); status != http.StatusOK || body["status"] != "done" {
		t.Errorf("import.run replayed: %d %v", status, body)
	}
	if status, body = sc.post("import.run", run); status != http.StatusConflict || body["code"] != "import_done" {
		t.Errorf("import.run again: %d %v", status, body)
	}
	if status, body = sc.query("/v1/imports/" + id + "/preview?mapping=" + mapping); status != http.StatusConflict || body["code"] != "import_done" {
		t.Errorf("a preview of a done import: %d %v", status, body)
	}
	if got := importRows(t, reader); got["create"] != 1 || got["error"] != 1 || got["skip"] == 0 || got["update"] != 0 {
		t.Errorf("rows counted %v", got)
	}
}

// listOf is the body's list at key, nil when it has none.
func listOf(body map[string]any, key string) []any {
	l, _ := body[key].([]any)
	return l
}

// importRows is how many rows crm_import_rows_total counted, by outcome.
func importRows(t *testing.T, reader *sdkmetric.ManualReader) map[string]int64 {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	out := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if m.Name != "crm_import_rows_total" || !ok {
				continue
			}
			for _, p := range sum.DataPoints {
				v, _ := p.Attributes.Value("outcome")
				out[v.AsString()] += p.Value
			}
		}
	}
	return out
}

// mappingOf reads any JSON array of strings as the run reads it, and refuses one with a null item
// anywhere, or anything that is no array.
func TestMappingOf(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		items := rapid.SliceOf(rapid.String()).Draw(t, "items")
		raw, _ := json.Marshal(items) // a list of strings always marshals
		m, ok := mappingOf(string(raw))
		if !ok || !slices.Equal([]string(m), items) {
			t.Fatalf("%s read as %q, %v", raw, m, ok)
		}
		at := rapid.IntRange(0, len(items)).Draw(t, "null at")
		withNull := slices.Insert(slices.Clone(items), at, "\x00null")
		nulled, _ := json.Marshal(withNull)
		nulled = []byte(strings.Replace(string(nulled), `"\u0000null"`, "null", 1))
		if _, ok := mappingOf(string(nulled)); ok {
			t.Fatalf("%s taken", nulled)
		}
	})
	for _, bad := range []string{"null", `{"a":1}`, `"person.email"`, `[1]`, ``} {
		if _, ok := mappingOf(bad); ok {
			t.Errorf("%q taken", bad)
		}
	}
}
