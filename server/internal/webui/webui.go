// Package webui serves the web app embedded in crmd (docs/SPEC.md §4.2: one binary, the SPA embedded).
// `make build-web` builds web/ and copies its dist/ here, into dist/, which go:embed takes in; without
// it only the placeholder dist/.gitkeep is embedded and the app answers that it is not built.
//
// What it serves: a file of the build by its path; hashed files under assets/ with a year's immutable
// cache (their names change with their content); anything else that is not a file, index.html, so the
// app's own routes (/login, /members, /accept-invite) load the app, which then routes in the browser.
// Every answer carries a strict Content Security Policy: scripts, styles and connections from the
// app's own origin only, no inline script, no framing. The index page is the one exception to "the
// same answer every time": each answer of it gets a fresh nonce, written into its csp-nonce meta and
// its CSP's style-src, so the app's own <style> elements (Radix's scroll lock) may load, and nothing
// else inline does (docs/SPEC.md R-4.2.2, R-4.2.3).
package webui

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
)

//go:embed all:dist
var embedded embed.FS

// Dist is the web app as built into this binary (dist/).
func Dist() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // "dist" is a valid path: fs.Sub fails only for invalid ones
	}
	return sub
}

// ContentSecurityPolicy is sent with every answer of the web app but the index page. The build has no
// inline script or style (Vite emits files), and the app talks only to its own origin's /v1 API.
const ContentSecurityPolicy = cspBefore + cspStyle + cspAfter

// The CSP in the parts around its style-src, which the index page's answer extends with its nonce.
const (
	cspBefore = "default-src 'self'; script-src 'self'; "
	cspStyle  = "style-src 'self'"
	cspAfter  = "; img-src 'self' data:; font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; " +
		"form-action 'self'; frame-ancestors 'none'"
)

// IndexContentSecurityPolicy is the CSP of an answer of the index page whose nonce is nonce: the same
// as ContentSecurityPolicy, but style-src also allows <style> elements carrying the nonce. A nonce does
// not cover style attributes, and the CSSOM (element.style, which React and Radix use) is not governed
// by style-src at all.
func IndexContentSecurityPolicy(nonce string) string {
	return cspBefore + cspStyle + " 'nonce-" + nonce + "'" + cspAfter
}

// NoncePlaceholder is what web/index.html carries where crmd writes each answer's nonce:
// <meta name="csp-nonce" content="{{CSP_NONCE}}">, which web/src/app/csp.ts reads.
const NoncePlaceholder = "{{CSP_NONCE}}"

// nonceBytes is the randomness of a nonce: 128 bits, as CSP Level 3 asks at least.
const nonceBytes = 16

// NewNonce returns a fresh nonce: 16 bytes from crypto/rand, base64url without padding (22 characters).
func NewNonce() string {
	b := make([]byte, nonceBytes)
	_, _ = rand.Read(b) // crypto/rand.Read never fails (Go 1.24+): it crashes the program instead
	return base64.RawURLEncoding.EncodeToString(b)
}

// Cache-Control values.
const (
	// CacheImmutable is for hashed assets: a new build gives them new names.
	CacheImmutable = "public, max-age=31536000, immutable"
	// CacheRevalidate is for everything else but the index page: always checked against its ETag, so a
	// new build is picked up at once.
	CacheRevalidate = "no-cache"
	// CacheNever is for the index page: its nonce must never be reused from a cache.
	CacheNever = "no-store"
)

// indexFile is the app's entry page; assetsDir holds the hashed build output.
const (
	indexFile = "index.html"
	assetsDir = "assets/"
)

// file is one file of the build, read once at start.
type file struct {
	name string
	data []byte
	etag string
}

// index is the index page split around its one nonce placeholder, once at start.
type index struct {
	before, after []byte
}

// errPlaceholder: the build's index page does not carry the nonce placeholder exactly once.
var errPlaceholder = errors.New("webui: index.html must carry the nonce placeholder " + NoncePlaceholder + " exactly once")

// splitIndex splits the index page around its nonce placeholder, which must occur exactly once: a page
// without it would break every dialog under the CSP, and one with two would need to be answered
// differently from what web/src/app/csp.ts reads.
func splitIndex(page []byte) (*index, error) {
	before, after, found := bytes.Cut(page, []byte(NoncePlaceholder))
	if !found || bytes.Contains(after, []byte(NoncePlaceholder)) {
		return nil, errPlaceholder
	}
	return &index{before: before, after: after}, nil
}

// Handler serves the web app.
type Handler struct {
	files    map[string]*file // the build's files but index.html
	index    *index           // nil: the build has no usable index page
	broken   error            // why a build with an index page has no usable one
	notFound http.Handler
}

// New reads the build in fsys (Dist(), or a test's) into memory. notFound answers what the app does
// not serve: requests other than GET and HEAD, and files under assets/ that the build does not have
// (an old page asking for a file of an earlier build gets a 404, never the index as script). A build
// whose index page lacks the nonce placeholder, or has it twice, is not served (Built is false): the
// error is only for a build that cannot be read.
func New(fsys fs.FS, notFound http.Handler) (*Handler, error) {
	h := &Handler{files: map[string]*file{}, notFound: notFound}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || strings.HasPrefix(path.Base(name), ".") {
			return nil
		}
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return fmt.Errorf("read %s: %w", name, err)
		}
		if name == indexFile {
			h.index, h.broken = splitIndex(data)
			return nil
		}
		sum := sha256.Sum256(data)
		h.files[name] = &file{name: name, data: data, etag: `"` + hex.EncodeToString(sum[:16]) + `"`}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("webui: read the build: %w", err)
	}
	return h, nil
}

// Embedded is the handler of the build embedded in this binary (Dist).
func Embedded(notFound http.Handler) *Handler {
	h, err := New(Dist(), notFound)
	if err != nil {
		panic(err) // embedded files are always readable (tested)
	}
	return h
}

// Built reports whether the build has its index page with its nonce placeholder (`make build-web` ran
// before the binary was built).
func (h *Handler) Built() bool { return h.index != nil }

// Unusable is why a build that has an index page cannot serve it (the nonce placeholder missing or
// there twice), or nil: for a missing build, and for a usable one, it is nil.
func (h *Handler) Unusable() error { return h.broken }

// ServeHTTP serves a file of the build, or the index page for the app's own routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.notFound.ServeHTTP(w, r)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	f, ok := h.files[name]
	switch {
	case ok && strings.HasPrefix(name, assetsDir):
		serve(w, r, f, CacheImmutable)
	case ok:
		serve(w, r, f, CacheRevalidate)
	case strings.HasPrefix(name, assetsDir):
		h.notFound.ServeHTTP(w, r)
	case h.Built():
		h.serveIndex(w, r)
	default:
		secure(w.Header(), ContentSecurityPolicy)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", CacheNever)
		w.WriteHeader(http.StatusServiceUnavailable)
		msg := "The web app is not built into this crmd: run `make build-web`, then build crmd.\n"
		if h.broken != nil {
			msg = "The web app built into this crmd is unusable (" + h.broken.Error() + "): fix web/index.html, run `make build-web`, then build crmd.\n"
		}
		// A failed write means the client has gone; there is no one left to tell.
		_, _ = w.Write([]byte(msg))
	}
}

// serveIndex answers the index page with a fresh nonce in its meta and its CSP, never to be stored
// (so no ETag, no 304 and no ranges: each answer is a page of its own).
func (h *Handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	nonce := NewNonce()
	page := make([]byte, 0, len(h.index.before)+len(nonce)+len(h.index.after))
	page = append(append(append(page, h.index.before...), nonce...), h.index.after...)
	hdr := w.Header()
	secure(hdr, IndexContentSecurityPolicy(nonce))
	hdr.Set("Content-Type", "text/html; charset=utf-8")
	hdr.Set("Cache-Control", CacheNever)
	hdr.Set("Content-Length", strconv.Itoa(len(page)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	// A failed write means the client has gone; there is no one left to tell.
	_, _ = w.Write(page)
}

// serve answers the file with its type, ETag and cache policy; http.ServeContent answers conditional
// requests (If-None-Match: 304), HEAD and ranges.
func serve(w http.ResponseWriter, r *http.Request, f *file, cache string) {
	hdr := w.Header()
	secure(hdr, ContentSecurityPolicy)
	ctype := mime.TypeByExtension(path.Ext(f.name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	hdr.Set("Content-Type", ctype)
	hdr.Set("Cache-Control", cache)
	hdr.Set("ETag", f.etag)
	http.ServeContent(w, r, f.name, time.Time{}, bytes.NewReader(f.data))
}

// secure sets the headers every answer of the web app carries, with its CSP.
func secure(hdr http.Header, csp string) {
	hdr.Set("Content-Security-Policy", csp)
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Referrer-Policy", "no-referrer")
	hdr.Set("X-Frame-Options", "DENY")
	hdr.Set("Cross-Origin-Opener-Policy", "same-origin")
}
