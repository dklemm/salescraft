package webui_test

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/chaordic-io/crm/server/internal/webui"
)

// page is an index page as web/index.html builds: the nonce placeholder in its csp-nonce meta.
const page = `<!doctype html><meta name="csp-nonce" content="` + webui.NoncePlaceholder + `">` +
	`<script type="module" src="/assets/index-AbC123.js"></script>`

// build is a web build as Vite lays it out: the index page, hashed assets, the theme's boot script and
// a file of public/.
func build() fstest.MapFS {
	return fstest.MapFS{
		"index.html":              {Data: []byte(page)},
		"theme.js":                {Data: []byte("document.documentElement.dataset.theme='dark'")},
		"assets/index-AbC123.js":  {Data: []byte("console.log(1)")},
		"assets/index-DeF456.css": {Data: []byte("body{}")},
		"robots.txt":              {Data: []byte("User-agent: *\nDisallow: /\n")},
		".gitkeep":                {Data: nil},
	}
}

// notFound marks what the handler leaves to the server's own 404.
var notFound = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(http.StatusNotFound)
})

func newHandler(t *testing.T, fsys fs.FS) *webui.Handler {
	t.Helper()
	h, err := webui.New(fsys, notFound)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(t *testing.T, h http.Handler, method, target string, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, http.NoBody)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// checkSecure checks the headers every answer carries (R-4.2.3): the strict CSP above all. Only the
// index page's style-src also names its nonce (nonce_test.go); every other answer has exactly
// webui.ContentSecurityPolicy.
func checkSecure(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	h := rec.Header()
	csp := h.Get("Content-Security-Policy")
	for _, directive := range []string{"default-src 'self'", "script-src 'self';", "style-src 'self'", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'none'", "connect-src 'self'"} {
		if !strings.Contains(csp, directive) {
			t.Errorf("%s: CSP %q lacks %q", what, csp, directive)
		}
	}
	if strings.Contains(csp, "unsafe-inline") || strings.Contains(csp, "unsafe-eval") {
		t.Errorf("%s: CSP %q allows inline or eval", what, csp)
	}
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Frame-Options") != "DENY" || h.Get("Referrer-Policy") != "no-referrer" {
		t.Errorf("%s: headers %v", what, h)
	}
}

// R-4.2.1, R-4.2.2: the app's own routes, and any path that is no file, get the index page, never
// stored and without an ETag (its nonce must not come from a cache; R-4.2.2 as changed by
// docs/proposals/design-system.md §3.4, where it was "no-cache with an ETag").
func TestIndexServedForUnknownPaths(t *testing.T) {
	h := newHandler(t, build())
	for _, target := range []string{"/", "/login", "/members", "/accept-invite", "/a/deep/route?x=1", "/../../etc/passwd", "/index.html"} {
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<!doctype html>") {
			t.Errorf("%s: %d %q", target, rec.Code, rec.Body.String())
			continue
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
			t.Errorf("%s: Content-Type %q", target, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != webui.CacheNever {
			t.Errorf("%s: Cache-Control %q", target, cc)
		}
		if etag := rec.Header().Get("ETag"); etag != "" {
			t.Errorf("%s: ETag %q on the index page", target, etag)
		}
		checkSecure(t, target, rec)
	}
}

// R-4.2.2: hashed assets are cached for a year as immutable; other files of the build (the theme's
// boot script among them) are revalidated. None of them is a document: their CSP has no nonce.
func TestHashedAssetsGetLongCacheHeaders(t *testing.T) {
	h := newHandler(t, build())
	for _, tt := range []struct{ target, ctype, cache, body string }{
		{"/assets/index-AbC123.js", "text/javascript", webui.CacheImmutable, "console.log(1)"},
		{"/assets/index-DeF456.css", "text/css", webui.CacheImmutable, "body{}"},
		{"/robots.txt", "text/plain", webui.CacheRevalidate, "User-agent: *\nDisallow: /\n"},
		{"/theme.js", "text/javascript", webui.CacheRevalidate, "document.documentElement.dataset.theme='dark'"},
	} {
		rec := get(t, h, http.MethodGet, tt.target)
		if rec.Code != http.StatusOK || rec.Body.String() != tt.body {
			t.Errorf("%s: %d %q", tt.target, rec.Code, rec.Body.String())
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, tt.ctype) {
			t.Errorf("%s: Content-Type %q", tt.target, ct)
		}
		if cc := rec.Header().Get("Cache-Control"); cc != tt.cache {
			t.Errorf("%s: Cache-Control %q, want %q", tt.target, cc, tt.cache)
		}
		if got := rec.Header().Get("Content-Security-Policy"); got != webui.ContentSecurityPolicy {
			t.Errorf("%s: CSP %q, want %q", tt.target, got, webui.ContentSecurityPolicy)
		}
		checkSecure(t, tt.target, rec)
	}
}

// An ETag lets the browser revalidate the build's other files cheaply: an unchanged build answers 304.
// The index page is never revalidated: every answer is a new page with a new nonce (R-4.2.2).
func TestConditionalRequests(t *testing.T) {
	h := newHandler(t, build())
	first := get(t, h, http.MethodGet, "/theme.js")
	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if rec := get(t, h, http.MethodGet, "/theme.js", "If-None-Match", etag); rec.Code != http.StatusNotModified {
		t.Errorf("revalidate: %d", rec.Code)
	}
	if rec := get(t, h, http.MethodGet, "/members", "If-None-Match", etag); rec.Code != http.StatusOK {
		t.Errorf("the index page answered a conditional request with %d", rec.Code)
	}
	rec := get(t, h, http.MethodHead, "/")
	if rec.Code != http.StatusOK || rec.Body.Len() != 0 {
		t.Errorf("HEAD: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get("Content-Length") == "" || rec.Header().Get("Cache-Control") != webui.CacheNever {
		t.Errorf("HEAD: headers %v", rec.Header())
	}
}

// R-4.2.1: a missing hashed asset is a 404, never the index page served as script; other methods than GET and
// HEAD are not the web app's either. Dotfiles of the build are not served.
func TestWhatTheAppDoesNotServe(t *testing.T) {
	h := newHandler(t, build())
	for _, tt := range []struct{ method, target string }{
		{http.MethodGet, "/assets/index-OLD999.js"},
		{http.MethodPost, "/login"},
		{http.MethodDelete, "/"},
	} {
		if rec := get(t, h, tt.method, tt.target); rec.Code != http.StatusNotFound {
			t.Errorf("%s %s: %d", tt.method, tt.target, rec.Code)
		}
	}
	if rec := get(t, h, http.MethodGet, "/.gitkeep"); !strings.Contains(rec.Body.String(), "<!doctype html>") {
		t.Errorf("a dotfile was served: %q", rec.Body.String())
	}
}

// R-4.2.1: a crmd built without the web app says so, with the security headers, instead of a blank page.
func TestNotBuilt(t *testing.T) {
	h := newHandler(t, fstest.MapFS{".gitkeep": {}})
	if h.Built() {
		t.Error("Built without index.html")
	}
	if err := h.Unusable(); err != nil {
		t.Errorf("Unusable() = %v for a missing build, want nil (it is missing, not unusable)", err)
	}
	rec := get(t, h, http.MethodGet, "/login")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "make build-web") {
		t.Errorf("not built: %d %q", rec.Code, rec.Body.String())
	}
	checkSecure(t, "not built", rec)
}

// The embedded build is readable: the placeholder at least, or a real build after make build-web.
func TestDistIsEmbedded(t *testing.T) {
	h := webui.Embedded(notFound)
	if _, err := fs.Stat(webui.Dist(), "."); err != nil {
		t.Fatal(err)
	}
	want := http.StatusServiceUnavailable
	if h.Built() {
		want = http.StatusOK
	}
	if rec := get(t, h, http.MethodGet, "/"); rec.Code != want {
		t.Errorf("GET /: %d, want %d", rec.Code, want)
	}
}

// A build that cannot be read fails at start, not on the first request.
func TestUnreadableBuild(t *testing.T) {
	if _, err := webui.New(brokenFS{}, notFound); err == nil {
		t.Error("no error for an unreadable build")
	}
}

type brokenFS struct{}

func (brokenFS) Open(string) (fs.File, error) { return nil, errors.New("disk on fire") }
