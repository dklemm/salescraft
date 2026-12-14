package webui_test

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/webui"
)

var (
	headElement = regexp.MustCompile(`(?is)<head\b[^>]*>(.*?)</head\s*>`)
	headTag     = regexp.MustCompile(`(?is)<(script|link)\b([^>]*)>`)
	themeScript = regexp.MustCompile(`^\s+src="/theme\.js"\s*$`)
	stylesheet  = regexp.MustCompile(`(?i)\brel\s*=\s*"?stylesheet`)
)

// R-5.1.4: a stored theme applies before the first paint because /theme.js is a classic script of its
// own (no type="module", no defer or async), the first script or link in the page's head, ahead of the
// stylesheet and the app's module script; and it keeps its fixed name and is revalidated, never cached
// as immutable (R-4.2.2). The web build's themeBoot plugin (web/vite.config.ts) is what makes this
// true; this pins it on the real build the gate embeds (make build-web runs before the tests). Without
// a build only the placeholder is embedded and there is no page to check (TestDistIsEmbedded).
func TestEmbeddedBuildBootsTheThemeFirst(t *testing.T) {
	h := webui.Embedded(notFound)
	if !h.Built() {
		return
	}
	page, err := fs.ReadFile(webui.Dist(), "index.html")
	if err != nil {
		t.Fatal(err)
	}
	head := headElement.FindStringSubmatch(string(page))
	if head == nil {
		t.Fatal("index.html has no <head>")
	}
	tags := headTag.FindAllStringSubmatch(head[1], -1)
	if len(tags) == 0 || !strings.EqualFold(tags[0][1], "script") || !themeScript.MatchString(tags[0][2]) {
		t.Fatalf("the first script or link in <head> is not <script src=\"/theme.js\">: %v", tags)
	}
	var sawStylesheet, sawModule bool
	for _, tag := range tags[1:] {
		sawStylesheet = sawStylesheet || strings.EqualFold(tag[1], "link") && stylesheet.MatchString(tag[2])
		sawModule = sawModule || strings.EqualFold(tag[1], "script") && strings.Contains(tag[2], `type="module"`)
		if strings.Contains(tag[2], "/theme.js") {
			t.Errorf("/theme.js is loaded twice: %v", tags)
		}
	}
	if !sawStylesheet || !sawModule {
		t.Errorf("<head> lacks the stylesheet or the app's module script after /theme.js: %v", tags)
	}

	rec := get(t, h, http.MethodGet, "/theme.js")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /theme.js: %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != webui.CacheRevalidate {
		t.Errorf("/theme.js Cache-Control %q, want %q", got, webui.CacheRevalidate)
	}
	if got := rec.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("/theme.js Content-Type %q, want text/javascript", got)
	}
	if strings.Contains(rec.Body.String(), "<!doctype") {
		t.Error("/theme.js answered with the index page")
	}
}
