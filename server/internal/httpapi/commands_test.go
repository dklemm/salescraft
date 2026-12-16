package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/httpapi"
)

func TestCommandRuns(t *testing.T) {
	e := newAPIEnv(t)
	r := e.post(t, "counter.bump", "member", `{"name":"visits"}`)
	if r.status != http.StatusOK || r.header.Get("Content-Type") != "application/json" || r.header.Get(httpapi.HeaderReplayed) != "" {
		t.Fatalf("reply %d %v: %s", r.status, r.header, r.body)
	}
	var out counterOutput
	if err := json.Unmarshal(r.body, &out); err != nil || out != (counterOutput{Name: "visits", Version: 2}) {
		t.Errorf("output %s (%v)", r.body, err)
	}
	if n := e.events(t); n != 1 {
		t.Errorf("%d events, want 1", n)
	}
	// An empty body is the empty input.
	if r := e.post(t, "counter.reset_all", "owner", ""); r.status != http.StatusOK || strings.TrimSpace(string(r.body)) != "{}" {
		t.Errorf("empty body: %d %s", r.status, r.body)
	}
}

func TestExpectedOutcomesAreProblems(t *testing.T) {
	e := newAPIEnv(t)
	cases := []struct {
		name, cmd, actor, body string
		headers                []string
		status                 int
		code                   string
	}{
		{"no credentials", "counter.bump", "", `{"name":"a"}`, nil, http.StatusUnauthorized, "unauthenticated"},
		{"role without the permission", "counter.reset_all", "member", `{}`, nil, http.StatusForbidden, "forbidden"},
		{"business line without access", "counter.bump", "restricted", `{"name":"a","line":"` + e.line.String() + `"}`, nil, http.StatusForbidden, "business_line_forbidden"},
		{"not found", "counter.bump", "member", `{"name":"missing"}`, nil, http.StatusNotFound, "counter_not_found"},
		{"stale version", "counter.bump", "member", `{"name":"a"}`, []string{httpapi.HeaderIfMatch, `"7"`}, http.StatusConflict, "version_conflict"},
		{"malformed If-Match", "counter.bump", "member", `{"name":"a"}`, []string{httpapi.HeaderIfMatch, "W/\"1\""}, http.StatusBadRequest, "invalid_if_match"},
		{"malformed idempotency key", "counter.bump", "member", `{"name":"a"}`, []string{httpapi.HeaderIdempotencyKey, strings.Repeat("k", 300)}, http.StatusUnprocessableEntity, "invalid_idempotency_key"},
		{"empty idempotency key", "counter.bump", "member", `{"name":"a"}`, []string{httpapi.HeaderIdempotencyKey, ""}, http.StatusUnprocessableEntity, "invalid_idempotency_key"},
		{"not sent as JSON", "counter.bump", "member", `{"name":"a"}`, []string{"Content-Type", "text/plain;charset=UTF-8"}, http.StatusUnsupportedMediaType, "unsupported_media_type"},
		{"not JSON", "counter.bump", "member", `{"name":`, nil, http.StatusBadRequest, "malformed_json"},
		{"too large", "counter.bump", "member", `{"name":"` + strings.Repeat("a", httpapi.MaxBodyBytes) + `"}`, nil, http.StatusRequestEntityTooLarge, "body_too_large"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.post(t, c.cmd, c.actor, c.body, c.headers...).problem(t, c.status, c.code)
		})
	}
	if n := e.events(t); n != 0 {
		t.Errorf("%d events after refusals, want 0", n)
	}
	// Expected outcomes are never logged at error level: the log capture fails the test otherwise.
}

func TestInvalidInputListsEveryReason(t *testing.T) {
	e := newAPIEnv(t)
	p := e.post(t, "counter.bump", "member", `{"name":"","count":-1,"extra":true}`).problem(t, http.StatusUnprocessableEntity, "invalid_input")
	locations := map[string]bool{}
	for _, fe := range p.Errors {
		locations[fe.Location] = true
		if fe.Message == "" {
			t.Errorf("error at %s has no message", fe.Location)
		}
	}
	for _, want := range []string{"body.name", "body.count", "body.extra"} {
		if !locations[want] {
			t.Errorf("no error at %s: %+v", want, p.Errors)
		}
	}
	// A value the schema admits but the Go type cannot hold.
	e.post(t, "counter.bump", "member", `{"name":"a","line":"not-a-uuid"}`).problem(t, http.StatusUnprocessableEntity, "invalid_input")
}

// An input the command's own rules refuse (Validate) has the same shape as a schema refusal: invalid_input
// with its reason in errors (docs/SPEC.md §5.3).
func TestValidatorRefusalListsItsReason(t *testing.T) {
	e := newAPIEnv(t)
	p := e.post(t, "counter.bump", "member", `{"name":"reserved"}`).problem(t, http.StatusUnprocessableEntity, "invalid_input")
	if len(p.Errors) != 1 || p.Errors[0].Location != "body" || p.Errors[0].Message != "the name reserved is taken" {
		t.Errorf("errors %+v, want the Validate reason at body", p.Errors)
	}
	if n := e.events(t); n != 0 {
		t.Errorf("%d events, want 0", n)
	}
}

// Only a body declared as JSON runs a command: a browser sends text/plain and form bodies across
// origins without a preflight.
func TestBodyMustBeSentAsJSON(t *testing.T) {
	e := newAPIEnv(t)
	for contentType, want := range map[string]int{
		"":                                  http.StatusUnsupportedMediaType,
		"text/plain":                        http.StatusUnsupportedMediaType,
		"application/x-www-form-urlencoded": http.StatusUnsupportedMediaType,
		"multipart/form-data; boundary=x":   http.StatusUnsupportedMediaType,
		"application/jsonp":                 http.StatusUnsupportedMediaType,
		"text/json+json":                    http.StatusUnsupportedMediaType,
		"application/json;;":                http.StatusUnsupportedMediaType,
		"application/json":                  http.StatusOK,
		"Application/JSON; charset=utf-8":   http.StatusOK,
		"application/merge-patch+json":      http.StatusOK,
	} {
		t.Run(contentType, func(t *testing.T) {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, httpapi.CommandPathPrefix+"counter.bump", strings.NewReader(`{"name":"a"}`))
			if contentType != "" {
				req.Header.Set("Content-Type", contentType)
			}
			r := e.serve(req, "member")
			if want == http.StatusOK {
				if r.status != want {
					t.Errorf("status %d, want 200: %s", r.status, r.body)
				}
				return
			}
			r.problem(t, want, "unsupported_media_type")
		})
	}
	if n := e.events(t); n != 3 {
		t.Errorf("%d events, want one per JSON request", n)
	}
}

// failingReader returns a few bytes and then an error, as a connection that drops mid-body.
type failingReader struct{ sent bool }

func (f *failingReader) Read(p []byte) (int, error) {
	if !f.sent {
		f.sent = true
		return copy(p, `{"na`), nil
	}
	return 0, errors.New("connection reset")
}

func TestUnreadableBodyIsABadRequest(t *testing.T) {
	e := newAPIEnv(t)
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, httpapi.CommandPathPrefix+"counter.bump", &failingReader{})
	req.Header.Set("Content-Type", "application/json")
	e.serve(req, "member").problem(t, http.StatusBadRequest, "unreadable_body")
	// Not a failure of the server: the log capture fails the test on an error-level record.
}

func TestIdempotentReplayOverHTTP(t *testing.T) {
	e := newAPIEnv(t)
	first := e.post(t, "counter.bump", "member", `{"name":"a"}`, httpapi.HeaderIdempotencyKey, "k1")
	again := e.post(t, "counter.bump", "member", `{"name":"a"}`, httpapi.HeaderIdempotencyKey, "k1")
	if first.status != http.StatusOK || again.status != http.StatusOK || !bytes.Equal(first.body, again.body) {
		t.Fatalf("first %d %s, again %d %s", first.status, first.body, again.status, again.body)
	}
	if first.header.Get(httpapi.HeaderReplayed) != "" || again.header.Get(httpapi.HeaderReplayed) != "true" {
		t.Errorf("replayed headers: %q, %q", first.header.Get(httpapi.HeaderReplayed), again.header.Get(httpapi.HeaderReplayed))
	}
	e.post(t, "counter.bump", "member", `{"name":"b"}`, httpapi.HeaderIdempotencyKey, "k1").problem(t, http.StatusConflict, "idempotency_key_reused")
	if n := e.events(t); n != 1 {
		t.Errorf("%d events, want 1", n)
	}
	if r := e.post(t, "counter.bump", "member", `{"name":"a"}`, httpapi.HeaderIfMatch, `"1"`); r.status != http.StatusOK {
		t.Errorf("current version: %d %s", r.status, r.body)
	}
}

func TestServerFailureIsLoggedOnce(t *testing.T) {
	e := newAPIEnv(t)
	e.logs.ExpectError("command failed")
	p := e.post(t, "counter.bump", "member", `{"name":"broken"}`).problem(t, http.StatusInternalServerError, "internal")
	if p.Detail != "" {
		t.Errorf("the failure's cause reached the client: %q", p.Detail)
	}
	rec, ok := e.logs.Find("command failed")
	msg, _ := rec.Attrs["error"].(string)
	if !ok || rec.Attrs["command"] != "counter.bump" || !strings.Contains(msg, "disk is on fire") {
		t.Errorf("log = %+v", rec)
	}
}

// Found by web/e2e: a page that navigated away mid-request left crmd logging "command failed" and
// "query failed" at error level with context canceled, and answering 500. A request its client
// abandoned is an expected outcome: 499, a debug record, no error log (CLAUDE.md "Observable, with
// quiet logs"). The command reaches the real database with the request's cancelled context.
func TestAbandonedRequestIsNotAFailure(t *testing.T) {
	e := newAPIEnv(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, httpapi.CommandPathPrefix+"counter.bump", strings.NewReader(`{"name":"a"}`))
	req.Header.Set("Content-Type", "application/json")
	r := e.serve(req, "member")
	if r.status != httpapi.StatusClientClosedRequest {
		t.Errorf("status %d, want %d: %s", r.status, httpapi.StatusClientClosedRequest, r.body)
	}
	rec, ok := e.logs.Find("request abandoned by the client")
	msg, _ := rec.Attrs["error"].(string)
	if !ok || rec.Level != slog.LevelDebug || rec.Attrs["command"] != "counter.bump" || !strings.Contains(msg, "context canceled") {
		t.Errorf("log = %+v", rec)
	}
	if n := e.events(t); n != 0 {
		t.Errorf("%d events written by an abandoned command", n)
	}
}

func TestUnauthenticatedRefusesEverything(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := httpapi.Unauthenticated(req); err == nil || !strings.Contains(err.Error(), "unauthenticated") {
		t.Errorf("Unauthenticated = %v", err)
	}
}

func TestParseVersionTag(t *testing.T) {
	for _, c := range []struct {
		in   string
		want int64
	}{{`"0"`, 0}, {`"42"`, 42}, {"7", 7}, {` "3" `, 3}} {
		if got, ok := httpapi.ParseVersionTag(c.in); !ok || got != c.want {
			t.Errorf("ParseVersionTag(%q) = %d, %v; want %d", c.in, got, ok, c.want)
		}
	}
	for _, in := range []string{"", `""`, `"-1"`, "-1", `W/"1"`, "*", `"1`, `"+1"`, `"99999999999999999999"`, `"1, "2"`} {
		if got, ok := httpapi.ParseVersionTag(in); ok {
			t.Errorf("ParseVersionTag(%q) = %d, accepted", in, got)
		}
	}
	// Property: every non-negative version round-trips through its entity tag, quoted or not.
	rapid.Check(t, func(rt *rapid.T) {
		v := rapid.Int64Min(0).Draw(rt, "version")
		for _, tag := range []string{strconv.Quote(strconv.FormatInt(v, 10)), strconv.FormatInt(v, 10)} {
			if got, ok := httpapi.ParseVersionTag(tag); !ok || got != v {
				rt.Fatalf("ParseVersionTag(%q) = %d, %v", tag, got, ok)
			}
		}
	})
}

func FuzzParseVersionTag(f *testing.F) {
	for _, seed := range []string{`"1"`, "2", `W/"3"`, "", `"`, `""`, "-0"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		v, ok := httpapi.ParseVersionTag(in)
		if !ok {
			return
		}
		if v < 0 {
			t.Fatalf("ParseVersionTag(%q) = %d: negative", in, v)
		}
		if back, ok := httpapi.ParseVersionTag(strconv.Quote(strconv.FormatInt(v, 10))); !ok || back != v {
			t.Fatalf("%d does not round-trip", v)
		}
	})
}

// A command whose Info sets MaxBody takes a body up to it (import.upload's file); every other command
// keeps the 1 MiB limit, and the contract says each one's (docs/SPEC.md §5.3).
func TestCommandBodyLimit(t *testing.T) {
	e := newAPIEnv(t)
	body := func(fileBytes int) string {
		t.Helper()
		data, _ := json.Marshal(loadInput{Data: bytes.Repeat([]byte("x"), fileBytes)})
		return string(data)
	}
	under := body(loadLimit/4*3 - 1024) // base64 is 4/3 of the file: just under 2 MiB in all
	if len(under) <= httpapi.MaxBodyBytes || len(under) > loadLimit {
		t.Fatalf("a body of %d bytes tests nothing", len(under))
	}
	if r := e.post(t, "counter.load", "member", under); r.status != http.StatusOK || !strings.Contains(string(r.body), `"bytes":`) {
		t.Fatalf("a body over 1 MiB to counter.load: %d %s", r.status, r.body)
	}
	p := e.post(t, "counter.load", "member", body(loadLimit/4*3+1024)).problem(t, http.StatusRequestEntityTooLarge, "body_too_large")
	if p.Detail != "the input is larger than 2 MiB" {
		t.Errorf("detail %q", p.Detail)
	}
	e.post(t, "counter.bump", "member", `{"name":"`+strings.Repeat("a", httpapi.MaxBodyBytes)+`"}`).problem(t, http.StatusRequestEntityTooLarge, "body_too_large")

	spec, err := httpapi.Spec(testRegistry())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(spec, []byte("The input is larger than 2 MiB (body_too_large).")) || !bytes.Contains(spec, []byte("The input is larger than 1 MiB (body_too_large).")) {
		t.Error("the contract does not give each command's body limit")
	}
}
