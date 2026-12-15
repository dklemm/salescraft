package httpapi_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/httpapi"
)

// JSONContentType accepts application/json and application/*+json, with parameters and in any case,
// and nothing else; REST commands and product ingest both answer 415 by it.
func TestJSONContentType(t *testing.T) {
	for v, want := range map[string]bool{
		"application/json":                  true,
		"application/json; charset=utf-8":   true,
		"Application/JSON":                  true,
		"application/merge-patch+json":      true,
		"application/problem+json":          true,
		"":                                  false,
		"text/plain":                        false,
		"text/json":                         false,
		"application/xml":                   false,
		"application/jsonx":                 false,
		"application/json; charset":         false,
		"multipart/form-data; boundary=x":   false,
		"application/x-www-form-urlencoded": false,
	} {
		if got := httpapi.JSONContentType(v); got != want {
			t.Errorf("JSONContentType(%q) = %v, want %v", v, got, want)
		}
	}
}

// Whatever the subtype, a valid application/<subtype>+json is JSON, and a non-application type never is.
func TestJSONContentTypeProperty(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		sub := rapid.StringMatching(`[a-z][a-z0-9.-]{0,20}`).Draw(t, "subtype")
		if !httpapi.JSONContentType("application/" + sub + "+json") {
			t.Fatalf("application/%s+json refused", sub)
		}
		top := rapid.SampledFrom([]string{"text", "image", "audio", "multipart", "video"}).Draw(t, "type")
		if httpapi.JSONContentType(top + "/" + sub + "+json") {
			t.Fatalf("%s/%s+json accepted", top, sub)
		}
		if v := "application/" + sub; httpapi.JSONContentType(v) != (sub == "json") && !strings.HasSuffix(sub, "+json") {
			t.Fatalf("%s: %v", v, httpapi.JSONContentType(v))
		}
	})
}
