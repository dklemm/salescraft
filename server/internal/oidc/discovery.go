package oidc

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	gooidc "github.com/coreos/go-oidc/v3/oidc"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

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
	// ErrInsecureEndpoint: the discovery document names an endpoint that is no https URL (OpenID Connect
	// Discovery 1.0 §3). It is wrapped in ErrIssuerUnreachable: such a document is not used at all.
	ErrInsecureEndpoint = errors.New("oidc: the discovery document names an endpoint that is no https URL")
)

// MismatchError is ErrIssuerMismatch with the issuer the document names.
type MismatchError struct {
	Discovered string
}

func (e *MismatchError) Error() string {
	return fmt.Sprintf("%v: %q", ErrIssuerMismatch, e.Discovered)
}

func (*MismatchError) Unwrap() error { return ErrIssuerMismatch }

// InsecureEndpointError is ErrInsecureEndpoint with the document's field that names the endpoint.
type InsecureEndpointError struct {
	Field string
}

func (e *InsecureEndpointError) Error() string {
	return fmt.Sprintf("%v: %s", ErrInsecureEndpoint, e.Field)
}

func (*InsecureEndpointError) Unwrap() error { return ErrInsecureEndpoint }

// Discovery reads providers' discovery documents (OpenID Connect Discovery 1.0) through go-oidc, with
// the public-address client (publicfetch), and keeps each provider it read for DiscoveryMaxAge. A
// failed discovery is not kept. Each read is a span (oidc.discovery).
type Discovery struct {
	client *http.Client
	now    func() time.Time
	tracer trace.Tracer

	mu    sync.Mutex
	cache map[string]cachedProvider
}

type cachedProvider struct {
	provider *gooidc.Provider
	expires  time.Time
}

// NewDiscovery is a Discovery whose fetches use a client with the options (publicfetch.NewClient),
// dated by now (nil: time.Now) and traced by tracer.
func NewDiscovery(now func() time.Time, tracer trace.Tracer, opts ...publicfetch.Option) *Discovery {
	if now == nil {
		now = time.Now
	}
	return &Discovery{client: publicfetch.NewClient(MaxDocument, opts...), now: now, tracer: tracer, cache: map[string]cachedProvider{}}
}

// Provider is the provider at issuer, from the cache when it was read within DiscoveryMaxAge. A
// document that names another issuer is a *MismatchError (ErrIssuerMismatch); any other failure is
// ErrIssuerUnreachable, wrapping what went wrong (ErrInsecureEndpoint for a document whose
// authorization, token or keys endpoint is no https URL, an *InsecureEndpointError).
func (d *Discovery) Provider(ctx context.Context, issuer string) (*gooidc.Provider, error) {
	now := d.now()
	d.mu.Lock()
	c, ok := d.cache[issuer]
	d.mu.Unlock()
	if ok && now.Before(c.expires) {
		return c.provider, nil
	}
	ctx, span := d.tracer.Start(ctx, "oidc.discovery", trace.WithAttributes(attribute.String("oidc.issuer", issuer)))
	defer span.End()
	ctx, cancel := context.WithTimeout(ctx, publicfetch.Timeout)
	defer cancel()
	p, err := gooidc.NewProvider(gooidc.ClientContext(ctx, d.client), issuer)
	if mismatch, ok := errors.AsType[*gooidc.IssuerMismatchError](err); ok {
		span.SetStatus(codes.Error, "the document names another issuer")
		return nil, &MismatchError{Discovered: mismatch.Discovered}
	}
	if err != nil {
		span.SetStatus(codes.Error, "unreachable")
		return nil, fmt.Errorf("%w: %w", ErrIssuerUnreachable, err)
	}
	if err := checkEndpoints(p); err != nil {
		span.SetStatus(codes.Error, "an endpoint is no https URL")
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

// checkEndpoints refuses a document whose authorization, token or keys endpoint is no https URL
// (OpenID Connect Discovery 1.0 §3 requires https): the browser is sent to the first, and the code
// exchange with the client secret and the keys that vouch for ID tokens must not go in clear.
func checkEndpoints(p *gooidc.Provider) error {
	var doc struct {
		Authorization string `json:"authorization_endpoint"`
		Token         string `json:"token_endpoint"`
		Keys          string `json:"jwks_uri"`
	}
	if err := p.Claims(&doc); err != nil {
		return fmt.Errorf("read the endpoints: %w", err)
	}
	for _, e := range []struct{ name, url string }{
		{"authorization_endpoint", doc.Authorization}, {"token_endpoint", doc.Token}, {"jwks_uri", doc.Keys},
	} {
		if !httpsURL(e.url) {
			return &InsecureEndpointError{Field: e.name}
		}
	}
	return nil
}

// httpsURL reports whether s is an absolute https URL with a host and no user information.
func httpsURL(s string) bool {
	if !strings.HasPrefix(s, "https://") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Opaque == ""
}
