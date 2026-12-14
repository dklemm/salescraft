package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/httpapi"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// The web app's failure reports (CLAUDE.md "Observable, with quiet logs"): each is logged once at
// error level, without the path's query or fragment; reports that break the schema (an unknown kind
// among them) are refused quietly; an address over the limit is 429 and logs nothing more; a host
// that names no workspace is 404.
func TestClientErrorReports(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	ws := uuid.Must(uuid.NewV7())
	resolve := func(_ context.Context, host string) (uuid.UUID, error) {
		if strings.HasPrefix(host, "acme.") {
			return ws, nil
		}
		return uuid.Nil, &command.Error{Kind: command.KindNotFound, Code: "workspace_not_found"}
	}
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(httpapi.ResolveWorkspace(resolve, logger))
		httpapi.MountClientErrors(r, auth.NewLimiter(auth.Limit{Max: 2, Window: time.Hour}, time.Now), logger)
	})
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	post := func(host, body string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, srv.URL+httpapi.ClientErrorPath, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = host
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var p struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&p) // a 204 has no body
		return resp.StatusCode, p.Code
	}

	logs.ExpectError("client error")
	if s, _ := post("acme.crm.test", `{"kind":"render","name":"TypeError","message":"x is undefined","path":"/members?q=1#token=secret","traceId":"abc"}`); s != http.StatusNoContent {
		t.Fatalf("report = %d", s)
	}
	rec, ok := logs.Find("client error")
	if !ok || rec.Attrs["kind"] != "render" || rec.Attrs["name"] != "TypeError" || rec.Attrs["path"] != "/members" || rec.Attrs["client_trace_id"] != "abc" {
		t.Errorf("logged %+v", rec)
	}

	for _, bad := range []string{
		`{"kind":"boom","message":"m","path":"/"}`,
		`{"kind":"CSP","name":"style-src-elem","message":"inline","path":"/"}`,
		`{"kind":"render","message":"` + strings.Repeat("m", 1001) + `","path":"/"}`,
		`{"kind":"network","message":"m","path":"/","status":600}`,
	} {
		if s, code := post("acme.crm.test", bad); s != http.StatusUnprocessableEntity || code != "invalid_input" {
			t.Errorf("%.40s = %d %s", bad, s, code)
		}
	}
	if s, code := post("nobody.crm.test", `{"kind":"render","message":"m","path":"/"}`); s != http.StatusNotFound || code != "workspace_not_found" {
		t.Errorf("unknown host = %d %s", s, code)
	}

	logs.ExpectError("client error")
	if s, _ := post("acme.crm.test", `{"kind":"network","message":"502","path":"/","status":502}`); s != http.StatusNoContent {
		t.Errorf("second report = %d", s)
	}
	if s, code := post("acme.crm.test", `{"kind":"unhandled","message":"m","path":"/"}`); s != http.StatusTooManyRequests || code != "too_many_attempts" {
		t.Errorf("over the limit = %d %s", s, code)
	}
}

// A CSP violation the web app met (kind csp, docs/SPEC.md §5.3) is logged once like the other kinds,
// with the directive as its name and what was blocked as its message.
func TestClientErrorReportsCSPViolations(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	ws := uuid.Must(uuid.NewV7())
	resolve := func(context.Context, string) (uuid.UUID, error) { return ws, nil }
	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(httpapi.ResolveWorkspace(resolve, logger))
		httpapi.MountClientErrors(r, auth.NewLimiter(auth.Limit{Max: 10, Window: time.Hour}, time.Now), logger)
	})
	logs.ExpectError("client error")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, httpapi.ClientErrorPath,
		strings.NewReader(`{"kind":"csp","name":"style-src-elem","message":"inline","path":"/members#token=secret"}`))
	req.Host = "acme.crm.test"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("report = %d %s", rec.Code, rec.Body.String())
	}
	got, ok := logs.Find("client error")
	if !ok || got.Attrs["kind"] != "csp" || got.Attrs["name"] != "style-src-elem" || got.Attrs["message"] != "inline" || got.Attrs["path"] != "/members" {
		t.Errorf("logged %+v", got)
	}
}
