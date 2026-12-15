package ingest_test

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// A signed batch: each event runs as ingest.record, as the key's integration actor (its id the key's,
// its one line the product's, its scope ingest.record alone), and the answer says what became of each,
// in the order sent (docs/SPEC.md R-3.10.4).
func TestSignedBatch(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)

	resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("e1", "e2")))
	if resp.status != http.StatusOK || resp.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d: %s", resp.status, resp.raw)
	}
	results := resultsOf(t, resp)
	if len(results) != 2 || results[0]["id"] != "e1" || results[1]["id"] != "e2" {
		t.Fatalf("results %v", results)
	}
	for _, r := range results {
		if r["status"] != ingest.StatusCreated || r["leadId"] != e.rec.lead.String() || r["personId"] != e.rec.person.String() || r["problem"] != nil {
			t.Errorf("result %v", r)
		}
	}
	calls := e.rec.recorded()
	if len(calls) != 2 {
		t.Fatalf("%d calls of ingest.record", len(calls))
	}
	a := calls[0].actor
	if a.Kind != command.ActorIntegration || a.ID != k.ID || a.Workspace != tn.ws || a.Role != "" ||
		!slices.Equal(a.Lines.Lines, []uuid.UUID{tn.line}) || a.Lines.All || !slices.Equal(a.Scope, []string{ingest.RecordCommand}) {
		t.Errorf("ran as %+v", a)
	}
	in := calls[1].in
	if in.ProductID != tn.product || in.BusinessLineID != tn.line || in.Event.ID != "e2" || in.Event.User.Email != "ada@example.com" ||
		!strings.Contains(string(in.Event.Properties), `"seats":3`) {
		t.Errorf("input %+v", in)
	}
	if row := e.keyRow(t, tn.ws, k.ID); row.LastUsedAt == nil {
		t.Error("the key's last use is not recorded")
	}
}

func resultsOf(t *testing.T, resp response) []map[string]any {
	t.Helper()
	raw, _ := resp.body["results"].([]any)
	out := make([]map[string]any, len(raw))
	for i, r := range raw {
		out[i], _ = r.(map[string]any)
	}
	return out
}

// One bad event does not fail the batch: an invalid one, one ingest.record refuses and a duplicate
// each get their result, the others are recorded.
func TestBatchResultsPerEvent(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	e.send(t, e.signed(tn, k.ID, k.Secret, batch("seen")))

	body := []byte(`{"events":[` + strings.Replace(validEvent, `"id":"evt_1"`, `"id":"bad","source":"web"`, 1) +
		`,{"id":5},` + string(batch("refuse"))[len(`{"events":[`):len(batch("refuse"))-2] +
		`,` + string(batch("seen"))[len(`{"events":[`):len(batch("seen"))-2] +
		`,` + string(batch("fresh"))[len(`{"events":[`):len(batch("fresh"))-2] + `]}`)
	resp := e.send(t, e.signed(tn, k.ID, k.Secret, body))
	if resp.status != http.StatusOK {
		t.Fatalf("status %d: %s", resp.status, resp.raw)
	}
	results := resultsOf(t, resp)
	want := []struct{ id, status, code string }{
		{"bad", ingest.StatusInvalid, command.CodeInvalidInput},
		{"", ingest.StatusInvalid, command.CodeInvalidInput},
		{"refuse", ingest.StatusInvalid, "lead_refused"},
		{"seen", ingest.StatusDuplicate, ""},
		{"fresh", ingest.StatusCreated, ""},
	}
	if len(results) != len(want) {
		t.Fatalf("results %v", results)
	}
	for i, w := range want {
		r := results[i]
		problem, _ := r["problem"].(map[string]any)
		code, _ := problem["code"].(string)
		if r["id"] != w.id || r["status"] != w.status || code != w.code {
			t.Errorf("result %d = %v, want %+v", i, r, w)
		}
		if w.status != ingest.StatusCreated && (r["leadId"] != nil || r["personId"] != nil) {
			t.Errorf("result %d names records: %v", i, r)
		}
	}
	if d, _ := results[0]["problem"].(map[string]any)["detail"].(string); !strings.Contains(d, "source") {
		t.Errorf("the invalid event's detail %q does not name the field", d)
	}
}

// Every refusal before the events are read: a key unknown here, revoked or of another workspace, a
// wrong or missing signature, a timestamp outside the window (docs/SPEC.md R-3.10.3). None says which
// part of the key failed, none is logged as an error, and none runs a command.
func TestRequestRefusals(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	revoked := e.newKey(t, tn)
	mustRun[ingest.SigningKey](t, e, tn.owner, "ingest_key.revoke", ingest.RevokeKeyInput{KeyID: revoked.ID})
	other := e.newTenant(t)
	otherKey := e.newKey(t, other)
	body := batch("e1")
	old := strconv.FormatInt(e.now.Add(-ingest.Window-time.Second).Unix(), 10)

	for name, tt := range map[string]struct {
		req    request
		status int
		code   string
	}{
		"unknown key":          {e.signed(tn, uuid.Must(uuid.NewV7()), k.Secret, body), 401, "ingest_signature_invalid"},
		"key id not a uuid":    {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.keyID = "key-1"; return r }(), 401, "ingest_signature_invalid"},
		"no key id":            {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.keyID = ""; return r }(), 401, "ingest_signature_invalid"},
		"revoked key":          {e.signed(tn, revoked.ID, revoked.Secret, body), 401, "ingest_signature_invalid"},
		"another tenant's key": {e.signed(tn, otherKey.ID, otherKey.Secret, body), 401, "ingest_signature_invalid"},
		"on the key's host but another key's secret": {e.signed(tn, k.ID, revoked.Secret, body), 401, "ingest_signature_invalid"},
		"no signature":       {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.signature = ""; return r }(), 401, "ingest_signature_invalid"},
		"no timestamp":       {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.timestamp = ""; return r }(), 401, "ingest_signature_invalid"},
		"body changed":       {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.body = batch("e2"); return r }(), 401, "ingest_signature_invalid"},
		"timestamp too old":  {request{host: tn.ws.String() + ".ingest.test", keyID: k.ID.String(), timestamp: old, signature: ingest.SignatureHeader(k.Secret, old, body), contentType: "application/json", body: body}, 401, "ingest_timestamp_out_of_window"},
		"no workspace":       {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.host = "nowhere.ingest.test"; return r }(), 404, "workspace_not_found"},
		"not json":           {func() request { r := e.signed(tn, k.ID, k.Secret, body); r.contentType = "text/plain"; return r }(), 415, "unsupported_media_type"},
		"malformed body":     {e.signed(tn, k.ID, k.Secret, []byte(`{"events":`)), 400, "malformed_json"},
		"no events":          {e.signed(tn, k.ID, k.Secret, []byte(`{"events":[]}`)), 422, command.CodeInvalidInput},
		"body over 1 MiB":    {e.signed(tn, k.ID, k.Secret, bytes.Repeat([]byte(" "), ingest.MaxBodyBytes+1)), 413, "body_too_large"},
		"other key's secret": {e.signed(other, otherKey.ID, k.Secret, body), 401, "ingest_signature_invalid"},
	} {
		resp := e.send(t, tt.req)
		if resp.status != tt.status || resp.code() != tt.code {
			t.Errorf("%s: %d %q, want %d %q (%s)", name, resp.status, resp.code(), tt.status, tt.code, resp.raw)
		}
		if tt.status == 401 && (resp.body["detail"] != ingest.ErrSignatureInvalid.Detail && resp.body["detail"] != ingest.ErrTimestampOutOfWindow.Detail) {
			t.Errorf("%s: detail %v", name, resp.body["detail"])
		}
	}
	if calls := e.rec.recorded(); len(calls) != 0 {
		t.Errorf("refused requests ran %d commands", len(calls))
	}
	for _, id := range []uuid.UUID{revoked.ID, otherKey.ID} {
		ws := tn.ws
		if id == otherKey.ID {
			ws = other.ws
		}
		if row := e.keyRow(t, ws, id); row.LastUsedAt != nil {
			t.Errorf("a refused request recorded the use of key %s", id)
		}
	}
}

// The window counts from the server's clock: a request signed 5 minutes ahead passes, one signed
// later than that does not.
func TestWindowEdges(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	for skew, want := range map[time.Duration]int{ingest.Window: 200, -ingest.Window: 200, ingest.Window + time.Second: 401} {
		ts := strconv.FormatInt(e.now.Add(skew).Unix(), 10)
		body := batch("w" + strconv.Itoa(int(skew.Seconds())))
		req := request{host: tn.ws.String() + ".ingest.test", keyID: k.ID.String(), timestamp: ts, signature: ingest.SignatureHeader(k.Secret, ts, body), contentType: "application/json", body: body}
		if resp := e.send(t, req); resp.status != want {
			t.Errorf("skew %v: %d, want %d (%s)", skew, resp.status, want, resp.raw)
		}
	}
}

// A key may sign RequestsPerKey requests a minute; more are 429 ingest_rate_limited with Retry-After,
// another key is not affected, and the next minute the key may sign again.
func TestRateLimitPerKey(t *testing.T) {
	limit := auth.Limit{Max: 3, Window: time.Minute}
	e := newEnv(t, func(c *ingest.EndpointConfig) { c.Limit = limit })
	tn := e.newTenant(t)
	k, k2 := e.newKey(t, tn), e.newKey(t, tn)
	for i := range limit.Max {
		if resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("r"+strconv.Itoa(i)))); resp.status != 200 {
			t.Fatalf("request %d: %d %s", i, resp.status, resp.raw)
		}
	}
	resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("over")))
	if resp.status != http.StatusTooManyRequests || resp.code() != "ingest_rate_limited" || resp.header.Get("Retry-After") != "60" {
		t.Errorf("over the limit: %d %q %q", resp.status, resp.code(), resp.header.Get("Retry-After"))
	}
	if resp := e.send(t, e.signed(tn, k2.ID, k2.Secret, batch("other"))); resp.status != 200 {
		t.Errorf("another key: %d", resp.status)
	}
	// Someone without the secret cannot use up the key's requests.
	for range limit.Max + 1 {
		e.send(t, e.signed(tn, k2.ID, "crmi_not-the-secret", batch("x")))
	}
	if resp := e.send(t, e.signed(tn, k2.ID, k2.Secret, batch("still"))); resp.status != 200 {
		t.Errorf("unsigned requests used up the key's limit: %d", resp.status)
	}
	*e.now = e.now.Add(limit.Window)
	if resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("next"))); resp.status != 200 {
		t.Errorf("the next minute: %d %s", resp.status, resp.raw)
	}
}

// The key's last use is written at most every 5 minutes.
func TestLastUsedAtMostEveryFiveMinutes(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	e.send(t, e.signed(tn, k.ID, k.Secret, batch("a")))
	first := e.keyRow(t, tn.ws, k.ID).LastUsedAt
	*e.now = e.now.Add(4 * time.Minute)
	e.send(t, e.signed(tn, k.ID, k.Secret, batch("b")))
	if got := e.keyRow(t, tn.ws, k.ID).LastUsedAt; first == nil || got == nil || !got.Equal(*first) {
		t.Errorf("last used %v then %v, want unchanged within 5 minutes", first, got)
	}
	*e.now = e.now.Add(2 * time.Minute)
	e.send(t, e.signed(tn, k.ID, k.Secret, batch("c")))
	if got := e.keyRow(t, tn.ws, k.ID).LastUsedAt; got == nil || !got.After(*first) {
		t.Errorf("last used %v, want later than %v", got, first)
	}
}

// Without CRM_INGEST_KEY, or without ingest.record, the endpoint records nothing: 503
// ingest_unavailable, before it looks at the request.
func TestUnavailable(t *testing.T) {
	e := newEnv(t, func(c *ingest.EndpointConfig) { c.Secrets = nil })
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	if resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("e1"))); resp.status != http.StatusServiceUnavailable || resp.code() != "ingest_unavailable" {
		t.Errorf("without the server key: %d %q", resp.status, resp.code())
	}
	noRecord := newEnv(t, func(c *ingest.EndpointConfig) {
		c.Runner = command.NewLayer(c.Store, command.MustRegistry(ingest.Commands(ingest.NewSecrets(masterKey))...))
	})
	if resp := noRecord.send(t, request{host: tn.ws.String() + ".ingest.test", contentType: "application/json", body: batch("e1")}); resp.status != http.StatusServiceUnavailable {
		t.Errorf("without ingest.record: %d", resp.status)
	}
}

// A failure of the server while recording fails the request with 500, logged once at error level;
// the events before it stay recorded, so a retry finds them duplicates.
func TestServerFailureMidBatch(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	e.logs.ExpectError("ingest request failed")
	if resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("first", "boom"))); resp.status != http.StatusInternalServerError || resp.code() != "internal" {
		t.Fatalf("status %d %s", resp.status, resp.raw)
	}
	resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("first")))
	if r := resultsOf(t, resp); len(r) != 1 || r[0]["status"] != ingest.StatusDuplicate {
		t.Errorf("retry: %v", r)
	}
}

// The batch runs in a span ingest.batch with the key's id and the number of events; the secret
// reaches no log line, span or metric label; refusals are counted by reason, never logged as errors
// (docs/SPEC.md R-3.10.5).
func TestBatchSpanSecretNeverLeaksAndRefusalsCounted(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	spans := tracetest.NewSpanRecorder()
	e := newEnv(t, func(c *ingest.EndpointConfig) {
		c.MeterProvider = sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
		c.TracerProvider = sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	})
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	secret := k.Secret[len(ingest.SecretPrefix):]
	old := strconv.FormatInt(e.now.Add(-ingest.Window-time.Second).Unix(), 10)

	if resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("ok1", "ok2"))); resp.status != http.StatusOK {
		t.Fatalf("a signed batch: %d %s", resp.status, resp.raw)
	}
	e.logs.ExpectError("ingest request failed")
	for _, req := range []request{
		e.signed(tn, k.ID, k.Secret+"x", batch("bad")),                                                             // signature
		e.signed(tn, k.ID, k.Secret, batch("boom")),                                                                // a failure of the server, logged
		e.signed(tn, k.ID, k.Secret, []byte(`{"events":`)),                                                         // malformed
		e.signed(tn, k.ID, k.Secret, []byte(`{"events":[]}`)),                                                      // invalid_batch
		e.signed(tn, k.ID, k.Secret, bytes.Repeat([]byte(" "), ingest.MaxBodyBytes+1)),                             // too_large
		func() request { r := e.signed(tn, k.ID, k.Secret, batch("m")); r.contentType = "text/plain"; return r }(), // media_type
		{host: tn.ws.String() + ".ingest.test", keyID: k.ID.String(), timestamp: old, signature: ingest.SignatureHeader(k.Secret, old, batch("t")), contentType: "application/json", body: batch("t")}, // timestamp
	} {
		e.send(t, req)
	}

	records := e.logs.Records()
	if len(records) == 0 {
		t.Fatal("no log record to check: the failing request logs one")
	}
	for _, r := range records {
		if strings.Contains(r.Message, secret) {
			t.Errorf("log message %q holds the secret", r.Message)
		}
		for name, v := range r.Attrs {
			if strings.Contains(fmt.Sprint(v), secret) {
				t.Errorf("log %q: attribute %s holds the secret", r.Message, name)
			}
		}
	}

	var batches []sdktrace.ReadOnlySpan
	for _, sp := range spans.Ended() {
		if sp.Name() == "ingest.batch" {
			batches = append(batches, sp)
		}
		for _, kv := range sp.Attributes() {
			if strings.Contains(kv.Value.String(), secret) {
				t.Errorf("span %s: attribute %s holds the secret", sp.Name(), kv.Key)
			}
		}
		for _, ev := range sp.Events() {
			if strings.Contains(ev.Name, secret) {
				t.Errorf("span %s: event %q holds the secret", sp.Name(), ev.Name)
			}
			for _, kv := range ev.Attributes {
				if strings.Contains(kv.Value.String(), secret) {
					t.Errorf("span %s: event %s attribute %s holds the secret", sp.Name(), ev.Name, kv.Key)
				}
			}
		}
	}
	if len(batches) != 8 {
		t.Fatalf("%d ingest.batch spans, want one per request (8)", len(batches))
	}
	first := map[string]string{}
	for _, kv := range batches[0].Attributes() {
		first[string(kv.Key)] = kv.Value.String()
	}
	if first["ingest.key_id"] != k.ID.String() || first["ingest.events"] != "2" {
		t.Errorf("the signed batch's span: %v, want ingest.key_id %s and ingest.events 2", first, k.ID)
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			sum, ok := m.Data.(metricdata.Sum[int64])
			if !ok {
				continue
			}
			for _, dp := range sum.DataPoints {
				for _, kv := range dp.Attributes.ToSlice() {
					if strings.Contains(kv.Value.String(), secret) {
						t.Errorf("metric %s: label %s holds the secret", m.Name, kv.Key)
					}
					counts[m.Name+"{"+string(kv.Key)+"="+kv.Value.AsString()+"}"] += dp.Value
				}
			}
		}
	}
	want := map[string]int64{
		"crm_ingest_events_total{result=created}":         2,
		"crm_ingest_rejected_total{reason=signature}":     1,
		"crm_ingest_rejected_total{reason=malformed}":     1,
		"crm_ingest_rejected_total{reason=invalid_batch}": 1,
		"crm_ingest_rejected_total{reason=too_large}":     1,
		"crm_ingest_rejected_total{reason=media_type}":    1,
		"crm_ingest_rejected_total{reason=timestamp}":     1,
	}
	for name, n := range want {
		if counts[name] != n {
			t.Errorf("%s = %d, want %d (all: %v)", name, counts[name], n, counts)
		}
	}
}

// A key of an archived product still signs: its events reach ingest.record (assumed 2026-12-15, not
// confirmed; docs/assumptions/inbound.md#a25, docs/SPEC.md R-3.10.3).
func TestArchivedProductsKeyStillSigns(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	mustRun[pipeline.UpdatedProduct](t, e, tn.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: tn.product})
	resp := e.send(t, e.signed(tn, k.ID, k.Secret, batch("after-archive")))
	if r := resultsOf(t, resp); resp.status != http.StatusOK || len(r) != 1 || r[0]["status"] != ingest.StatusCreated {
		t.Fatalf("after archiving the product: %d %s", resp.status, resp.raw)
	}
	if calls := e.rec.recorded(); len(calls) != 1 || calls[0].in.ProductID != tn.product {
		t.Errorf("ingest.record calls %+v", calls)
	}
}
