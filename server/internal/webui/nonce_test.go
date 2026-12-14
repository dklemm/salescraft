package webui_test

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/webui"
)

var (
	// nonceShape is what crmd writes: 16 random bytes, base64url without padding.
	nonceShape = regexp.MustCompile(`^[A-Za-z0-9_-]{22}$`)
	metaNonce  = regexp.MustCompile(`<meta name="csp-nonce" content="([^"]*)"`)
	cspNonce   = regexp.MustCompile(`style-src 'self' 'nonce-([^']*)';`)
)

// fataler is what indexNonce needs of a *testing.T or a *rapid.T.
type fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

// indexNonce returns the nonce of an answer of the index page, failing unless the meta and the CSP
// carry the same well-formed one and the CSP is otherwise the one every answer carries (R-4.2.3).
func indexNonce(t fataler, rec *httptest.ResponseRecorder) string {
	t.Helper()
	body := rec.Body.String()
	csp := rec.Header().Get("Content-Security-Policy")
	header := cspNonce.FindStringSubmatch(csp)
	meta := metaNonce.FindStringSubmatch(body)
	if header == nil || meta == nil {
		t.Fatalf("no nonce in the CSP %q or the page %q", csp, body)
	}
	if header[1] != meta[1] || !nonceShape.MatchString(header[1]) {
		t.Fatalf("CSP nonce %q, meta nonce %q: want the same 22 base64url characters", header[1], meta[1])
	}
	if want := strings.Replace(webui.ContentSecurityPolicy, "style-src 'self'", "style-src 'self' 'nonce-"+header[1]+"'", 1); csp != want {
		t.Fatalf("CSP %q, want %q: only style-src gains the nonce", csp, want)
	}
	if strings.Contains(body, webui.NoncePlaceholder) {
		t.Fatalf("the placeholder is left in the page: %q", body)
	}
	return header[1]
}

// R-4.2.3: each answer of the index page carries a fresh nonce, the same in its csp-nonce meta and its
// CSP's style-src, and different on every answer (N answers, N distinct nonces).
func TestIndexNonceIsFreshOnEveryAnswer(t *testing.T) {
	h := newHandler(t, build())
	seen := map[string]bool{}
	rapid.Check(t, func(rt *rapid.T) {
		target := rapid.SampledFrom([]string{"/", "/login", "/members", "/index.html", "/a/b?c=d"}).Draw(rt, "target")
		rec := get(t, h, http.MethodGet, target)
		if rec.Code != http.StatusOK {
			rt.Fatalf("%s: %d", target, rec.Code)
		}
		nonce := indexNonce(rt, rec)
		if seen[nonce] {
			rt.Fatalf("nonce %q answered twice", nonce)
		}
		seen[nonce] = true
		if got := rec.Header().Get("Cache-Control"); got != webui.CacheNever || rec.Header().Get("ETag") != "" {
			rt.Fatalf("%s: Cache-Control %q, ETag %q", target, got, rec.Header().Get("ETag"))
		}
	})
}

// The page around the nonce is the build's, byte for byte.
func TestIndexIsTheBuildsPage(t *testing.T) {
	h := newHandler(t, build())
	rec := get(t, h, http.MethodGet, "/")
	nonce := indexNonce(t, rec)
	if want := strings.Replace(page, webui.NoncePlaceholder, nonce, 1); rec.Body.String() != want {
		t.Errorf("page %q, want %q", rec.Body.String(), want)
	}
}

func TestNewNonce(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		n := rapid.IntRange(2, 50).Draw(rt, "n")
		seen := map[string]bool{}
		for range n {
			nonce := webui.NewNonce()
			if !nonceShape.MatchString(nonce) || seen[nonce] {
				rt.Fatalf("nonce %q: malformed or repeated", nonce)
			}
			seen[nonce] = true
		}
	})
}

// A build whose index page lacks the placeholder, or has it twice, is not served (R-4.2.2): its
// dialogs would break under the CSP, so the app answers 503 naming the cause instead (Built is false,
// Unusable is the cause), and crmd warns at start naming it (cmd/crmd TestWarnWebUI).
func TestIndexWithoutOnePlaceholderIsNotServed(t *testing.T) {
	for name, index := range map[string]string{
		"none": `<!doctype html><meta name="csp-nonce" content="">`,
		"two":  `<!doctype html><meta name="csp-nonce" content="` + webui.NoncePlaceholder + `">` + webui.NoncePlaceholder,
	} {
		t.Run(name, func(t *testing.T) {
			fsys := build()
			fsys["index.html"] = &fstest.MapFile{Data: []byte(index)}
			h := newHandler(t, fsys)
			if h.Built() {
				t.Error("Built with an unusable index page")
			}
			if err := h.Unusable(); err == nil || !strings.Contains(err.Error(), webui.NoncePlaceholder) {
				t.Errorf("Unusable() = %v, want the placeholder named", err)
			}
			for _, target := range []string{"/", "/index.html", "/members"} {
				rec := get(t, h, http.MethodGet, target)
				if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), webui.NoncePlaceholder) {
					t.Errorf("%s: %d %q", target, rec.Code, rec.Body.String())
				}
				if strings.Contains(rec.Body.String(), "<!doctype") {
					t.Errorf("%s: the unusable page was served", target)
				}
				checkSecure(t, target, rec)
			}
			// The rest of the build is still the build's.
			if rec := get(t, h, http.MethodGet, "/theme.js"); rec.Code != http.StatusOK {
				t.Errorf("/theme.js: %d", rec.Code)
			}
		})
	}
}

// The real build (make build-web, which the gate runs before the tests) carries the placeholder
// exactly once, in its csp-nonce meta, so web/src/app/csp.ts finds the nonce crmd writes. Without a
// build only the placeholder file is embedded (TestDistIsEmbedded).
func TestEmbeddedBuildCarriesTheNonce(t *testing.T) {
	built, err := fs.ReadFile(webui.Dist(), "index.html")
	if err != nil {
		return // not built
	}
	if n := strings.Count(string(built), webui.NoncePlaceholder); n != 1 {
		t.Fatalf("the built index.html carries the placeholder %d times", n)
	}
	h := webui.Embedded(notFound)
	if !h.Built() || h.Unusable() != nil {
		t.Fatalf("the embedded build is not served: %v", h.Unusable())
	}
	rec := get(t, h, http.MethodGet, "/")
	indexNonce(t, rec)
	if found := inlineCode(rec.Body.String()); len(found) > 0 {
		t.Errorf("the served page holds %v, which the CSP blocks", found)
	}
}
