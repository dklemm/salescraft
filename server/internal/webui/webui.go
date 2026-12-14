// Package webui serves the web app embedded in crmd (docs/SPEC.md §4.2: one binary, the SPA embedded).
// `make build-web` builds web/ and copies its dist/ here, into dist/, which go:embed takes in; without
// it only the placeholder dist/.gitkeep is embedded and the app answers that it is not built.
//
// What it serves: a file of the build by its path; hashed files under assets/ with a year's immutable
// cache (their names change with their content); anything else that is not a file, index.html, so the
// app's own routes (/login, /members, /accept-invite) load the app, which then routes in the browser.
// Every answer carries a strict Content Security Policy: scripts, styles and connections from the
// app's own origin only, no inline script, no framing.
package webui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"path"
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

// ContentSecurityPolicy is sent with every answer of the web app. The build has no inline script or
// style (Vite emits files), and the app talks only to its own origin's /v1 API.
const ContentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"font-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// Cache-Control values.
const (
	// CacheImmutable is for hashed assets: a new build gives them new names.
	CacheImmutable = "public, max-age=31536000, immutable"
	// CacheRevalidate is for everything else (index.html above all): always checked against its ETag,
	// so a new build is picked up at once.
	CacheRevalidate = "no-cache"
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

// Handler serves the web app.
type Handler struct {
	files    map[string]*file
	notFound http.Handler
}

// New reads the build in fsys (Dist(), or a test's) into memory. notFound answers what the app does
// not serve: requests other than GET and HEAD, and files under assets/ that the build does not have
// (an old page asking for a file of an earlier build gets a 404, never the index as script).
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

// Built reports whether the build has its index page (`make build-web` ran before the binary was built).
func (h *Handler) Built() bool { return h.files[indexFile] != nil }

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
		serve(w, r, h.files[indexFile], CacheRevalidate)
	default:
		secure(w.Header())
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusServiceUnavailable)
		// A failed write means the client has gone; there is no one left to tell.
		_, _ = w.Write([]byte("The web app is not built into this crmd: run `make build-web`, then build crmd.\n"))
	}
}

// serve answers the file with its type, ETag and cache policy; http.ServeContent answers conditional
// requests (If-None-Match: 304), HEAD and ranges.
func serve(w http.ResponseWriter, r *http.Request, f *file, cache string) {
	hdr := w.Header()
	secure(hdr)
	ctype := mime.TypeByExtension(path.Ext(f.name))
	if ctype == "" {
		ctype = "application/octet-stream"
	}
	hdr.Set("Content-Type", ctype)
	hdr.Set("Cache-Control", cache)
	hdr.Set("ETag", f.etag)
	http.ServeContent(w, r, f.name, time.Time{}, bytes.NewReader(f.data))
}

// secure sets the headers every answer of the web app carries.
func secure(hdr http.Header) {
	hdr.Set("Content-Security-Policy", ContentSecurityPolicy)
	hdr.Set("X-Content-Type-Options", "nosniff")
	hdr.Set("Referrer-Policy", "no-referrer")
	hdr.Set("X-Frame-Options", "DENY")
	hdr.Set("Cross-Origin-Opener-Policy", "same-origin")
}
