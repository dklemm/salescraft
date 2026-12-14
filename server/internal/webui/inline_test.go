package webui_test

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/webui"
)

var (
	scriptTag = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	srcAttr   = regexp.MustCompile(`(?i)\ssrc\s*=`)
	styleTag  = regexp.MustCompile(`(?i)<style\b`)
	styleAttr = regexp.MustCompile(`(?i)<[^>]*\sstyle\s*=`)
	handler   = regexp.MustCompile(`(?i)<[^>]*\son[a-z]+\s*=`)
)

// inlineCode lists what in an HTML page the CSP (R-4.2.3: script-src and style-src 'self', no
// 'unsafe-inline') would block: inline scripts, style elements, style and event-handler attributes.
func inlineCode(page string) []string {
	var found []string
	for _, m := range scriptTag.FindAllStringSubmatch(page, -1) {
		if !srcAttr.MatchString(m[1]) || strings.TrimSpace(m[2]) != "" {
			found = append(found, "inline script")
		}
	}
	if styleTag.MatchString(page) {
		found = append(found, "style element")
	}
	if styleAttr.MatchString(page) {
		found = append(found, "style attribute")
	}
	if handler.MatchString(page) {
		found = append(found, "event-handler attribute")
	}
	return found
}

func TestInlineCode(t *testing.T) {
	for page, want := range map[string][]string{
		`<script type="module" crossorigin src="/assets/index-A.js"></script><link rel="stylesheet" href="/assets/i.css">`: nil,
		`<script>window.x=1</script>`:                   {"inline script"},
		`<script type="module">import "/a.js"</script>`: {"inline script"},
		`<style>body{}</style>`:                         {"style element"},
		`<div style="color:red"></div>`:                 {"style attribute"},
		`<body onload="go()">`:                          {"event-handler attribute"},
	} {
		if got := inlineCode(page); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", page, got, want)
		}
	}
}

// The real build (make build-web, which the gate runs before the tests) holds nothing the CSP blocks:
// the embedded-web-app decision rests on "Vite emits no inline script or style". Without a build only
// the placeholder is embedded and there is no page to check.
func TestEmbeddedBuildHasNoInlineCode(t *testing.T) {
	err := fs.WalkDir(webui.Dist(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".html") {
			return err
		}
		page, err := fs.ReadFile(webui.Dist(), path)
		if err != nil {
			return err
		}
		if found := inlineCode(string(page)); len(found) > 0 {
			t.Errorf("%s holds %v, which the CSP blocks", path, found)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
