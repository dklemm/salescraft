package contact_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/contact"
)

// Email addresses are stored trimmed, lower-cased, their domain as its A-label (docs/SPEC.md R-3.3.2):
// golden cases.
func TestNormaliseEmail(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"anna@example.com", "anna@example.com"},
		{"  Anna.Berg@Example.COM ", "anna.berg@example.com"},
		{"ANNA+crm@sub.example.co.uk", "anna+crm@sub.example.co.uk"},
		{"anna@www.example.com", "anna@www.example.com"}, // an email's domain keeps www.
		{"jörg@bücher.example", "jörg@xn--bcher-kva.example"},
		{"jörg@xn--bcher-kva.example", "jörg@xn--bcher-kva.example"},
	} {
		got, err := contact.NormaliseEmail(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("NormaliseEmail(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	for _, in := range []string{
		"", "   ", "anna", "anna@", "@example.com", "anna@example", "Anna <anna@example.com>", "<anna@example.com>",
		"anna@example.com, bob@example.com", "anna@@example.com", "anna@exa mple.com", "anna@127.0.0.1", "anna@[127.0.0.1]",
		`"anna berg"@example.com`, "anna@-example.com", "anna@example_x.com", "anna@" + strings.Repeat("a", 64) + ".com",
		strings.Repeat("a", 250) + "@example.com", "anna@example.com.",
	} {
		if got, err := contact.NormaliseEmail(in); err == nil {
			t.Errorf("NormaliseEmail(%q) = %q, want a refusal", in, got)
		}
	}
}

// A domain is what a web address names: lower-cased, without www., an internationalised name as its
// A-label (docs/SPEC.md R-3.3.3): golden cases.
func TestNormaliseDomain(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"example.com", "example.com"},
		{" Example.COM ", "example.com"},
		{"www.example.com", "example.com"},
		{"WWW.www.example.com", "example.com"},
		{"www.com", "www.com"}, // www. is dropped only when two labels remain
		{"https://www.Example.com/about?x=1#top", "example.com"},
		{"http://shop.example.co.uk", "shop.example.co.uk"},
		{"HTTPS://example.com", "example.com"},
		{"bücher.example", "xn--bcher-kva.example"},
		{"xn--bcher-kva.example", "xn--bcher-kva.example"},
		{"Straße.example", "xn--strae-oqa.example"}, // IDNA 2008: ß is kept, not mapped to ss
		{"example.com.", "example.com"},
		{"münchen.de/impressum", "xn--mnchen-3ya.de"},
		{"a-b.example", "a-b.example"},
		{"123.example", "123.example"},
		{strings.Repeat("a", 63) + ".example", strings.Repeat("a", 63) + ".example"},
		{"sub." + strings.Repeat("b", 60) + ".tech", "sub." + strings.Repeat("b", 60) + ".tech"},
	} {
		got, err := contact.NormaliseDomain(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("NormaliseDomain(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	for _, in := range []string{
		"", "example", "localhost", "ftp://example.com", "example.com:8080", "user@example.com", "https://user@example.com/",
		"127.0.0.1", "exa mple.com", "-example.com", "example-.com", "exa_mple.com", "example..com", ".example.com",
		strings.Repeat("a", 64) + ".example", "xn--zz.example", "https://", "www.",
	} {
		if got, err := contact.NormaliseDomain(in); err == nil {
			t.Errorf("NormaliseDomain(%q) = %q, want a refusal", in, got)
		}
	}
}

// Countries are ISO 3166-1 alpha-2 codes, in any case, or blank for none.
func TestNormaliseCountry(t *testing.T) {
	for _, tt := range []struct{ in, want string }{{"DE", "DE"}, {"de", "DE"}, {" ch ", "CH"}, {"", ""}, {"  ", ""}, {"gb", "GB"}} {
		got, err := contact.NormaliseCountry(tt.in)
		if err != nil || got != tt.want {
			t.Errorf("NormaliseCountry(%q) = %q, %v; want %q", tt.in, got, err, tt.want)
		}
	}
	// XK (Kosovo) is user-assigned, not officially assigned; UK and EU are exceptionally reserved.
	for _, in := range []string{"UK", "EU", "XK", "DEU", "D", "1A", "ZZ"} {
		if _, err := contact.NormaliseCountry(in); err == nil {
			t.Errorf("NormaliseCountry(%q) accepted", in)
		}
	}
	all := contact.Countries()
	if len(all) != 249 || !slices.IsSorted(all) || len(slices.Compact(slices.Clone(all))) != 249 {
		t.Errorf("%d countries, sorted %v: want the 249 officially assigned codes, sorted, each once", len(all), slices.IsSorted(all))
	}
}

var (
	normalDomain = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)+$`)
	upper        = regexp.MustCompile(`[A-Z]`)
)

// Fuzz: normalising never panics; what it gives back is in normal form (lower-case LDH labels for a
// domain, at most 253 bytes, no leading www.) and normalises to itself, so a stored domain always
// matches the same domain entered again.
func FuzzNormaliseDomain(f *testing.F) {
	for _, s := range []string{
		"example.com", "WWW.Example.COM", "https://www.example.com/x", "bücher.example", "xn--bcher-kva.example",
		"www.www.example.com", "Straße.example", "ＥＸＡＭＰＬＥ．ｃｏｍ", "a..b", "😀.example", "example.com.", "www.com",
		"http://", "x:y@z", "ab--cd.example", "xn--ls8h.la",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		d, err := contact.NormaliseDomain(s)
		if err != nil {
			return
		}
		if !normalDomain.MatchString(d) || len(d) > contact.MaxDomain {
			t.Fatalf("NormaliseDomain(%q) = %q: not a normal domain", s, d)
		}
		if strings.HasPrefix(d, "www.") && strings.Count(d, ".") >= 2 {
			t.Fatalf("NormaliseDomain(%q) = %q keeps a www. it should drop", s, d)
		}
		again, err := contact.NormaliseDomain(d)
		if err != nil || again != d {
			t.Fatalf("NormaliseDomain(%q) = %q, but that normalises to %q, %v", s, d, again, err)
		}
	})
}

// Fuzz: an address normalised is trimmed, has no capitals, at most 254 bytes, and normalises to
// itself.
func FuzzNormaliseEmail(f *testing.F) {
	for _, s := range []string{
		"anna@example.com", " Anna@Example.COM ", "jörg@bücher.example", "a+b@sub.example.co.uk", "Anna <a@b.c>",
		`"x y"@example.com`, "a@b", "İ@example.com", "K@example.com", "ß@example.com", "a@xn--bcher-kva.example",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		e, err := contact.NormaliseEmail(s)
		if err != nil {
			return
		}
		if e != strings.TrimSpace(e) || upper.MatchString(e) || len(e) > contact.MaxEmail || strings.Count(e, "@") < 1 {
			t.Fatalf("NormaliseEmail(%q) = %q: not a normal address", s, e)
		}
		if _, host, _ := strings.Cut(e[strings.LastIndexByte(e, '@'):], "@"); !normalDomain.MatchString(host) {
			t.Fatalf("NormaliseEmail(%q) = %q: the domain is not normal", s, e)
		}
		again, err := contact.NormaliseEmail(e)
		if err != nil || again != e {
			t.Fatalf("NormaliseEmail(%q) = %q, but that normalises to %q, %v", s, e, again, err)
		}
	})
}

// Fuzz: a country normalised is blank or one of the codes, and normalises to itself.
func FuzzNormaliseCountry(f *testing.F) {
	for _, s := range []string{"de", "DE", " ch", "", "uk", "ß", "ǅ"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		c, err := contact.NormaliseCountry(s)
		if err != nil {
			return
		}
		if c != "" && !slices.Contains(contact.Countries(), c) {
			t.Fatalf("NormaliseCountry(%q) = %q: not a code", s, c)
		}
		if again, err := contact.NormaliseCountry(c); err != nil || again != c {
			t.Fatalf("NormaliseCountry(%q) = %q, but that normalises to %q, %v", s, c, again, err)
		}
	})
}
