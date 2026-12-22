package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"

	"github.com/chaordic-io/crm/server/internal/publicfetch"
)

// Limits of reading a provider's documents (docs/proposals/auth.md §3.3 item 6).
const (
	// MaxDocument is the largest discovery document or key set read: real ones take a few KiB.
	MaxDocument = 64 << 10
	// DiscoveryMaxAge is how long a provider's discovery is kept in memory.
	DiscoveryMaxAge = time.Hour
	// maxCached is how many providers the cache holds; past it, it starts afresh.
	maxCached = 1024
)

// The ways a discovery fails, for the commands to answer (oidc_provider.set).
var (
	// ErrIssuerMismatch: the discovery document names another issuer than the one asked for.
	ErrIssuerMismatch = errors.New("oidc: the discovery document names another issuer")
	// ErrIssuerUnreachable: the discovery document could not be read (or is on an address crmd may not
	// reach), or is none.
	ErrIssuerUnreachable = errors.New("oidc: the discovery document could not be read")
)

// MismatchError is ErrIssuerMismatch with the issuer the document names.
type MismatchError struct {
	Discovered string
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("%v: %q", ErrIssuerMismatch, e.Discovered)
}

func (*MismatchError) Unwrap() error { return ErrIssuerMismatch }

// Discovery reads providers' discovery documents (OpenID Connect Discovery 1.0) through go-oidc, with
// the public-address client (publicfetch), and keeps each provider it read for DiscoveryMaxAge. A
// failed discovery is not kept.
type Discovery struct {
	client *http.Client
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]cachedProvider
}

type cachedProvider struct {
	provider *gooidc.Provider
	expires  time.Time
}

// NewDiscovery is a Discovery whose fetches use a client with the options (publicfetch.NewClient),
// dated by now (nil: time.Now).
func NewDiscovery(now func() time.Time, opts ...publicfetch.Option) *Discovery {
	if now == nil {
		now = time.Now
	}
	return &Discovery{client: publicfetch.NewClient(MaxDocument, opts...), now: now, cache: map[string]cachedProvider{}}
}

// Provider is the provider at issuer, from the cache when it was read within DiscoveryMaxAge. A
// document that names another issuer is a *MismatchError (ErrIssuerMismatch); any other failure is
// ErrIssuerUnreachable, wrapping what went wrong.
func (d *Discovery) Provider(ctx context.Context, issuer string) (*gooidc.Provider, error) {
	now := d.now()
	d.mu.Lock()
	c, ok := d.cache[issuer]
	d.mu.Unlock()
	if ok && now.Before(c.expires) {
		return c.provider, nil
	}
	ctx, cancel := context.WithTimeout(ctx, publicfetch.Timeout)
	defer cancel()
	p, err := gooidc.NewProvider(gooidc.ClientContext(ctx, d.client), issuer)
	if mismatch, ok := errors.AsType[*gooidc.IssuerMismatchError](err); ok {
		return nil, &MismatchError{Discovered: mismatch.Discovered}
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrIssuerUnreachable, err)
	}
	d.mu.Lock()
	if len(d.cache) >= maxCached {
		d.cache = map[string]cachedProvider{}
	}
	d.cache[issuer] = cachedProvider{provider: p, expires: now.Add(DiscoveryMaxAge)}
	d.mu.Unlock()
	return p, nil
}
