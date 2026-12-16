package csvimport

import (
	"strings"
	"sync"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"github.com/chaordic-io/crm/server/internal/contact"
)

// nameLanguages are the languages of the 12 locales (docs/SPEC.md §5.2) whose country names a file may
// use: CLDR's names, from golang.org/x/text/language/display.
var nameLanguages = []string{"en", "de", "fr", "es", "it", "sv", "fi", "nb", "da", "nl"}

// extraCountryNames are names people write that CLDR's do not cover, folded, by code: data, so a name
// is added here without touching the parser (CLAUDE.md "national rules are data").
var extraCountryNames = map[string][]string{
	"GB": {"uk", "england", "scotland", "wales", "northernireland", "greatbritain", "grossbritannien", "angleterre", "inghilterra", "englanti", "engeland", "storbritannien", "inglaterra"},
	"US": {"usa", "unitedstatesofamerica", "america", "etatsunis", "eeuu"},
	"NL": {"holland"},
	"CH": {"suisse", "svizzera", "schweiz"},
	"AE": {"uae"},
	"CZ": {"czechrepublic"},
	"KR": {"southkorea"},
	"RU": {"russia"},
}

// countryNames is every country name, folded, of nameLanguages with its ISO 3166-1 alpha-2 code: built
// once. A name that two codes share in different languages is left out, so it is never guessed.
var countryNames = sync.OnceValue(func() map[string]string {
	names := map[string]string{}
	ambiguous := map[string]bool{}
	add := func(name, code string) {
		k := fold(name)
		if k == "" || ambiguous[k] {
			return
		}
		if have, ok := names[k]; ok && have != code {
			delete(names, k)
			ambiguous[k] = true
			return
		}
		names[k] = code
	}
	for _, code := range contact.Countries() {
		region, err := language.ParseRegion(code)
		if err != nil {
			continue
		}
		for _, l := range nameLanguages {
			add(display.Regions(language.MustParse(l)).Name(region), code)
		}
		add(display.Self.Name(region), code)
	}
	for code, extra := range extraCountryNames {
		for _, n := range extra {
			add(n, code)
		}
	}
	return names
})

// ParseCountry reads a country as a file gives it: an ISO 3166-1 alpha-2 or alpha-3 code in any case
// ("de", "DEU"), or its name in one of the 12 locales' languages ("Germany", "Deutschland",
// "Allemagne", "Tyskland"; accents and case ignored). It answers the alpha-2 code, or false.
func ParseCountry(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if len(s) == 2 {
		if code, err := contact.NormaliseCountry(s); err == nil && code != "" {
			return code, true
		}
	}
	if len(s) == 3 && isASCIILetters(s) {
		region, err := language.ParseRegion(strings.ToUpper(s))
		if err == nil && region.IsCountry() {
			if code, err := contact.NormaliseCountry(region.String()); err == nil && code != "" {
				return code, true
			}
		}
	}
	code, ok := countryNames()[fold(s)]
	return code, ok
}

func isASCIILetters(s string) bool {
	for i := range len(s) {
		c := s[i] | 0x20
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}
