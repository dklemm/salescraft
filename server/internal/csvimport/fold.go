package csvimport

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// fold is s as header names and country names are compared: lower-case, without accents, and with
// only its letters and digits ("E-Mail-Adresse" and "e-mail adresse" both "emailadresse"; "Sähköposti"
// "sahkoposti"). Letters that are not an accented form of another (ß, ø, æ) stay as they are.
func fold(s string) string {
	stripped, _, err := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), s)
	if err != nil {
		stripped = s // the transformers never fail on a valid string; keep the accents if one did
	}
	var b strings.Builder
	for _, r := range strings.ToLower(stripped) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
