package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// HeaderAuthorization carries a bearer token (RFC 6750 §2.1).
const HeaderAuthorization = "Authorization"

// maxBearerLen bounds the Authorization header a token is read from: longer is no token of ours.
const maxBearerLen = 512

// Bearer is one kind of bearer token: the prefix its tokens start with (crmc_ for capture tokens), the
// verifier that finds the actor a token of the request's workspace runs as, and the rate one credential
// may send requests at.
type Bearer struct {
	Prefix string
	// Verify answers the actor of the token in the workspace, command.ErrUnauthenticated for one that is
	// unknown there, revoked or expired.
	Verify func(ctx context.Context, ws uuid.UUID, token string) (command.Actor, error)
	// Rate is how many requests one credential may send; the zero value is unlimited.
	Rate Rate
}

// Rate is a steady rate of requests per minute with a burst: a token bucket of Burst requests, refilled
// at PerMinute a minute.
type Rate struct {
	PerMinute int
	Burst     int
}

// ErrTooManyRequests is a credential that sent more requests than its Rate allows.
var ErrTooManyRequests = &command.Error{Kind: command.KindRateLimited, Code: "too_many_attempts", Detail: "too many requests with this token; try again after the seconds Retry-After gives"}

// ParseBearer reads the token of an Authorization header that is `Bearer <token>` (the scheme in any
// case, one or more spaces, a token of RFC 6750's b64token characters). Anything else is no token.
func ParseBearer(header string) (string, bool) {
	if len(header) > maxBearerLen {
		return "", false
	}
	scheme, rest, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token := strings.TrimLeft(rest, " ")
	if token == "" {
		return "", false
	}
	// "=" pads only the end, after at least one other character.
	padding := len(strings.TrimRight(token, "="))
	if padding == 0 {
		return "", false
	}
	for i := range len(token) {
		if !b64tokenChar(token[i], i >= padding) {
			return "", false
		}
	}
	return token, true
}

// b64tokenChar reports whether c may appear in an RFC 6750 b64token: ALPHA / DIGIT / "-" / "." / "_" /
// "~" / "+" / "/", and "=" in the padding at the end only (trailing).
func b64tokenChar(c byte, trailing bool) bool {
	switch {
	case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		return true
	case c == '-' || c == '.' || c == '_' || c == '~' || c == '+' || c == '/':
		return true
	case c == '=':
		return trailing
	}
	return false
}

// WithBearers is the authenticator chain of the command routes: a request with an Authorization header
// is authenticated by its bearer token alone, by the Bearer whose prefix the token has (an unknown
// prefix, a malformed header or a token its verifier refuses is 401 unauthenticated, one answer for
// each), needs no CSRF token and is never authenticated by its cookies; a request without one goes to
// next (the session cookie). A credential over its Rate is 429 too_many_attempts with Retry-After;
// only tokens that verify count toward it, so no one without the token uses it up. now is the clock
// the rates read (nil: time.Now).
func WithBearers(next Authenticator, now func() time.Time, bearers ...Bearer) Authenticator {
	if now == nil {
		now = time.Now
	}
	limits := make([]*buckets, len(bearers))
	for i := range bearers {
		if bearers[i].Rate.PerMinute > 0 {
			limits[i] = newBuckets(bearers[i].Rate, now)
		}
	}
	return func(r *http.Request) (command.Actor, error) {
		values := r.Header.Values(HeaderAuthorization)
		if len(values) == 0 {
			return next(r)
		}
		ws, ok := WorkspaceFrom(r.Context())
		if !ok || len(values) != 1 {
			return command.Actor{}, command.ErrUnauthenticated
		}
		token, ok := ParseBearer(values[0])
		if !ok {
			return command.Actor{}, command.ErrUnauthenticated
		}
		for i := range bearers {
			b := &bearers[i]
			if b.Prefix == "" || !strings.HasPrefix(token, b.Prefix) {
				continue
			}
			actor, err := b.Verify(r.Context(), ws, token)
			if err != nil {
				return command.Actor{}, err
			}
			if limits[i] != nil {
				if wait, allowed := limits[i].take(ws.String() + "/" + actor.ID.String()); !allowed {
					return command.Actor{}, &RetryAfterError{Err: ErrTooManyRequests, After: wait}
				}
			}
			return actor, nil
		}
		return command.Actor{}, command.ErrUnauthenticated
	}
}

// RetryAfterError is an expected outcome the client may retry after a while: answered as Err, with a
// Retry-After header of After rounded up to whole seconds (at least 1).
type RetryAfterError struct {
	Err   *command.Error
	After time.Duration
}

func (e *RetryAfterError) Error() string { return e.Err.Error() }

// Unwrap is the outcome, for errors.Is and errors.As.
func (e *RetryAfterError) Unwrap() error { return e.Err }

// retryAfterSeconds is the Retry-After value of err, if it is a RetryAfterError.
func retryAfterSeconds(err error) (string, bool) {
	ra, ok := errors.AsType[*RetryAfterError](err)
	if !ok {
		return "", false
	}
	secs := max(int(math.Ceil(ra.After.Seconds())), 1)
	return strconv.Itoa(secs), true
}

// buckets are token buckets per key, kept in the process's memory: crmd is one process per deployment
// (docs/SPEC.md §4.6), and a restart forgetting them costs nothing a caller could not get by waiting.
type buckets struct {
	rate  Rate
	now   func() time.Time
	mu    sync.Mutex
	byKey map[string]*bucket
	prune time.Time
}

type bucket struct {
	tokens float64
	at     time.Time
}

func newBuckets(r Rate, now func() time.Time) *buckets {
	if r.Burst < 1 {
		r.Burst = 1
	}
	return &buckets{rate: r, now: now, byKey: map[string]*bucket{}}
}

// perSecond is the refill rate.
func (b *buckets) perSecond() float64 { return float64(b.rate.PerMinute) / 60 }

// take spends one request of the key's bucket: allowed, or how long until the next one is.
func (b *buckets) take(key string) (time.Duration, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	b.pruneFull(now)
	k, ok := b.byKey[key]
	if !ok {
		k = &bucket{tokens: float64(b.rate.Burst), at: now}
		b.byKey[key] = k
	}
	if elapsed := now.Sub(k.at).Seconds(); elapsed > 0 {
		k.tokens = math.Min(float64(b.rate.Burst), k.tokens+elapsed*b.perSecond())
	}
	k.at = now
	if k.tokens >= 1 {
		k.tokens--
		return 0, true
	}
	return time.Duration((1 - k.tokens) / b.perSecond() * float64(time.Second)), false
}

// pruneFull drops, at most once a minute, the buckets that have filled up again: a key seen again
// starts full, as it would have been.
func (b *buckets) pruneFull(now time.Time) {
	if now.Sub(b.prune) < time.Minute {
		return
	}
	b.prune = now
	full := time.Duration(float64(b.rate.Burst) / b.perSecond() * float64(time.Second))
	for key, k := range b.byKey {
		if now.Sub(k.at) >= full {
			delete(b.byKey, key)
		}
	}
}
