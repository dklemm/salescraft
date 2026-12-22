package publicfetch_test

// The public-address client (docs/SPEC.md R-3.13.13 for metadata documents, §4.5 for OpenID Connect
// providers): public addresses only, checked as the client connects; no redirects or proxies; 5
// seconds; a body limit. Moved here from internal/oauth with the client, plus the option that allows
// private addresses (CRM_OIDC_PRIVATE_ISSUERS=on).

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/publicfetch"
)

// server is a TLS test server on the loopback address that counts its requests.
type server struct {
	srv  *httptest.Server
	hits atomic.Int64
}

func newServer(t *testing.T, h http.HandlerFunc) *server {
	t.Helper()
	s := &server{}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.hits.Add(1)
		h(w, r)
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// trust is the TLS configuration that trusts the test server's certificate.
func (s *server) trust() publicfetch.Option {
	pool := x509.NewCertPool()
	pool.AddCert(s.srv.Certificate())
	return publicfetch.WithTLSConfig(&tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12})
}

// get fetches url with the client and answers the status and as much of the body as was read.
func get(t *testing.T, c *http.Client, url string) (status int, body []byte, err error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, url, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err = io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

var loopback = publicfetch.WithAddressCheck(func(a netip.Addr) bool { return a.IsLoopback() })

// The client crmd runs with refuses the loopback address, also through a name that resolves to it,
// before anything reaches the server; allowed for the test, it reads.
func TestRefusesPrivateAddresses(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "hello") })
	for _, url := range []string{s.srv.URL, strings.Replace(s.srv.URL, "127.0.0.1", "localhost", 1)} {
		_, _, err := get(t, publicfetch.NewClient(1024, s.trust()), url)
		if !errors.Is(err, publicfetch.ErrPrivateAddress) || !strings.Contains(err.Error(), "not public") {
			t.Errorf("%s: %v", url, err)
		}
	}
	if n := s.hits.Load(); n != 0 {
		t.Errorf("the private address was reached %d times", n)
	}
	_, body, err := get(t, publicfetch.NewClient(1024, s.trust(), loopback), s.srv.URL)
	if err != nil || string(body) != "hello" {
		t.Errorf("allowed: %q %v", body, err)
	}
}

// R-4.5.22: with private addresses allowed (CRM_OIDC_PRIVATE_ISSUERS=on) the loopback test server is read.
func TestPrivateAddressesOption(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "office") })
	_, body, err := get(t, publicfetch.NewClient(1024, s.trust(), publicfetch.WithPrivateAddresses()), s.srv.URL)
	if err != nil || string(body) != "office" {
		t.Errorf("private allowed: %q %v", body, err)
	}
}

func TestPublicAddress(t *testing.T) {
	for addr, public := range map[string]bool{
		"8.8.8.8": true, "1.1.1.1": true, "2001:4860:4860::8888": true, "93.184.215.14": true,
		"127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false, "169.254.169.254": false,
		"100.64.0.1": false, "0.0.0.0": false, "255.255.255.255": false, "224.0.0.1": false, "198.18.0.1": false,
		"::1": false, "::": false, "fe80::1": false, "fc00::1": false, "fd12::1": false, "::ffff:10.0.0.1": false,
		"::ffff:8.8.8.8": true, "64:ff9b::a00:1": false, "2001:db8::1": false, "2002:a00:1::": false,
	} {
		if got := publicfetch.PublicAddress(netip.MustParseAddr(addr)); got != public {
			t.Errorf("%s: %v, want %v", addr, got, public)
		}
	}
}

// Allowing private addresses opens private networks, the shared address space and the loopback
// address, never link-local ones (the cloud's metadata service), multicast or unspecified ones.
func TestPrivateAddress(t *testing.T) {
	for addr, allowed := range map[string]bool{
		"8.8.8.8": true, "10.1.2.3": true, "172.16.0.1": true, "192.168.1.1": true, "100.64.0.1": true,
		"127.0.0.1": true, "::1": true, "fd12::1": true, "::ffff:10.0.0.1": true,
		"169.254.169.254": false, "fe80::1": false, "0.0.0.0": false, "::": false, "224.0.0.1": false,
		"255.255.255.255": false, "ff02::1": false, "192.0.2.1": false, "2001:db8::1": false,
	} {
		if got := publicfetch.PrivateAddress(netip.MustParseAddr(addr)); got != allowed {
			t.Errorf("%s: %v, want %v", addr, got, allowed)
		}
	}
}

// Every public address is allowed with private addresses allowed too; a link-local or multicast one
// never is.
func TestPrivateAddressWidensPublic(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		raw := rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(t, "addr")
		a := netip.AddrFrom16([16]byte(raw))
		if rapid.Bool().Draw(t, "v4") {
			a = netip.AddrFrom4([4]byte(raw[:4]))
		}
		if publicfetch.PublicAddress(a) && !publicfetch.PrivateAddress(a) {
			t.Fatalf("%s is public but not allowed with private addresses", a)
		}
		if (a.Unmap().IsLinkLocalUnicast() || a.Unmap().IsMulticast()) && publicfetch.PrivateAddress(a) {
			t.Fatalf("%s is allowed", a)
		}
	})
}

// A redirect is answered as it is, never followed.
func TestNoRedirects(t *testing.T) {
	var target atomic.Int64
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/target" {
			target.Add(1)
			return
		}
		http.Redirect(w, r, "/target", http.StatusFound)
	})
	status, _, err := get(t, publicfetch.NewClient(1024, s.trust(), loopback), s.srv.URL+"/start")
	if err != nil || status != http.StatusFound || target.Load() != 0 {
		t.Errorf("a redirect: %d %v, target reached %d times", status, err, target.Load())
	}
}

// A proxy in the environment is not used: the client connects directly.
func TestNoProxy(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "direct") })
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	_, body, err := get(t, publicfetch.NewClient(1024, s.trust(), loopback), s.srv.URL)
	if err != nil || string(body) != "direct" {
		t.Errorf("with a proxy set: %q %v", body, err)
	}
}

// A body of exactly the limit is read whole; one byte more fails with ErrTooLarge.
func TestBodyLimit(t *testing.T) {
	s := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		n := 100
		if r.URL.Path == "/big" {
			n = 101
		}
		_, _ = io.WriteString(w, strings.Repeat("x", n))
	})
	c := publicfetch.NewClient(100, s.trust(), loopback)
	if _, body, err := get(t, c, s.srv.URL+"/fits"); err != nil || len(body) != 100 {
		t.Errorf("100 bytes: %d %v", len(body), err)
	}
	if _, body, err := get(t, c, s.srv.URL+"/big"); !errors.Is(err, publicfetch.ErrTooLarge) || len(body) > 100 {
		t.Errorf("101 bytes: %d read, %v", len(body), err)
	}
}

// A slow server is given up after 5 seconds.
func TestTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the timeout")
	}
	release := make(chan struct{})
	s := newServer(t, func(http.ResponseWriter, *http.Request) { <-release })
	t.Cleanup(func() { close(release) })
	start := time.Now()
	if _, _, err := get(t, publicfetch.NewClient(1024, s.trust(), loopback), s.srv.URL); err == nil {
		t.Error("a slow server answered")
	}
	if took := time.Since(start); took < publicfetch.Timeout || took > publicfetch.Timeout+2*time.Second {
		t.Errorf("gave up after %v", took)
	}
}
