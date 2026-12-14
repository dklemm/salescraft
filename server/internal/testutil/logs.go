// Package testutil holds helpers shared by the server's tests.
package testutil

import (
	"context"
	"log/slog"
	"slices"
	"sync"
)

// TB is the part of testing.TB the log capture uses.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Cleanup(f func())
}

// Record is one captured log record. Attrs holds every attribute, groups flattened to dotted keys
// ("request.id"), values resolved.
type Record struct {
	Level   slog.Level
	Message string
	Attrs   map[string]any
}

// Logs captures what a logger writes during a test. When the test ends it fails the test on every
// error-level record it was not told to expect, and on every expected one that never came (CLAUDE.md
// "Observable, with quiet logs": tests fail on error logs they did not expect, and a test of a failure
// path asserts the one error log it expects).
type Logs struct {
	mu       sync.Mutex
	records  []Record
	expected []string
}

// CaptureLogs returns a logger that records everything at debug level and above, and its capture.
func CaptureLogs(t TB) (*slog.Logger, *Logs) {
	t.Helper()
	l := &Logs{}
	t.Cleanup(func() { l.check(t) })
	return slog.New(l.Handler()), l
}

// Handler is the capture's slog.Handler, for wrapping (e.g. with telemetry.WithTraceIDs).
func (l *Logs) Handler() slog.Handler { return &captureHandler{logs: l} }

// ExpectError declares one error-level record with this message. Call it once per record expected.
func (l *Logs) ExpectError(msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.expected = append(l.expected, msg)
}

// Records returns a copy of what was captured so far.
func (l *Logs) Records() []Record {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.records)
}

// Find returns the first record with this message.
func (l *Logs) Find(msg string) (Record, bool) {
	for _, r := range l.Records() {
		if r.Message == msg {
			return r, true
		}
	}
	return Record{}, false
}

func (l *Logs) check(t TB) {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	pending := slices.Clone(l.expected)
	for _, r := range l.records {
		if r.Level < slog.LevelError {
			continue
		}
		if i := slices.Index(pending, r.Message); i >= 0 {
			pending = slices.Delete(pending, i, i+1)
			continue
		}
		t.Errorf("unexpected error log: %q %v", r.Message, r.Attrs)
	}
	for _, msg := range pending {
		t.Errorf("expected error log %q was not logged", msg)
	}
}

type captureHandler struct {
	logs   *Logs
	attrs  map[string]any
	prefix string
}

func (*captureHandler) Enabled(context.Context, slog.Level) bool { return true }

//nolint:gocritic // hugeParam: the slog.Handler interface takes the record by value
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	rec := Record{Level: r.Level, Message: r.Message, Attrs: make(map[string]any, len(h.attrs)+r.NumAttrs())}
	for k, v := range h.attrs {
		rec.Attrs[k] = v
	}
	r.Attrs(func(a slog.Attr) bool {
		addAttr(rec.Attrs, h.prefix, a)
		return true
	})
	h.logs.mu.Lock()
	defer h.logs.mu.Unlock()
	h.logs.records = append(h.logs.records, rec)
	return nil
}

func (h *captureHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := &captureHandler{logs: h.logs, prefix: h.prefix, attrs: make(map[string]any, len(h.attrs)+len(attrs))}
	for k, v := range h.attrs {
		next.attrs[k] = v
	}
	for _, a := range attrs {
		addAttr(next.attrs, h.prefix, a)
	}
	return next
}

func (h *captureHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return &captureHandler{logs: h.logs, attrs: h.attrs, prefix: h.prefix + name + "."}
}

func addAttr(m map[string]any, prefix string, a slog.Attr) {
	v := a.Value.Resolve()
	if v.Kind() == slog.KindGroup {
		p := prefix
		if a.Key != "" {
			p += a.Key + "."
		}
		for _, sub := range v.Group() {
			addAttr(m, p, sub)
		}
		return
	}
	if a.Key == "" {
		return
	}
	m[prefix+a.Key] = v.Any()
}
