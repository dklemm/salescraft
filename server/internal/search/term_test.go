package search_test

import (
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/search"
)

// ParseTerm on any input: a refusal is ErrTerm; a term accepted is lower-cased with single spaces and
// no space around it, its LIKE pattern is it with % and _ escaped and wrapped in %, and its digits,
// when it has any, are at least 3 and all digits of it.
func FuzzParseTerm(f *testing.F) {
	for _, s := range []string{"", " ", "John Smith", "+41 (44) 668-18-00", "100%_\\", "Jörg", "a\x00", strings.Repeat("x", 101)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		checkTerm(t, raw)
	})
}

// The same invariants as a property over generated strings (also run without -fuzz).
func TestParseTermProperty(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		checkTerm(rt, rapid.String().Draw(rt, "raw"))
	})
}

type errorer interface {
	Helper()
	Fatalf(format string, args ...any)
}

func checkTerm(t errorer, raw string) {
	t.Helper()
	term, err := search.ParseTerm(raw)
	if err != nil {
		if !errors.Is(err, search.ErrTerm) {
			t.Fatalf("ParseTerm(%q): %v, want ErrTerm", raw, err)
		}
		if strings.TrimSpace(raw) != "" && utf8.RuneCountInString(raw) <= search.MaxTerm && utf8.ValidString(raw) && !hasControl(raw) {
			t.Fatalf("ParseTerm(%q) refused a term within the rules", raw)
		}
		return
	}
	q := term.Q
	switch {
	case q == "" || q != strings.TrimSpace(q) || strings.Contains(q, "  "):
		t.Fatalf("ParseTerm(%q).Q = %q: not trimmed to single spaces", raw, q)
	case q != strings.ToLower(q):
		t.Fatalf("ParseTerm(%q).Q = %q: not lower-cased", raw, q)
	case term.Contains != "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)+"%":
		t.Fatalf("ParseTerm(%q).Contains = %q", raw, term.Contains)
	}
	if term.Starts != strings.TrimPrefix(term.Contains, "%") {
		t.Fatalf("ParseTerm(%q).Starts = %q, Contains %q", raw, term.Starts, term.Contains)
	}
	if want := term.Contains; utf8.RuneCountInString(q) < search.MinAnywhere && term.Pattern() != term.Starts ||
		utf8.RuneCountInString(q) >= search.MinAnywhere && term.Pattern() != want {
		t.Fatalf("ParseTerm(%q).Pattern() = %q", raw, term.Pattern())
	}
	if term.Digits != "" {
		if len(term.Digits) < 3 || strings.Trim(term.Digits, "0123456789") != "" {
			t.Fatalf("ParseTerm(%q).Digits = %q", raw, term.Digits)
		}
	}
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return true
		}
	}
	return false
}

// A phone number is searched by its digits, whatever its punctuation; other terms are not.
func TestParseTermDigits(t *testing.T) {
	for raw, want := range map[string]string{
		"+41 (44) 668-18-00": "41446681800", "668.18.00": "6681800", "12": "", "john 123": "", "0044/20 7946": "0044207946",
	} {
		term, err := search.ParseTerm(raw)
		if err != nil || term.Digits != want {
			t.Errorf("ParseTerm(%q).Digits = %q (%v), want %q", raw, term.Digits, err, want)
		}
	}
}
