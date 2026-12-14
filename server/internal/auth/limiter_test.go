package auth_test

import (
	"slices"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/auth"
)

// A Limiter allows Max events per key within the window, keys apart, and again once the window ends.
func TestLimiter(t *testing.T) {
	c := newClock()
	l := auth.NewLimiter(auth.Limit{Max: 2, Window: time.Minute}, c.Now)
	got := []bool{l.Allow("a"), l.Allow("a"), l.Allow("a"), l.Allow("b")}
	if want := []bool{true, true, false, true}; !slices.Equal(got, want) {
		t.Errorf("allowed %v, want %v", got, want)
	}
	c.Advance(time.Minute)
	if !l.Allow("a") {
		t.Error("refused after the window ended")
	}
}
