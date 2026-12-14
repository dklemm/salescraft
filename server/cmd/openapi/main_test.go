package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWritesTheSpec(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run(nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "openapi: 3.1.0") {
		t.Fatalf("to stdout: exit %d, %q, %q", code, stdout.String(), stderr.String())
	}
	out := filepath.Join(t.TempDir(), "openapi.yaml")
	if code := run([]string{out}, &stdout, &stderr); code != 0 {
		t.Fatalf("to a file: exit %d, %q", code, stderr.String())
	}
	written, err := os.ReadFile(out) //nolint:gosec // the test's own temporary file
	if err != nil || !bytes.Equal(written, stdout.Bytes()) {
		t.Errorf("file %q (%v), want what stdout got", written, err)
	}
}

func TestFailures(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"a", "b"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "usage") {
		t.Errorf("two arguments: exit %d, %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{filepath.Join(t.TempDir(), "missing", "openapi.yaml")}, &stdout, &stderr); code != 1 || stderr.Len() == 0 {
		t.Errorf("unwritable file: exit %d, %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run(nil, failingWriter{}, &stderr); code != 1 || stderr.Len() == 0 {
		t.Errorf("failing stdout: exit %d, %q", code, stderr.String())
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, os.ErrClosed }
