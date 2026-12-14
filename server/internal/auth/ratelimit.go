package auth

import (
	"sync"
	"time"
)

// Limit is how many events a key may have within a window.
type Limit struct {
	Max    int
	Window time.Duration
}

// The limits on sign-in and on password-reset requests (docs/SPEC.md §4.5). Kept in the process's
// memory: crmd runs as one process per deployment (docs/SPEC.md §4.6), and a restart forgetting them
// costs an attacker nothing they could not get by waiting one window.
var (
	// LoginPerIP counts every sign-in attempt from one client address.
	LoginPerIP = Limit{Max: 50, Window: 15 * time.Minute}
	// LoginPerEmail counts the failed sign-ins for one email address.
	LoginPerEmail = Limit{Max: 10, Window: 15 * time.Minute}
	// ResetPerIP counts the password-reset requests from one client address.
	ResetPerIP = Limit{Max: 20, Window: time.Hour}
	// ResetPerEmail counts the password-reset requests for one email address.
	ResetPerEmail = Limit{Max: 5, Window: time.Hour}
	// ClientErrorsPerIP counts the client error reports (POST /v1/client-errors) from one client
	// address, so no one can flood the logs with them.
	ClientErrorsPerIP = Limit{Max: 30, Window: 15 * time.Minute}
)

// Limiter counts events per key within a Limit, for limits kept outside the service (the client error
// reports).
type Limiter struct{ l *limiter }

// NewLimiter is a Limiter for l; now is the clock (time.Now outside tests).
func NewLimiter(l Limit, now func() time.Time) *Limiter { return &Limiter{l: newLimiter(l, now)} }

// Allow counts one event for the key and reports whether it was within the limit.
func (l *Limiter) Allow(key string) bool { return l.l.take(key) }

// limiter counts events per key in fixed windows: a key that reached Max is refused until its window,
// which starts at its first event, ends.
type limiter struct {
	limit Limit
	now   func() time.Time

	mu        sync.Mutex
	counts    map[string]*window
	lastPrune time.Time
}

type window struct {
	start time.Time
	n     int
}

func newLimiter(l Limit, now func() time.Time) *limiter {
	return &limiter{limit: l, now: now, counts: map[string]*window{}}
}

// current returns the key's live window, nil when it has none; the caller holds mu.
func (l *limiter) current(key string, now time.Time) *window {
	w, ok := l.counts[key]
	if !ok || now.Sub(w.start) >= l.limit.Window {
		return nil
	}
	return w
}

// take counts one event for the key and reports whether it was within the limit.
func (l *limiter) take(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	w := l.current(key, now)
	if w == nil {
		w = &window{start: now}
		l.counts[key] = w
	}
	if w.n >= l.limit.Max {
		return false
	}
	w.n++
	return true
}

// giveBack uncounts one event taken for the key in its current window (an attempt that turned out
// not to count, such as a sign-in that succeeded).
func (l *limiter) giveBack(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := l.current(key, l.now()); w != nil && w.n > 0 {
		w.n--
	}
}

// prune drops ended windows, at most once per window, so memory follows the rate of new keys.
func (l *limiter) prune(now time.Time) {
	if now.Sub(l.lastPrune) < l.limit.Window {
		return
	}
	l.lastPrune = now
	for k, w := range l.counts {
		if now.Sub(w.start) >= l.limit.Window {
			delete(l.counts, k)
		}
	}
}
