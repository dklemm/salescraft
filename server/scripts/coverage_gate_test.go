// Package scripts_test tests the gate's shell scripts.
package scripts_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runGate(t *testing.T, output string, args ...string) (code int, out string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "test-output.txt")
	if err := os.WriteFile(file, []byte(output), 0o600); err != nil {
		t.Fatal(err)
	}
	//nolint:gosec // G204: the script under test, with a temp file and the test table's arguments
	cmd := exec.CommandContext(t.Context(), "bash", append([]string{"coverage-gate.sh", file}, args...)...)
	b, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0, string(b)
	case errors.As(err, &exit):
		return exit.ExitCode(), string(b)
	default:
		t.Fatalf("run coverage-gate.sh: %v", err)
		return 0, ""
	}
}

func TestCoverageGate(t *testing.T) {
	const (
		good      = "ok  \tgithub.com/x/a\t0.05s\tcoverage: 89.5% of statements\n"
		noTests   = "?   \tgithub.com/x/b\t[no test files]\n"
		noStmts   = "ok  \tgithub.com/x/c\t0.01s\tcoverage: [no statements]\n"
		low       = "ok  \tgithub.com/x/d\t0.05s\tcoverage: 79.9% of statements\n"
		untested  = "\tgithub.com/x/e\t\tcoverage: 0.0% of statements\n"
		failedRun = "--- FAIL: TestX (0.00s)\nFAIL\tgithub.com/x/f\t0.01s\n"
	)
	tests := []struct {
		name   string
		output string
		args   []string
		code   int
		want   string
	}{
		{"all above the minimum", good + noTests + noStmts, nil, 0, "3 packages"},
		{"below the minimum", good + low, nil, 1, "github.com/x/d at 79.9%, below 80%"},
		{"exactly the minimum", strings.Replace(good, "89.5", "80.0", 1), nil, 0, "1 packages"},
		{"code without tests", good + untested, nil, 1, "github.com/x/e has code and no tests"},
		{"a failing package", good + failedRun, nil, 1, "test failure: FAIL\tgithub.com/x/f"},
		{"no packages", "", nil, 1, "no packages"},
		{"custom minimum", good, []string{"90"}, 1, "below 90%"},
		{"bad minimum", good, []string{"ninety"}, 2, "must be a number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, out := runGate(t, tt.output, tt.args...)
			if code != tt.code || !strings.Contains(out, tt.want) {
				t.Errorf("exit %d, output %q; want exit %d and %q", code, out, tt.code, tt.want)
			}
		})
	}
}

func TestCoverageGateUsage(t *testing.T) {
	b, err := exec.CommandContext(t.Context(), "bash", "coverage-gate.sh").CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(b), "usage:") {
		t.Errorf("no arguments: %v %q", err, b)
	}
	code, out := runGate(t, "x", "1", "2")
	if code != 2 || !strings.Contains(out, "usage:") {
		t.Errorf("too many arguments: exit %d %q", code, out)
	}
}

func TestCoverageGateUnreadableFile(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "absent")
	b, err := exec.CommandContext(t.Context(), "bash", "coverage-gate.sh", absent).CombinedOutput() //nolint:gosec // G204: a temp path
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 || !strings.Contains(string(b), "cannot read") {
		t.Errorf("missing file: %v %q", err, b)
	}
}
