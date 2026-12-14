package testutil_test

import (
	"fmt"
	"log/slog"
	"testing"

	"github.com/chaordic-io/crm/server/internal/config"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// fakeTB records what the capture reports instead of failing the real test.
type fakeTB struct {
	errors   []string
	cleanups []func()
}

func (*fakeTB) Helper() {}

func (f *fakeTB) Errorf(format string, args ...any) {
	f.errors = append(f.errors, fmt.Sprintf(format, args...))
}

func (f *fakeTB) Cleanup(fn func()) { f.cleanups = append(f.cleanups, fn) }

func (f *fakeTB) finish() {
	for i := len(f.cleanups) - 1; i >= 0; i-- {
		f.cleanups[i]()
	}
}

func TestQuietLogsPass(t *testing.T) {
	ft := &fakeTB{}
	logger, logs := testutil.CaptureLogs(ft)
	logger.Debug("debug")
	logger.Info("info")
	logger.Warn("warn")
	ft.finish()
	if len(ft.errors) != 0 {
		t.Errorf("errors = %v, want none", ft.errors)
	}
	if n := len(logs.Records()); n != 3 {
		t.Errorf("captured %d records, want 3", n)
	}
}

func TestUnexpectedErrorFails(t *testing.T) {
	ft := &fakeTB{}
	logger, _ := testutil.CaptureLogs(ft)
	logger.Error("boom", "n", 1)
	ft.finish()
	if len(ft.errors) != 1 || ft.errors[0] != `unexpected error log: "boom" map[n:1]` {
		t.Errorf("errors = %q", ft.errors)
	}
}

func TestExpectedErrorPasses(t *testing.T) {
	ft := &fakeTB{}
	logger, logs := testutil.CaptureLogs(ft)
	logs.ExpectError("boom")
	logger.Error("boom")
	ft.finish()
	if len(ft.errors) != 0 {
		t.Errorf("errors = %v, want none", ft.errors)
	}
}

func TestExpectationIsConsumedOnce(t *testing.T) {
	ft := &fakeTB{}
	logger, logs := testutil.CaptureLogs(ft)
	logs.ExpectError("boom")
	logger.Error("boom")
	logger.Error("boom")
	ft.finish()
	if len(ft.errors) != 1 {
		t.Errorf("errors = %q, want one for the second record", ft.errors)
	}
}

func TestMissingExpectedErrorFails(t *testing.T) {
	ft := &fakeTB{}
	_, logs := testutil.CaptureLogs(ft)
	logs.ExpectError("boom")
	ft.finish()
	if len(ft.errors) != 1 || ft.errors[0] != `expected error log "boom" was not logged` {
		t.Errorf("errors = %q", ft.errors)
	}
}

func TestAttrsAndGroupsAreFlattened(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	logger.With("a", 1).WithGroup("req").WithGroup("").With("id", "x").
		Info("msg", "n", 2, slog.Group("sub", "k", "v"), slog.Group("", "inline", true))

	rec, ok := logs.Find("msg")
	if !ok {
		t.Fatal("record not found")
	}
	want := map[string]any{"a": int64(1), "req.id": "x", "req.n": int64(2), "req.sub.k": "v", "req.inline": true}
	if fmt.Sprint(rec.Attrs) != fmt.Sprint(want) {
		t.Errorf("attrs = %v, want %v", rec.Attrs, want)
	}
	if rec.Level != slog.LevelInfo {
		t.Errorf("level = %v", rec.Level)
	}
	if _, ok := logs.Find("absent"); ok {
		t.Error("Find found a message that was never logged")
	}
}

func TestConfigAppliesOverrides(t *testing.T) {
	cfg := testutil.Config(t, map[string]string{
		config.EnvBaseDomain: "", config.EnvSingleWorkspace: "acme", config.EnvPublicURL: "http://localhost:8080",
	}) // an empty value counts as unset; one of base domain or single workspace (foundation/09)
	if cfg.SingleWorkspace != "acme" || cfg.BaseDomain != "" || cfg.HTTPAddr != "127.0.0.1:0" {
		t.Errorf("config = %v", cfg)
	}
}

// A group with an empty name adds no prefix (slog's rule); a named group prefixes the keys after it.
func TestWithGroupPrefixesKeys(t *testing.T) {
	logger, logs := testutil.CaptureLogs(t)
	logger.WithGroup("").Info("plain", "k", 1)
	logger.WithGroup("req").Info("grouped", "k", 2)
	plain, ok := logs.Find("plain")
	if !ok || plain.Attrs["k"] != int64(1) {
		t.Errorf("empty group: record %v, found %v; want k=1 without prefix", plain.Attrs, ok)
	}
	grouped, ok := logs.Find("grouped")
	if !ok || grouped.Attrs["req.k"] != int64(2) {
		t.Errorf("named group: record %v, found %v; want req.k=2", grouped.Attrs, ok)
	}
}
