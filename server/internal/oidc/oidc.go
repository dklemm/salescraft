// Package oidc is sign-in with a workspace's OpenID Connect provider (docs/SPEC.md §2, §4.5;
// docs/proposals/auth.md): each workspace signs in either with its passwords or with its one
// provider, never both. This part holds the provider's settings: the commands that set and remove
// them (oidc_provider.set, oidc_provider.remove; permission members), the query that reads them
// without the client secret, the sealing of that secret, and the discovery of a provider through
// go-oidc over the public-address client (publicfetch).
package oidc

import (
	"time"

	"github.com/chaordic-io/crm/server/internal/publicfetch"
)

// The sign-in modes of a workspace (workspaces.sign_in_mode).
const (
	ModePassword = "password"
	ModeOIDC     = "oidc"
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
	// Now is the clock the discovery cache expires by; time.Now when nil.
	Now func() time.Time
}

// Service seals the providers' client secrets and discovers providers.
type Service struct {
	sealer    *Sealer
	discovery *Discovery
	// privateIssuers is CRM_OIDC_PRIVATE_ISSUERS=on, for the refusal to say which addresses are reached.
	privateIssuers bool
}

// New is the service.
func New(cfg *Config) *Service {
	var opts []publicfetch.Option
	if cfg.PrivateIssuers {
		opts = append(opts, publicfetch.WithPrivateAddresses())
	}
	return &Service{
		sealer: NewSealer(cfg.SessionKey, ClientSecretInfo), discovery: NewDiscovery(cfg.Now, append(opts, cfg.Client...)...),
		privateIssuers: cfg.PrivateIssuers,
	}
}

// Discovery is the service's discovery, with its cache.
func (s *Service) Discovery() *Discovery { return s.discovery }
