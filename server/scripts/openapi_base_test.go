package scripts_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// gitRepo is a throwaway repository the script under test runs in.
type gitRepo struct {
	t   *testing.T
	dir string
}

func newGitRepo(t *testing.T) gitRepo {
	t.Helper()
	r := gitRepo{t: t, dir: t.TempDir()}
	r.git("init", "--quiet", "--initial-branch=main")
	return r
}

// env is a clean git environment: no global or system configuration, no repository of the caller's.
func (r gitRepo) env(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") && !strings.HasPrefix(kv, "OPENAPI_BASE=") {
			env = append(env, kv)
		}
	}
	return append(append(env,
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
	), extra...)
}

func (r gitRepo) git(args ...string) string {
	r.t.Helper()
	//nolint:gosec // G204: git with the test's own arguments, in a temporary repository
	cmd := exec.CommandContext(r.t.Context(), "git", args...)
	cmd.Dir, cmd.Env = r.dir, r.env()
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the contract with the content and commits it, returning the commit.
func (r gitRepo) commit(content string) string {
	r.t.Helper()
	r.write(content)
	r.git("add", "-A")
	r.git("commit", "--quiet", "--allow-empty", "-m", content)
	return r.git("rev-parse", "HEAD")
}

func (r gitRepo) write(content string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Join(r.dir, "api"), 0o750); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.dir, "api", "openapi.yaml"), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

// base runs openapi-base.sh in the repository with the extra environment.
func (r gitRepo) base(env ...string) string {
	r.t.Helper()
	script, err := filepath.Abs("openapi-base.sh")
	if err != nil {
		r.t.Fatal(err)
	}
	//nolint:gosec // G204: the script under test, run on a temporary repository
	cmd := exec.CommandContext(r.t.Context(), "bash", script, "api/openapi.yaml")
	cmd.Dir, cmd.Env = r.dir, r.env(env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("openapi-base.sh: %v: %s", err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestOpenAPIBase(t *testing.T) {
	t.Run("no commit yet: nothing to compare with", func(t *testing.T) {
		if got := newGitRepo(t).base(); got != "" {
			t.Errorf("base %q, want none", got)
		}
	})
	t.Run("on main, committed: the commit before the last", func(t *testing.T) {
		r := newGitRepo(t)
		first := r.commit("v1")
		if got := r.base(); got != "" {
			t.Errorf("first commit: base %q, want none (no parent)", got)
		}
		r.commit("v2")
		if got := r.base(); got != first {
			t.Errorf("base %q, want the parent %s", got, first)
		}
	})
	t.Run("on main with the contract changed but not committed: HEAD", func(t *testing.T) {
		r := newGitRepo(t)
		r.commit("v1")
		head := r.commit("v2")
		r.write("v3")
		if got := r.base(); got != head {
			t.Errorf("base %q, want HEAD %s", got, head)
		}
	})
	t.Run("on main ahead of origin/main: the published commit", func(t *testing.T) {
		r := newGitRepo(t)
		r.commit("v1")
		published := r.commit("v2")
		r.git("update-ref", "refs/remotes/origin/main", published)
		r.commit("v3")
		r.commit("v4")
		if got := r.base(); got != published {
			t.Errorf("base %q, want origin/main %s", got, published)
		}
	})
	t.Run("on a branch: where it left main", func(t *testing.T) {
		r := newGitRepo(t)
		fork := r.commit("v1")
		r.git("checkout", "--quiet", "-b", "feature")
		r.commit("v2")
		r.commit("v3")
		r.git("checkout", "--quiet", "main")
		r.commit("v1b")
		r.git("checkout", "--quiet", "feature")
		if got := r.base(); got != fork {
			t.Errorf("base %q, want the fork point %s", got, fork)
		}
	})
	t.Run("in CI on a push to main: the commit the push replaced", func(t *testing.T) {
		r := newGitRepo(t)
		before := r.commit("v1")
		r.commit("v2")
		r.commit("v3")
		if got := r.base("OPENAPI_BASE=" + before); got != before {
			t.Errorf("base %q, want OPENAPI_BASE %s", got, before)
		}
		// A new branch's push replaces no commit: the all-zero id falls through to the parent.
		parent := r.git("rev-parse", "HEAD^")
		if got := r.base("OPENAPI_BASE=" + strings.Repeat("0", 40)); got != parent {
			t.Errorf("zero OPENAPI_BASE: base %q, want the parent %s", got, parent)
		}
	})
	t.Run("only origin/main, on a branch: where it left origin/main", func(t *testing.T) {
		r := newGitRepo(t)
		fork := r.commit("v1")
		r.git("update-ref", "refs/remotes/origin/main", fork)
		r.git("checkout", "--quiet", "-b", "feature")
		r.git("branch", "--quiet", "-D", "main")
		r.commit("v2")
		if got := r.base(); got != fork {
			t.Errorf("base %q, want origin/main %s", got, fork)
		}
	})
}

func TestOpenAPIBaseUsage(t *testing.T) {
	err := exec.CommandContext(t.Context(), "bash", "openapi-base.sh").Run()
	if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 2 {
		t.Errorf("no argument: %v, want exit 2", err)
	}
}
