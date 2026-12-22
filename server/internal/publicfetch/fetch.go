// Package publicfetch is the HTTP client crmd fetches with from addresses that someone other than the
// operator names: an MCP client's Client ID Metadata Document (docs/SPEC.md R-3.13.13) and a
// workspace's OpenID Connect provider (§4.5). Such a fetch is a server-side request forgery surface,
// so the client connects to public addresses only, checked on the address it connects to (a name that
// resolves to a private address is refused too), follows no redirects, uses no proxy, and bounds each
// fetch's time and the size of what it reads
// (docs/decisions/2026-12-16-client-id-metadata-documents-are-fetched-with-the-address-ch.md).
package publicfetch

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// Timeout bounds every fetch: connecting, the TLS handshake, the answer's head and reading its body.
const Timeout = 5 * time.Second

// ErrPrivateAddress is a connection refused because the address it would reach is not allowed.
var ErrPrivateAddress = errors.New("the address is not public")

// ErrTooLarge is an answer whose body is longer than the client's limit.
var ErrTooLarge = errors.New("the answer is too large")

// Option configures a client.
type Option func(*options)

type options struct {
	allow func(netip.Addr) bool
	tls   *tls.Config
}

// WithAddressCheck replaces the check of the address a fetch connects to (PublicAddress): tests that
// serve on the loopback address allow it.
func WithAddressCheck(allow func(netip.Addr) bool) Option {
	return func(o *options) { o.allow = allow }
}

// WithPrivateAddresses lets the client reach private addresses too (PrivateAddress), for an operator
// who allows them (CRM_OIDC_PRIVATE_ISSUERS=on).
func WithPrivateAddresses() Option { return WithAddressCheck(PrivateAddress) }

// WithTLSConfig sets the TLS configuration of the fetches: tests trust their own server's certificate.
func WithTLSConfig(cfg *tls.Config) Option { return func(o *options) { o.tls = cfg } }

// NewClient is a client that connects to public addresses only (unless an option says otherwise),
// follows no redirect (a redirect is answered as it is), uses no proxy, gives up after Timeout, and
// fails reading a body longer than maxBody bytes with ErrTooLarge.
func NewClient(maxBody int64, opts ...Option) *http.Client {
	o := options{allow: PublicAddress}
	for _, opt := range opts {
		opt(&o)
	}
	dialer := &net.Dialer{
		Timeout: Timeout,
		// The address is checked as it is connected to: after the name was resolved, so no answer of
		// the name's DNS reaches a private address.
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !o.allow(ap.Addr().Unmap()) {
				return ErrPrivateAddress
			}
			return nil
		},
	}
	transport := &http.Transport{
		Proxy: nil, DialContext: dialer.DialContext, TLSClientConfig: o.tls, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: Timeout, ResponseHeaderTimeout: Timeout, MaxIdleConns: 10, IdleConnTimeout: time.Minute,
	}
	return &http.Client{
		Transport: limited{next: transport, max: maxBody}, Timeout: Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// limited bounds the bodies of the answers its transport gets.
type limited struct {
	next http.RoundTripper
	max  int64
}

func (l limited) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := l.next.RoundTrip(r)
	if err != nil {
		return nil, err //nolint:wrapcheck // the transport's own error, as http.Client reports it
	}
	resp.Body = &limitedBody{body: resp.Body, left: l.max, max: l.max}
	return resp, nil
}

// limitedBody reads at most max bytes of body; one byte more is ErrTooLarge.
type limitedBody struct {
	body      io.ReadCloser
	left, max int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if b.left < 0 {
		return 0, fmt.Errorf("%w: larger than %d bytes", ErrTooLarge, b.max)
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.body.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		return n - 1, fmt.Errorf("%w: larger than %d bytes", ErrTooLarge, b.max)
	}
	return n, err //nolint:wrapcheck // io.EOF must reach the reader as it is
}

func (b *limitedBody) Close() error { return b.body.Close() } //nolint:wrapcheck // the body's own error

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

// sharedSpace is the shared address space of carrier-grade NAT (RFC 6598), which overlay networks
// such as Tailscale use for their hosts.
var sharedSpace = netip.MustParsePrefix("100.64.0.0/10")

// PrivateAddress reports whether an address may be reached when private addresses are allowed: a
// public one, or one of a private network (RFC 1918, unique local IPv6, the shared address space) or
// the loopback address. Link-local addresses stay refused, the cloud's metadata service
// (169.254.169.254) among them, and so do multicast, unspecified and the other special-purpose blocks.
func PrivateAddress(a netip.Addr) bool {
	a = a.Unmap()
	return PublicAddress(a) || a.IsPrivate() || a.IsLoopback() || sharedSpace.Contains(a)
}
