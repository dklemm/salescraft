// Package oidc is sign-in with a workspace's OpenID Connect provider (docs/SPEC.md §2, §4.5;
// docs/proposals/auth.md): each workspace signs in either with its passwords or with its one
// provider, never both. It holds the provider's settings (the commands that set and remove them,
// oidc_provider.set and oidc_provider.remove, permission members; the query that reads them without the
// client secret; the sealing of that secret), switching the workspace's mode (workspace.set_sign_in_mode,
// owners, and `crmd admin sign-in-mode`), the discovery of a provider through go-oidc over the
// public-address client (publicfetch), and the sign-in flow (Flow): the authorization code flow with
// PKCE, state and nonce, the ID token verified by go-oidc, the decision who gets in (Decide),
// membership.join for people who join on their first sign-in, and the acceptance of an invite through
// its one-time link (purpose accept_invite, invite.accept with the provider).
package oidc

import (
	"time"

	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/auth"
	"github.com/chaordic-io/crm/server/internal/publicfetch"
)

// The sign-in modes of a workspace (workspaces.sign_in_mode), as the auth service refuses passwords by.
const (
	ModePassword = auth.ModePassword
	ModeOIDC     = auth.ModeOIDC
)

// CallbackPath is where a provider sends the browser back to, on the workspace's origin: the redirect
// URI to register at the provider.
const CallbackPath = "/v1/auth/oidc/callback"

// Config is what the service needs.
type Config struct {
	// SessionKey is CRM_SESSION_KEY: the client secrets are sealed under a key derived from it.
	SessionKey []byte
	// PrivateIssuers is CRM_OIDC_PRIVATE_ISSUERS=on: providers on private addresses may be reached.
	PrivateIssuers bool
	// Client adds options to the client discovery fetches with (tests: trust a test server, allow the
	// loopback address).
	Client []publicfetch.Option
	// Now is the clock the discovery cache, the key sets and the sign-in flow's state cookie expire by;
	// time.Now when nil.
	Now func() time.Time
	// TracerProvider traces discovery, the code exchange and the ID token's verification; none when nil.
	TracerProvider trace.TracerProvider
}

// Service seals the providers' client secrets and the sign-in flow's state, discovers providers and
// keeps their keys.
type Service struct {
	sealer    *Sealer
	state     *Sealer
	discovery *Discovery
	keys      *keyCache
	tracer    trace.Tracer
	now       func() time.Time
	// privateIssuers is CRM_OIDC_PRIVATE_ISSUERS=on, for the refusal to say which addresses are reached.
	privateIssuers bool
}

// New is the service.
func New(cfg *Config) *Service {
	var opts []publicfetch.Option
	if cfg.PrivateIssuers {
		opts = append(opts, publicfetch.WithPrivateAddresses())
	}
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	tp := cfg.TracerProvider
	if tp == nil {
		tp = noop.NewTracerProvider()
	}
	tracer := tp.Tracer("github.com/chaordic-io/crm/server/internal/oidc")
	d := NewDiscovery(now, tracer, append(opts, cfg.Client...)...)
	return &Service{
		sealer: NewSealer(cfg.SessionKey, ClientSecretInfo), state: NewSealer(cfg.SessionKey, StateInfo),
		discovery: d, keys: newKeyCache(d.client, now, tracer), tracer: tracer, now: now,
		privateIssuers: cfg.PrivateIssuers,
	}
}

// Discovery is the service's discovery, with its cache.
func (s *Service) Discovery() *Discovery { return s.discovery }
