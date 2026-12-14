package testutil

import (
	"context"
	"strings"

	"github.com/testcontainers/testcontainers-go"
)

// startAttempts bounds how often a container start is tried when its published port clashes.
const startAttempts = 3

// portClash reports whether a container failed to start because the host port Docker picked for a
// published port was taken by the time it was bound. Rootless Docker picks the port in its own
// network namespace and rootlesskit binds it on the host afterwards, so another process can take it in
// between ("rootlessport listen tcp 0.0.0.0:37919: bind: address already in use"). Starting again
// picks another port.
func portClash(err error) bool {
	return err != nil && strings.Contains(err.Error(), "address already in use")
}

// runContainer starts a container with start, again (at most startAttempts times in all) while the
// start fails with a port clash. Any other error, or the last attempt's, is returned as it is, with the
// container for the caller to clean up.
//
// discard removes the container of a failed attempt before the next; pass nil for a container shared
// by name (WithReuseByName). Test binaries of other packages may have found and started that container
// in the meantime, so removing it would pull it from under them; the next attempt finds it by name
// instead and starts it again, which picks another port.
func runContainer[C testcontainers.Container](ctx context.Context, start func(context.Context) (C, error), discard func(C)) (C, error) {
	for attempt := 1; ; attempt++ {
		ctr, err := start(ctx)
		if !portClash(err) || attempt == startAttempts || ctx.Err() != nil {
			return ctr, err
		}
		if discard != nil {
			discard(ctr)
		}
	}
}

// terminate removes a container of its own (not shared by name), best effort: one that cannot be
// removed now is removed with the test run's others.
func terminate[C testcontainers.Container](ctr C) {
	_ = testcontainers.TerminateContainer(ctr)
}
