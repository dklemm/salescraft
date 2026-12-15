package store_test

import (
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/store"
)

// unescapeLike reads an escaped LIKE text back, failing on an unescaped metacharacter or a dangling
// escape: what an escaped text matches is exactly the text it was made from.
func unescapeLike(t *rapid.T, s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			if i+1 == len(s) {
				t.Fatalf("%q ends in an escape", s)
			}
			i++
			b.WriteByte(s[i])
		case '%', '_':
			t.Fatalf("%q has an unescaped %c", s, s[i])
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// Property: an escaped text has no wildcard of its own and reads back as the text.
func TestEscapeLike(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		if got := unescapeLike(t, store.EscapeLike(s)); got != s {
			t.Fatalf("EscapeLike(%q) reads back as %q", s, got)
		}
	})
}

// Property: a contains pattern is the trimmed text, escaped, between two wildcards; a blank text
// filters nothing.
func TestContainsPattern(t *testing.T) {
	for _, blank := range []string{"", "  ", "\t\n"} {
		if store.ContainsPattern(blank) != nil {
			t.Errorf("%q filters", blank)
		}
	}
	rapid.Check(t, func(t *rapid.T) {
		q := rapid.String().Draw(t, "q")
		p := store.ContainsPattern(q)
		trimmed := strings.TrimSpace(q)
		if trimmed == "" {
			if p != nil {
				t.Fatalf("blank %q filters: %q", q, *p)
			}
			return
		}
		if p == nil || !strings.HasPrefix(*p, "%") || !strings.HasSuffix(*p, "%") || len(*p) < 2 {
			t.Fatalf("ContainsPattern(%q) = %v", q, p)
		}
		if got := unescapeLike(t, (*p)[1:len(*p)-1]); got != trimmed {
			t.Fatalf("ContainsPattern(%q) matches %q", q, got)
		}
	})
}
