package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/testcontainers/testcontainers-go"
)

// Regression: TestSMTPMailerSTARTTLSAndAuth failed once with "rootlessport listen tcp
// 0.0.0.0:37919: bind: address already in use" (the host port rootless Docker picked was taken before
// it was bound). A start that clashes on its port is tried again with a new port; other failures are
// not, and the tries are bounded.
func TestRunContainerRetriesPortClashes(t *testing.T) {
	clash := errors.New(`generic container: start container: container start: Error response from daemon: rootlessport listen tcp 0.0.0.0:37919: bind: address already in use`)
	other := errors.New("pull access denied")
	for _, tt := range []struct {
		name    string
		results []error
		calls   int
		want    error
	}{
		{"clash then start", []error{clash, nil}, 2, nil},
		{"two clashes then start", []error{clash, clash, nil}, 3, nil},
		{"clashes every time", []error{clash, clash, clash, nil}, startAttempts, clash},
		{"another failure", []error{other, nil}, 1, other},
		{"no failure", []error{nil}, 1, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			_, err := runContainer(t.Context(), func(context.Context) (*testcontainers.DockerContainer, error) {
				err := tt.results[calls]
				calls++
				return nil, err
			}, nil)
			if !errors.Is(err, tt.want) || calls != tt.calls {
				t.Errorf("err %v after %d calls, want %v after %d", err, calls, tt.want, tt.calls)
			}
		})
	}
}

// A canceled start is not tried again.
func TestRunContainerStopsWhenCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	calls := 0
	_, err := runContainer(ctx, func(context.Context) (*testcontainers.DockerContainer, error) {
		calls++
		return nil, errors.New("bind: address already in use")
	}, nil)
	if err == nil || calls != 1 {
		t.Errorf("err %v after %d calls", err, calls)
	}
}

// Regression: a container shared by name (WithReuseByName) is never removed after a clashing start,
// since another package's test binary may have found and started it meanwhile; the next attempt
// starts it again. A container of its own is discarded before each new attempt.
func TestRunContainerKeepsSharedContainers(t *testing.T) {
	clash := errors.New("bind: address already in use")
	start := func(results ...error) func(context.Context) (*testcontainers.DockerContainer, error) {
		calls := 0
		return func(context.Context) (*testcontainers.DockerContainer, error) {
			err := results[calls]
			calls++
			return &testcontainers.DockerContainer{}, err
		}
	}
	// Shared: no discard is given, so nothing can remove it; the retry still happens.
	if _, err := runContainer(t.Context(), start(clash, nil), nil); err != nil {
		t.Errorf("shared container after a clash: %v", err)
	}
	discarded := 0
	if _, err := runContainer(t.Context(), start(clash, clash, nil), func(*testcontainers.DockerContainer) { discarded++ }); err != nil || discarded != 2 {
		t.Errorf("own container: err %v, discarded %d times, want 2", err, discarded)
	}
	// Nothing is discarded when the start succeeds or fails otherwise.
	discarded = 0
	_, _ = runContainer(t.Context(), start(errors.New("pull access denied")), func(*testcontainers.DockerContainer) { discarded++ })
	if discarded != 0 {
		t.Errorf("discarded %d times after a failure that is no clash", discarded)
	}
}
