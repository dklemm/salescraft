package oauth_test

// Client ID Metadata Documents (docs/SPEC.md R-3.13.13): fetched over https from public addresses
// only (the MCP specification's security considerations: an SSRF surface), within 5 seconds and 16
// KiB, without redirects, checked, and kept for 24 hours.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/oauth"
)

// The fetcher crmd runs with refuses a document on the loopback address: the test server's own.
func TestFetchRefusesPrivateAddresses(t *testing.T) {
	d := newDocuments(t)
	id := d.add("/client.json", "Local", "https://client.example/cb")
	_, err := oauth.NewFetcher().Fetch(t.Context(), id)
	if !errors.Is(err, oauth.ErrClientMetadata) || !strings.Contains(err.Error(), "not public") {
		t.Errorf("a document on the loopback address: %v", err)
	}
	if d.count("/client.json") != 0 {
		t.Error("the private address was reached")
	}
	// A name that resolves to the loopback address is refused as it is connected to.
	localhost := strings.Replace(id, "127.0.0.1", "localhost", 1)
	if _, err = oauth.NewFetcher().Fetch(t.Context(), localhost); !errors.Is(err, oauth.ErrClientMetadata) {
		t.Errorf("a name of the loopback address: %v", err)
	}
	// Allowed for the test, it is read.
	meta, err := d.fetcher().Fetch(t.Context(), id)
	if err != nil || meta.Name != "Local" || meta.ClientID != id || len(meta.RedirectURIs) != 1 {
		t.Errorf("allowed: %+v %v", meta, err)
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
		if got := oauth.PublicAddress(netip.MustParseAddr(addr)); got != public {
			t.Errorf("%s: %v, want %v", addr, got, public)
		}
	}
}

// A document is used only when it is what it says: its own client_id, 1 to 10 valid redirect URIs, a
// public client; at most 16 KiB, answered 200 at once.
func TestFetchRefusesBadDocuments(t *testing.T) {
	d := newDocuments(t)
	f := d.fetcher()
	big := `{"client_id":"` + d.srv.URL + `/big.json","redirect_uris":["https://c.example/cb"],"client_name":"` + strings.Repeat("x", oauth.MaxDocument) + `"}`
	d.put("/big.json", big)
	d.put("/other-id.json", `{"client_id":"https://elsewhere.example/c.json","redirect_uris":["https://c.example/cb"]}`)
	d.put("/no-redirects.json", `{"client_id":"`+d.srv.URL+`/no-redirects.json"}`)
	d.put("/http-redirect.json", `{"client_id":"`+d.srv.URL+`/http-redirect.json","redirect_uris":["http://c.example/cb"]}`)
	d.put("/secret.json", `{"client_id":"`+d.srv.URL+`/secret.json","redirect_uris":["https://c.example/cb"],"token_endpoint_auth_method":"private_key_jwt"}`)
	d.put("/not-json.json", `<html>`)
	for _, path := range []string{"/big.json", "/other-id.json", "/no-redirects.json", "/http-redirect.json", "/secret.json", "/not-json.json", "/missing.json", "/redirect.json"} {
		if _, err := f.Fetch(t.Context(), d.srv.URL+path); !errors.Is(err, oauth.ErrClientMetadata) {
			t.Errorf("%s: %v", path, err)
		}
	}
	if d.count("/other.json") != 0 {
		t.Error("a redirect was followed")
	}
	for _, id := range []string{
		"http://client.example/c.json", "https://client.example", "https://client.example/", "https://u:p@client.example/c.json",
		"https://client.example/c.json#x", "https://client.example/a/../c.json", "https://" + strings.Repeat("a", 2048) + ".example/c",
	} {
		if why := oauth.CheckMetadataURL(id); why == "" {
			t.Errorf("%s is taken as a metadata URL", id)
		}
		if _, err := f.Fetch(t.Context(), id); !errors.Is(err, oauth.ErrClientMetadata) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

// A slow server is given up after 5 seconds.
func TestFetchTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the timeout")
	}
	release := make(chan struct{})
	slow := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(release) })
	d := &documents{srv: slow}
	start := time.Now()
	if _, err := d.fetcher().Fetch(t.Context(), slow.URL+"/c.json"); !errors.Is(err, oauth.ErrClientMetadata) {
		t.Errorf("a slow server: %v", err)
	}
	if took := time.Since(start); took < oauth.FetchTimeout || took > oauth.FetchTimeout+2*time.Second {
		t.Errorf("gave up after %v", took)
	}
}

// A document read is kept for 24 hours; a refused one is not kept.
func TestFetchCaches(t *testing.T) {
	d := newDocuments(t)
	c := &clock{at: time.Now()}
	f := d.fetcher(oauth.WithFetchClock(c.now))
	id := d.add("/c.json", "Cached", "https://c.example/cb")
	for range 3 {
		if _, err := f.Fetch(t.Context(), id); err != nil {
			t.Fatal(err)
		}
	}
	if n := d.count("/c.json"); n != 1 {
		t.Errorf("fetched %d times within a day", n)
	}
	c.advance(oauth.DocumentMaxAge)
	d.add("/c.json", "Renamed", "https://c.example/cb")
	meta, err := f.Fetch(t.Context(), id)
	if err != nil || meta.Name != "Renamed" || d.count("/c.json") != 2 {
		t.Errorf("a day later: %+v %v, %d fetches", meta, err, d.count("/c.json"))
	}
	if _, err := f.Fetch(t.Context(), d.srv.URL+"/missing.json"); err == nil {
		t.Fatal("a missing document")
	}
	if _, err := f.Fetch(t.Context(), d.srv.URL+"/missing.json"); err == nil || d.count("/missing.json") != 2 {
		t.Errorf("a refusal was kept: %d fetches", d.count("/missing.json"))
	}
}

func TestParseDocumentNames(t *testing.T) {
	id := "https://client.example/c.json"
	for given, want := range map[string]string{
		"Claude Desktop": "Claude Desktop", "  spaced  ": "spaced", "": "client.example", "\u0000\u0007": "client.example",
		"line\nbreak": "linebreak", strings.Repeat("é", 300): strings.Repeat("é", oauth.MaxClientName),
	} {
		body := `{"client_id":"` + id + `","client_name":` + quoteJSON(given) + `,"redirect_uris":["https://c.example/cb"]}`
		meta, err := oauth.ParseDocument(id, []byte(body))
		if err != nil || meta.Name != want {
			t.Errorf("%q: %q %v", given, meta.Name, err)
		}
	}
}

func quoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteString(`\` + string(r))
		case r < 0x20:
			b.WriteString(`\u00`)
			b.WriteByte("0123456789abcdef"[r>>4])
			b.WriteByte("0123456789abcdef"[r&0xf])
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func TestCheckRedirectURI(t *testing.T) {
	for uri, ok := range map[string]bool{
		"https://claude.ai/api/mcp/auth_callback": true, "http://localhost:6274/oauth/callback": true, "http://127.0.0.1/cb": true,
		"http://[::1]:8080/cb": true, "cursor://anysphere.cursor-retrieval/oauth/user-cursor/callback": true, "com.example.app:/oauth": true,
		"http://client.example/cb": false, "https:///cb": false, "javascript:alert(1)": false, "data:text/html,x": false,
		"file:///etc/passwd": false, "https://client.example/cb#frag": false, "https://u@client.example/cb": false, "/relative": false,
		"": false, "HTTPS://client.example/cb": true, "vbscript:x": false, "https://client.example/" + strings.Repeat("a", 2048): false,
	} {
		if got := oauth.CheckRedirectURI(uri) == ""; got != ok {
			t.Errorf("%q: %v, want %v", uri, got, ok)
		}
	}
	for _, c := range []struct {
		registered, given string
		match             bool
	}{
		{"https://c.example/cb", "https://c.example/cb", true},
		{"https://c.example/cb", "https://c.example/cb/", false},
		{"https://c.example/cb", "https://c.example:443/cb", false},
		{"http://127.0.0.1/cb", "http://127.0.0.1:5000/cb", true},
		{"http://localhost:1/cb", "http://localhost:2/cb", true},
		{"http://localhost/cb", "http://127.0.0.1/cb", false},
		{"http://localhost/cb", "http://localhost:3/other", false},
		{"http://localhost/cb?a=1", "http://localhost:3/cb?a=2", false},
		{"http://localhost/cb", "http://localhost:3/cb#x", false},
		{"https://c.example/cb", "https://c.example:5/cb", false},
	} {
		if got := oauth.RedirectMatches(c.registered, c.given); got != c.match {
			t.Errorf("%s ~ %s: %v", c.registered, c.given, got)
		}
	}
	if h := oauth.RedirectHost("cursor://x/y"); h != "cursor:" {
		t.Errorf("an app's scheme: %q", h)
	}
}
