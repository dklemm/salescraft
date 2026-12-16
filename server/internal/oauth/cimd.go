package oauth

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
)

// The limits of reading a Client ID Metadata Document (docs/SPEC.md R-3.13.13): the documents are
// fetched from addresses a client names, so the server bounds what each fetch may cost it.
const (
	FetchTimeout   = 5 * time.Second
	MaxDocument    = 16 << 10
	DocumentMaxAge = 24 * time.Hour
	// maxCached is how many documents the cache holds; past it, it starts afresh.
	maxCached = 1024
)

// ClientMetadata is what crmd reads of a client: its name as it told it, and its redirect URIs.
type ClientMetadata struct {
	ClientID     string
	Name         string
	RedirectURIs []string
}

// ErrClientMetadata is a Client ID Metadata Document that cannot be used: unreachable, refused, too
// large, not JSON, or breaking the rules (its client_id not its own URL, no valid redirect URIs).
var ErrClientMetadata = errors.New("oauth: client metadata document")

// IsMetadataURL reports whether a client_id names a Client ID Metadata Document: an https URL.
func IsMetadataURL(clientID string) bool { return strings.HasPrefix(clientID, "https://") }

// CheckMetadataURL reports why a client_id is no URL a metadata document may be fetched from, or "":
// https, a host, a path, no fragment, no user information, no dot segments, at most MaxURL bytes.
func CheckMetadataURL(clientID string) string {
	if len(clientID) > MaxURL {
		return "the client_id is longer than 2048 characters"
	}
	u, err := url.Parse(clientID)
	switch {
	case err != nil || u.Scheme != "https" || u.Hostname() == "":
		return "the client_id is no https URL"
	case u.User != nil || u.Fragment != "" || strings.Contains(clientID, "#"):
		return "the client_id URL has user information or a fragment"
	case u.Path == "" || u.Path == "/":
		return "the client_id URL has no path"
	}
	for seg := range strings.SplitSeq(u.Path, "/") {
		if seg == "." || seg == ".." {
			return "the client_id URL has dot segments"
		}
	}
	return ""
}

// Fetcher reads Client ID Metadata Documents: over https only, from public addresses only (checked
// on the address it connects to, so a name that resolves to a private one is refused too), without
// redirects or proxies, within FetchTimeout and MaxDocument, and keeps each document it read for
// DocumentMaxAge.
type Fetcher struct {
	client *http.Client
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]cached
}

type cached struct {
	meta    ClientMetadata
	expires time.Time
}

// FetcherOption configures a Fetcher.
type FetcherOption func(*fetcherConfig)

type fetcherConfig struct {
	allow func(netip.Addr) bool
	tls   *tls.Config
	now   func() time.Time
}

// WithAddressCheck replaces the check of the address a fetch connects to (PublicAddress): tests that
// serve documents on the loopback address allow it.
func WithAddressCheck(allow func(netip.Addr) bool) FetcherOption {
	return func(c *fetcherConfig) { c.allow = allow }
}

// WithTLSConfig sets the TLS configuration of the fetches: tests trust their own server's certificate.
func WithTLSConfig(cfg *tls.Config) FetcherOption { return func(c *fetcherConfig) { c.tls = cfg } }

// WithFetchClock sets the clock the cache expires by (nil: time.Now).
func WithFetchClock(now func() time.Time) FetcherOption {
	return func(c *fetcherConfig) { c.now = now }
}

// NewFetcher is a Fetcher that connects to public addresses only, unless an option says otherwise.
func NewFetcher(opts ...FetcherOption) *Fetcher {
	cfg := fetcherConfig{allow: PublicAddress, now: time.Now}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.now == nil {
		cfg.now = time.Now
	}
	dialer := &net.Dialer{
		Timeout: FetchTimeout,
		// The address is checked as it is connected to: after the name was resolved, so no answer of
		// the name's DNS reaches a private address.
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !cfg.allow(ap.Addr().Unmap()) {
				return errPrivateAddress
			}
			return nil
		},
	}
	transport := &http.Transport{
		Proxy: nil, DialContext: dialer.DialContext, TLSClientConfig: cfg.tls, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: FetchTimeout, ResponseHeaderTimeout: FetchTimeout, MaxIdleConns: 10, IdleConnTimeout: time.Minute,
	}
	return &Fetcher{
		client: &http.Client{
			Transport: transport, Timeout: FetchTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now: cfg.now, cache: map[string]cached{},
	}
}

var errPrivateAddress = errors.New("the address is not public")

// specialPrefixes are the address blocks that are not public besides those netip names (private,
// loopback, link-local, multicast, unspecified): shared address space, benchmarking, documentation,
// the IETF's protocol assignments, 6to4 relays, NAT64 and discard prefixes, and the reserved range.
var specialPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
		"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "255.255.255.255/32",
		"64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fc00::/7",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// PublicAddress reports whether an address is a public unicast one: not private, loopback,
// link-local, multicast, unspecified, nor in a special-purpose block.
func PublicAddress(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsMulticast() {
		return false
	}
	for _, p := range specialPrefixes {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

// document is the part of a Client ID Metadata Document crmd reads.
type document struct {
	ClientID                string   `json:"client_id"`
	ClientName              string   `json:"client_name"`
	RedirectURIs            []string `json:"redirect_uris"`
	TokenEndpointAuthMethod string   `json:"token_endpoint_auth_method"`
}

// Fetch reads the client's metadata document at clientID (CheckMetadataURL), from the cache when it
// was read within DocumentMaxAge. Every failure is ErrClientMetadata, with what went wrong.
func (f *Fetcher) Fetch(ctx context.Context, clientID string) (ClientMetadata, error) {
	if why := CheckMetadataURL(clientID); why != "" {
		return ClientMetadata{}, fmt.Errorf("%w: %s", ErrClientMetadata, why)
	}
	now := f.now()
	f.mu.Lock()
	c, ok := f.cache[clientID]
	f.mu.Unlock()
	if ok && now.Before(c.expires) {
		return c.meta, nil
	}
	meta, err := f.fetch(ctx, clientID)
	if err != nil {
		return ClientMetadata{}, err
	}
	f.mu.Lock()
	if len(f.cache) >= maxCached {
		f.cache = map[string]cached{}
	}
	f.cache[clientID] = cached{meta: meta, expires: now.Add(DocumentMaxAge)}
	f.mu.Unlock()
	return meta, nil
}

func (f *Fetcher) fetch(ctx context.Context, clientID string) (ClientMetadata, error) {
	ctx, cancel := context.WithTimeout(ctx, FetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, clientID, http.NoBody)
	if err != nil {
		return ClientMetadata{}, fmt.Errorf("%w: %w", ErrClientMetadata, err)
	}
	req.Header.Set("Accept", "application/json")
	resp, err := f.client.Do(req)
	if err != nil {
		return ClientMetadata{}, fmt.Errorf("%w: fetch: %w", ErrClientMetadata, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ClientMetadata{}, fmt.Errorf("%w: answered %d", ErrClientMetadata, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxDocument+1))
	if err != nil {
		return ClientMetadata{}, fmt.Errorf("%w: read: %w", ErrClientMetadata, err)
	}
	if len(body) > MaxDocument {
		return ClientMetadata{}, fmt.Errorf("%w: larger than %d bytes", ErrClientMetadata, MaxDocument)
	}
	return ParseDocument(clientID, body)
}

// ParseDocument reads a Client ID Metadata Document fetched from clientID: its client_id must be that
// URL, its redirect URIs 1 to MaxRedirectURIs valid ones (CheckRedirectURI), and its client a public
// one (no token endpoint authentication but "none"). A missing name is the URL's host.
func ParseDocument(clientID string, body []byte) (ClientMetadata, error) {
	var d document
	if err := json.Unmarshal(body, &d); err != nil {
		return ClientMetadata{}, fmt.Errorf("%w: not a JSON object: %w", ErrClientMetadata, err)
	}
	if d.ClientID != clientID {
		return ClientMetadata{}, fmt.Errorf("%w: its client_id is not the URL it was fetched from", ErrClientMetadata)
	}
	if d.TokenEndpointAuthMethod != "" && d.TokenEndpointAuthMethod != "none" {
		return ClientMetadata{}, fmt.Errorf("%w: only public clients (token_endpoint_auth_method none) can connect", ErrClientMetadata)
	}
	if len(d.RedirectURIs) == 0 || len(d.RedirectURIs) > MaxRedirectURIs {
		return ClientMetadata{}, fmt.Errorf("%w: it lists %d redirect URIs, not 1 to %d", ErrClientMetadata, len(d.RedirectURIs), MaxRedirectURIs)
	}
	for _, r := range d.RedirectURIs {
		if why := CheckRedirectURI(r); why != "" {
			return ClientMetadata{}, fmt.Errorf("%w: %s", ErrClientMetadata, why)
		}
	}
	u, _ := url.Parse(clientID) // checked by CheckMetadataURL
	return ClientMetadata{ClientID: clientID, Name: clientName(d.ClientName, u.Host), RedirectURIs: d.RedirectURIs}, nil
}

// MaxClientName is the longest client name kept; a longer one is cut.
const MaxClientName = 200

// clientName is the name a client gave, cleaned (cleanName), or the fallback cleaned the same way
// when that leaves nothing.
func clientName(name, fallback string) string {
	if n := cleanName(name); n != "" {
		return n
	}
	return cleanName(fallback)
}

// cleanName is s as valid UTF-8 without control characters, trimmed and cut to MaxClientName
// characters.
func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		// Invalid UTF-8 arrives here as utf8.RuneError, which is dropped like a control character.
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if runes := []rune(s); len(runes) > MaxClientName {
		s = strings.TrimSpace(string(runes[:MaxClientName]))
	}
	return s
}
