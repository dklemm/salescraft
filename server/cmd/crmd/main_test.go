package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3/lock"

	"github.com/chaordic-io/crm/server/internal/app"
	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/testutil"
	"github.com/chaordic-io/crm/server/internal/webui"
	"github.com/chaordic-io/crm/server/internal/workspace"
	"github.com/chaordic-io/crm/server/migrations"
)

// syncBuffer is a bytes.Buffer safe to write from the server while the test reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type logLine struct {
	Level string `json:"level"`
	Msg   string `json:"msg"`
	Addr  string `json:"addr"`
}

func lines(t *testing.T, out string) []logLine {
	t.Helper()
	var ls []logLine
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		var l logLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("log line %q is not JSON: %v", sc.Text(), err)
		}
		ls = append(ls, l)
	}
	return ls
}

func getenv(env map[string]string) func(string) string {
	return func(k string) string { return env[k] }
}

// dbEnv is a valid environment whose database is a fresh one of the test's own, already migrated.
func dbEnv(t *testing.T) map[string]string {
	t.Helper()
	d := testutil.NewDB(t)
	env := testutil.TestEnv()
	env[config.EnvDatabaseURL] = d.AppURL
	env[config.EnvDatabaseOwner] = d.OwnerURL
	return env
}

func TestCommands(t *testing.T) {
	tests := []struct {
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{[]string{"help"}, 0, "usage: crmd", ""},
		{[]string{"--help"}, 0, "usage: crmd", ""},
		{[]string{"admin"}, 2, "", "migrate   apply the pending database migrations"},
		{[]string{"admin", "frobnicate"}, 2, "", `crmd admin: unknown command "frobnicate"`},
		{[]string{"admin", "migrate", "extra"}, 2, "", "takes no arguments"},
		{[]string{"admin", "migrate"}, 1, "", "CRM_DATABASE_OWNER_URL: is required"},
		{[]string{"frobnicate"}, 2, "", `unknown command "frobnicate"`},
		{[]string{"serve", "extra"}, 2, "", "takes no arguments"},
		{nil, 1, "", "CRM_DATABASE_URL: is required"},
		{[]string{"serve"}, 1, "", "CRM_SESSION_KEY: is required"},
	}
	for _, tt := range tests {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(t.Context(), tt.args, getenv(nil), &stdout, &stderr)
			if code != tt.code {
				t.Errorf("exit code %d, want %d", code, tt.code)
			}
			if !strings.Contains(stdout.String(), tt.stdout) || !strings.Contains(stderr.String(), tt.stderr) {
				t.Errorf("stdout %q, stderr %q; want them to contain %q, %q", stdout.String(), stderr.String(), tt.stdout, tt.stderr)
			}
		})
	}
}

// started is a crmd serve running in the background.
type started struct {
	addr   string
	stop   context.CancelFunc
	done   chan int
	stdout *syncBuffer
	stderr *syncBuffer
}

func startServe(t *testing.T, env map[string]string) started {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	s := started{stop: cancel, done: make(chan int, 1), stdout: &syncBuffer{}, stderr: &syncBuffer{}}
	go func() { s.done <- run(ctx, []string{"serve"}, getenv(env), s.stdout, s.stderr) }()

	for deadline := time.Now().Add(5 * time.Second); s.addr == "" && time.Now().Before(deadline); {
		for _, l := range lines(t, s.stdout.String()) {
			if l.Msg == "listening" {
				s.addr = l.Addr
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	if s.addr == "" {
		t.Fatalf("server did not log \"listening\"; stdout %s stderr %s", s.stdout.String(), s.stderr.String())
	}
	return s
}

// get returns the status and the Traceparent header of GET path.
func get(t *testing.T, addr, path string) (status int, traceparent string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+addr+path, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, resp.Header.Get("Traceparent")
}

func TestServeRunsUntilStopped(t *testing.T) {
	exported := make(chan struct{})
	var once sync.Once
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/traces" {
			once.Do(func() { close(exported) })
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(collector.Close)
	env := dbEnv(t)
	env[config.EnvOTLPEndpoint] = collector.URL

	s := startServe(t, env)
	if status, traceparent := get(t, s.addr, "/healthz"); status != http.StatusOK || traceparent == "" {
		t.Errorf("GET /healthz = %d, Traceparent %q", status, traceparent)
	}
	if status, _ := get(t, s.addr, "/readyz"); status != http.StatusOK {
		t.Errorf("GET /readyz = %d, want 200 with the database up", status)
	}
	// The web app answers its own routes (its page, or that it is not built into this binary); /v1 never
	// answers with it.
	if status, _ := get(t, s.addr, "/login"); status != http.StatusOK && status != http.StatusServiceUnavailable {
		t.Errorf("GET /login = %d, want the web app", status)
	}
	if status, _ := get(t, s.addr, "/v1/nothing"); status != http.StatusNotFound {
		t.Errorf("GET /v1/nothing = %d, want 404", status)
	}
	s.stop()
	if code := <-s.done; code != 0 {
		t.Errorf("exit code %d; stdout %s stderr %s", code, s.stdout.String(), s.stderr.String())
	}
	select { // the request's span reached the collector on shutdown
	case <-exported:
	case <-time.After(5 * time.Second):
		t.Fatalf("no span reached the collector; stdout %s", s.stdout.String())
	}

	out := s.stdout.String()
	if strings.Contains(out, "test-password") || strings.Contains(out, env[config.EnvSessionKey]) {
		t.Errorf("a secret reached the logs: %s", out)
	}
	for _, l := range lines(t, out) {
		if l.Level == "ERROR" {
			t.Errorf("unexpected error log: %+v", l)
		}
	}
}

// lastLine asserts that out ends with the one error log expected, and has no other error logs.
func lastLine(t *testing.T, out, msg string) {
	t.Helper()
	ls := lines(t, out)
	if len(ls) == 0 || ls[len(ls)-1].Msg != msg || ls[len(ls)-1].Level != "ERROR" {
		t.Errorf("want %q as the last log line; got %s", msg, out)
		return
	}
	for _, l := range ls[:len(ls)-1] {
		if l.Level == "ERROR" {
			t.Errorf("unexpected error log: %+v", l)
		}
	}
}

func TestServeFailsOnBadAddress(t *testing.T) {
	taken, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = taken.Close() })
	env := dbEnv(t)
	env[config.EnvHTTPAddr] = taken.Addr().String() // in use, so listening fails without any DNS lookup
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), nil, getenv(env), &stdout, &stderr); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	lastLine(t, stdout.String(), "server failed")
}

// docs/SPEC.md §4.6: an invalid sender in CRM_SMTP_URL is a configuration problem, reported on stderr
// naming the variable before anything starts (no log line, no database touched).
func TestServeRefusesInvalidSender(t *testing.T) {
	env := testutil.TestEnv()
	env[config.EnvSMTPURL] = "smtp://mail.example.com:587?from=not-an-address"
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), nil, getenv(env), &stdout, &stderr); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), config.EnvSMTPURL+": has a from parameter") || stdout.String() != "" {
		t.Errorf("stdout %q, stderr %q", stdout.String(), stderr.String())
	}
}

// docs/SPEC.md §4.6 "Email without SMTP" (decision 2026-12-14 "Configuration: database required, one of
// base domain or single workspace, email to stdout without SMTP"; was docs/assumptions/foundation.md#a1):
// CRM_SMTP_URL is optional; without it crmd starts, warns once that email is not configured and logs
// no error. Regression: it refused to start.
func TestServeWithoutSMTP(t *testing.T) {
	env := dbEnv(t)
	delete(env, config.EnvSMTPURL)

	s := startServe(t, env)
	if status, _ := get(t, s.addr, "/readyz"); status != http.StatusOK {
		t.Errorf("GET /readyz = %d, want 200", status)
	}
	s.stop()
	if code := <-s.done; code != 0 {
		t.Errorf("exit code %d; stdout %s stderr %s", code, s.stdout.String(), s.stderr.String())
	}
	warnings := 0
	for _, l := range lines(t, s.stdout.String()) {
		if l.Level == "ERROR" {
			t.Errorf("unexpected error log: %+v", l)
		}
		if l.Level == "WARN" && strings.Contains(l.Msg, "email is not configured") {
			warnings++
		}
	}
	if warnings != 1 {
		t.Errorf("%d warnings that email is not configured, want 1; stdout %s", warnings, s.stdout.String())
	}
}

func TestServeReportsLostTelemetry(t *testing.T) {
	collector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest) // rejected: the export fails without retries
	}))
	t.Cleanup(collector.Close)
	env := dbEnv(t)
	env[config.EnvOTLPEndpoint] = collector.URL

	s := startServe(t, env)
	get(t, s.addr, "/healthz")
	s.stop()
	if code := <-s.done; code != 1 {
		t.Errorf("exit code %d, want 1; stdout %s", code, s.stdout.String())
	}
	lastLine(t, s.stdout.String(), "telemetry flush failed")
}

func TestServeStoppedBeforeTelemetryStarts(t *testing.T) {
	env := testutil.TestEnv()
	env[config.EnvOTLPEndpoint] = "http://127.0.0.1:4318"
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var stdout, stderr bytes.Buffer
	if code := run(ctx, nil, getenv(env), &stdout, &stderr); code != 1 {
		t.Errorf("exit code %d, want 1", code)
	}
	if !strings.Contains(stderr.String(), "crmd: OTLP trace exporter") {
		t.Errorf("stderr %q", stderr.String())
	}
}

// A database that cannot be migrated or reached stops the start: one error log, exit status 1.
func TestServeFailsWithoutDatabase(t *testing.T) {
	d := testutil.NewDB(t)
	tests := map[string]map[string]string{
		"owner unreachable": {config.EnvDatabaseOwner: "postgres://crm_owner@127.0.0.1:1/crm?connect_timeout=2"},
		"app role wrong":    {config.EnvDatabaseURL: d.OwnerURL, config.EnvDatabaseOwner: d.OwnerURL},
	}
	for name, overrides := range tests {
		t.Run(name, func(t *testing.T) {
			env := testutil.TestEnv()
			for k, v := range overrides {
				env[k] = v
			}
			var stdout, stderr bytes.Buffer
			if code := run(t.Context(), nil, getenv(env), &stdout, &stderr); code != 1 {
				t.Errorf("exit code %d, want 1", code)
			}
			lastLine(t, stdout.String(), "database not ready")
		})
	}
}

// A stop while the start waits for the migration lock (another instance migrating) is a stop, not a
// database failure: no error log, exit status 0.
func TestServeStoppedWhileWaitingToMigrate(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	holder, err := d.Owner.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	if _, err := holder.Exec(t.Context(), "SELECT pg_advisory_lock($1)", lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	env := testutil.TestEnv()
	env[config.EnvDatabaseURL] = d.AppURL
	env[config.EnvDatabaseOwner] = d.OwnerURL

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- run(ctx, nil, getenv(env), &stdout, &stderr) }()
	select {
	case code := <-done:
		t.Fatalf("serve returned %d while the migration lock was held; stdout %s", code, stdout.String())
	case <-time.After(time.Second):
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit code %d, want 0; stdout %s stderr %s", code, stdout.String(), stderr.String())
	}
	ls := lines(t, stdout.String())
	if len(ls) == 0 || ls[len(ls)-1].Msg != "stopped before the database was ready" || ls[len(ls)-1].Level != "INFO" {
		t.Errorf("want the stop as the last log line; got %s", stdout.String())
	}
	for _, l := range ls {
		if l.Level == "ERROR" {
			t.Errorf("unexpected error log: %+v", l)
		}
	}
}

func TestAdminMigrate(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	env := map[string]string{config.EnvDatabaseOwner: d.OwnerURL}
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"admin", "migrate"}, getenv(env), &stdout, &stderr); code != 0 {
		t.Fatalf("exit code %d; stderr %s", code, stderr.String())
	}
	// Every embedded migration, numbered 1..n (store's TestMigrationNumbersHaveNoGaps).
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil || len(names) == 0 {
		t.Fatalf("embedded migrations %v: %v", names, err)
	}
	versions := make([]int64, len(names))
	for i := range versions {
		versions[i] = int64(i + 1)
	}
	if want := fmt.Sprintf("applied %d migrations %v\n", len(versions), versions); stdout.String() != want {
		t.Errorf("first run: stdout %q, want %q", stdout.String(), want)
	}
	stdout.Reset()
	if code := run(t.Context(), []string{"admin", "migrate"}, getenv(env), &stdout, &stderr); code != 0 || stdout.String() != "applied 0 migrations []\n" {
		t.Errorf("second run: exit code %d, stdout %q", code, stdout.String())
	}

	env[config.EnvDatabaseOwner] = "postgres://crm_owner:hidden-pw@127.0.0.1:1/crm?connect_timeout=2"
	stderr.Reset()
	if code := run(t.Context(), []string{"admin", "migrate"}, getenv(env), &stdout, &stderr); code != 1 || strings.Contains(stderr.String(), "hidden-pw") {
		t.Errorf("unreachable database: exit code %d, stderr %q", code, stderr.String())
	}
}

// crmd admin migrate with CRM_QUERY_TOOL=off migrates a database no superuser prepared (docs/SPEC.md
// §4.4; docs/decisions/2026-12-20-the-query-tool-can-be-switched-off-for-a-postgres-without-a-.md); without
// it, or with a value that is neither on nor off, it refuses.
func TestAdminMigrateWithoutTheQueryTool(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	if _, err := d.Superuser(t).Exec(t.Context(), "GRANT EXECUTE ON FUNCTION set_config(text,text,boolean) TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{config.EnvDatabaseOwner: d.OwnerURL}
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"admin", "migrate"}, getenv(env), &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "may execute set_config") {
		t.Fatalf("with the query tool on: exit code %d, stderr %q; want a refusal naming set_config", code, stderr.String())
	}
	env[config.EnvQueryTool] = "no"
	stderr.Reset()
	if code := run(t.Context(), []string{"admin", "migrate"}, getenv(env), &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "CRM_QUERY_TOOL: must be on or off") {
		t.Errorf("CRM_QUERY_TOOL=no: exit code %d, stderr %q", code, stderr.String())
	}
	env[config.EnvQueryTool] = "off"
	stdout.Reset()
	stderr.Reset()
	if code := run(t.Context(), []string{"admin", "migrate"}, getenv(env), &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "applied ") {
		t.Errorf("CRM_QUERY_TOOL=off: exit code %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

// crmd serve with CRM_QUERY_TOOL=off (docs/SPEC.md §4.4, R-3.13.10) starts on a database no superuser
// prepared, as a managed Postgres is, and serves every analysis tool but the query tool. With the tool
// on, it refuses to start there.
func TestServeWithoutTheQueryTool(t *testing.T) {
	d := testutil.NewEmptyDB(t)
	if _, err := d.Superuser(t).Exec(t.Context(), "GRANT EXECUTE ON FUNCTION set_config(text,text,boolean) TO PUBLIC"); err != nil {
		t.Fatal(err)
	}
	env := testutil.TestEnv()
	env[config.EnvDatabaseURL] = d.AppURL
	env[config.EnvDatabaseOwner] = d.OwnerURL
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"serve"}, getenv(env), &stdout, &stderr); code != 1 || !strings.Contains(stdout.String(), "may execute set_config") {
		t.Fatalf("serve with the query tool on: exit code %d, stdout %s; want a refusal naming set_config", code, stdout.String())
	}
	lastLine(t, stdout.String(), "database not ready")

	env[config.EnvQueryTool] = "off"
	s := startServe(t, env)
	if code, stdout, stderr := createWorkspaceCmd(t, env, workspace.NoSetPasswordLinks{}, "--slug", "acme", "--name", "Acme", "--owner-email", "olive@example.com"); code != 0 {
		t.Fatalf("create-workspace: exit %d; stdout %s stderr %s", code, stdout, stderr)
	}
	status := func(path string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+s.addr+path, http.NoBody)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "acme.crm.test"
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if got := status("/v1/analysis/query"); got != http.StatusNotFound {
		t.Errorf("GET /v1/analysis/query = %d, want 404: no query tool", got)
	}
	if got := status("/v1/analysis/schema"); got == http.StatusNotFound {
		t.Error("GET /v1/analysis/schema = 404, want it served")
	}
	s.stop()
	if code := <-s.done; code != 0 {
		t.Errorf("exit code %d; stderr %s", code, s.stderr.String())
	}
	for _, l := range lines(t, s.stdout.String()) {
		if l.Level == "ERROR" {
			t.Errorf("unexpected error log: %+v", l)
		}
	}
}

// crmd help names every configuration variable.
func TestHelpNamesEveryVariable(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(t.Context(), []string{"help"}, getenv(nil), &stdout, &stderr); code != 0 {
		t.Fatalf("help: exit code %d", code)
	}
	for _, name := range configVariables(t) {
		if !strings.Contains(stdout.String(), name) {
			t.Errorf("crmd help does not name %s", name)
		}
	}
}

// configVariables are the values of config's Env constants, read from its source, so that a new one
// is checked without being listed here.
func configVariables(t *testing.T) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "../../internal/config/config.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	ast.Inspect(f, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, id := range spec.Names {
			if !strings.HasPrefix(id.Name, "Env") || i >= len(spec.Values) {
				continue
			}
			if lit, ok := spec.Values[i].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				name, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				names = append(names, name)
			}
		}
		return true
	})
	if len(names) < 11 {
		t.Fatalf("found %d configuration variables in config.go, want at least the 11 it had", len(names))
	}
	return names
}

// Shutdown and the telemetry flush fit in Docker's 10 s before SIGKILL, with time left to flush.
func TestStopFitsDockersGracePeriod(t *testing.T) {
	const dockerGrace = 10 * time.Second
	if stopBudget >= dockerGrace {
		t.Errorf("stop budget %s is not under Docker's %s", stopBudget, dockerGrace)
	}
	stopped := time.Now()
	if left := flushTimeout(stopped, stopped.Add(app.DefaultShutdownTimeout)); left < time.Second {
		t.Errorf("a shutdown that takes the full %s leaves %s to flush telemetry", app.DefaultShutdownTimeout, left)
	}
	if got := flushTimeout(stopped, stopped.Add(time.Second)); got != stopBudget-time.Second {
		t.Errorf("flushTimeout 1 s after the stop = %s, want %s", got, stopBudget-time.Second)
	}
}

// slowSender is an emailSender whose background emails take until done is closed.
type slowSender struct {
	done     chan struct{}
	deadline time.Time // the deadline WaitContext was given
}

func (s *slowSender) WaitContext(ctx context.Context) bool {
	s.deadline, _ = ctx.Deadline()
	select {
	case <-s.done:
		return true
	case <-ctx.Done():
		return false
	}
}

// Emails being sent in the background at the stop (password-reset links answered 202 just before it)
// are waited for before the store closes and telemetry is flushed, within the stop budget less what
// the flush keeps for itself (docs/decisions/2026-12-14-sign-in-design-...: "waited for at shutdown").
func TestServeWaitsForBackgroundEmails(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	sent := &slowSender{done: make(chan struct{})}
	go func() {
		time.Sleep(50 * time.Millisecond)
		close(sent.done)
	}()
	stopped := time.Now()
	waitForEmails(t.Context(), logger, sent, stopped)
	select {
	case <-sent.done:
	default:
		t.Error("returned before the emails were sent")
	}
	if want := stopped.Add(stopBudget - flushReserve); sent.deadline.Sub(want).Abs() > 100*time.Millisecond {
		t.Errorf("waited until %s, want %s", sent.deadline, want)
	}
	if len(logs.Records()) != 0 {
		t.Errorf("logged %v", logs.Records())
	}

	// An email still unsent when the budget runs out is abandoned, with the one error log.
	logs.ExpectError("emails still being sent at shutdown were abandoned")
	stuck := &slowSender{done: make(chan struct{})}
	stopped = time.Now().Add(-(stopBudget - flushReserve - 100*time.Millisecond))
	start := time.Now()
	waitForEmails(t.Context(), logger, stuck, stopped)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("waited %s past the stop budget", took)
	}
	if _, ok := logs.Find("emails still being sent at shutdown were abandoned"); !ok {
		t.Error("no error logged for the abandoned emails")
	}
}

// The wiring refuses link origins that cannot build a link (a config built in code without passing
// config.Load's checks), rather than issuing relative invite and reset links.
func TestNewAuthRefusesOriginWithoutPublicURL(t *testing.T) {
	cfg := &config.Config{SingleWorkspace: "acme"}
	_, err := newAuth(t.Context(), cfg, nil, nil, nil, &bytes.Buffer{})
	if !errors.Is(err, auth.ErrNoOrigin) {
		t.Fatalf("newAuth without a public URL: %v", err)
	}
}

// R-4.2.2: crmd warns once at start when it cannot serve the web app, naming the cause. Regression: a
// build whose index page lacks the nonce placeholder was reported as not built, so the operator
// re-ran make build-web for nothing.
func TestWarnWebUI(t *testing.T) {
	const placeholder = webui.NoncePlaceholder
	for name, tc := range map[string]struct {
		fsys fstest.MapFS
		want string // the warning; "" for none
	}{
		"missing":  {fstest.MapFS{".gitkeep": {}}, "the web app is not built into this binary"},
		"unusable": {fstest.MapFS{"index.html": {Data: []byte(`<!doctype html><meta name="csp-nonce" content="">`)}}, "the web app built into this binary is unusable"},
		"twice":    {fstest.MapFS{"index.html": {Data: []byte(placeholder + placeholder)}}, "the web app built into this binary is unusable"},
		"usable":   {fstest.MapFS{"index.html": {Data: []byte(`<meta name="csp-nonce" content="` + placeholder + `">`)}}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			web, err := webui.New(tc.fsys, http.NotFoundHandler())
			if err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			warnWebUI(context.Background(), slog.New(slog.NewJSONHandler(&out, nil)), web)
			ls := lines(t, out.String())
			if tc.want == "" {
				if len(ls) != 0 {
					t.Errorf("logged %+v for a usable build", ls)
				}
				return
			}
			if len(ls) != 1 || ls[0].Level != "WARN" || !strings.Contains(ls[0].Msg, tc.want) {
				t.Fatalf("logged %+v, want one warning %q", ls, tc.want)
			}
			if name != "missing" && !strings.Contains(out.String(), placeholder) {
				t.Errorf("the warning does not name the cause: %s", out.String())
			}
		})
	}
}

// docs/SPEC.md §4.6, R-3.10.2: crmd serve turns product ingest on with CRM_INGEST_KEY. Without it,
// POST /ingest/v1/events on a workspace's host answers 503 ingest_unavailable; with it, the endpoint
// records events (ingest.record is registered), so an unsigned request is refused as unsigned (401).
func TestServeTurnsIngestOnWithItsKey(t *testing.T) {
	env := dbEnv(t)
	if code, stdout, stderr := createWorkspaceCmd(t, env, workspace.NoSetPasswordLinks{}, "--slug", "acme", "--name", "Acme", "--owner-email", "olive@example.com"); code != 0 {
		t.Fatalf("create-workspace: exit %d; stdout %s stderr %s", code, stdout, stderr)
	}
	post := func(addr string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://"+addr+"/ingest/v1/events", strings.NewReader(`{"events":[]}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "acme.crm.test"
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		var problem struct {
			Code string `json:"code"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&problem) // a body that is no problem leaves the code empty
		return resp.StatusCode, problem.Code
	}
	for _, tt := range []struct {
		key    string
		status int
		code   string
	}{
		{"", http.StatusServiceUnavailable, "ingest_unavailable"},
		{base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x42}, 32)), http.StatusUnauthorized, "ingest_signature_invalid"},
	} {
		env[config.EnvIngestKey] = tt.key
		s := startServe(t, env)
		if status, code := post(s.addr); status != tt.status || code != tt.code {
			t.Errorf("CRM_INGEST_KEY set %v: %d %s, want %d %s", tt.key != "", status, code, tt.status, tt.code)
		}
		s.stop()
		if code := <-s.done; code != 0 {
			t.Errorf("exit code %d; stderr %s", code, s.stderr.String())
		}
		out := s.stdout.String()
		if tt.key != "" && strings.Contains(out, tt.key) {
			t.Error("CRM_INGEST_KEY reached the logs")
		}
		for _, l := range lines(t, out) {
			if l.Level == "ERROR" {
				t.Errorf("unexpected error log: %+v", l)
			}
		}
	}
}
