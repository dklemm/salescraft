package contact

import (
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

// The limits of contact data.
const (
	// MaxEmail is the longest email address, in bytes (RFC 5321's path limit less its brackets).
	MaxEmail = 254
	// MaxDomain is the longest domain name, in bytes (RFC 1035, without the trailing dot).
	MaxDomain = 253
	// maxLabel is the longest label of a domain name, in bytes.
	maxLabel = 63
	// MaxTag is the longest tag, in characters; MaxTags the most tags a relationship has.
	MaxTag  = 50
	MaxTags = 50
	// MaxPhone is the longest phone number or label, in characters.
	MaxPhone = 50
)

// Why a value is not normalised.
var (
	errEmail   = errors.New("not an email address such as anna@example.com")
	errDomain  = errors.New("not a domain such as example.com")
	errCountry = errors.New("not an ISO 3166-1 alpha-2 country code such as DE")
)

// NormaliseEmail is the form an email address is stored and compared in (docs/SPEC.md R-3.3.2): a
// single bare address (anna@example.com, no display name or angle brackets), surrounding spaces
// dropped, lower-cased, its domain as for NormaliseDomain but keeping a leading www. Normalising a
// normalised address gives it back.
func NormaliseEmail(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 4*MaxEmail {
		return "", errEmail
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || addr.Name != "" || addr.Address != s {
		return "", errEmail
	}
	at := strings.LastIndexByte(s, '@')
	local := strings.ToLower(s[:at])
	host, err := normaliseHost(s[at+1:])
	if err != nil {
		return "", errEmail
	}
	out := local + "@" + host
	// Lower-casing can change a character into one the address syntax does not allow: the result must
	// still be an address, or normalising it again would refuse what was stored.
	if a, err := mail.ParseAddress(out); err != nil || a.Address != out || len(out) > MaxEmail {
		return "", errEmail
	}
	return out, nil
}

// NormaliseDomain is the form an organisation's domain is stored and compared in (docs/SPEC.md
// R-3.3.3): what a web address names (https://www.Example.com/about is example.com), lower-cased,
// without leading www. labels, an internationalised name as its A-label (IDNA 2008 with the UTS #46
// mapping for lookup: bücher.example is xn--bcher-kva.example). It has at least two labels and no
// port, user or IP address. Normalising a normalised domain gives it back.
func NormaliseDomain(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 4*MaxDomain {
		return "", errDomain
	}
	if scheme, rest, ok := strings.Cut(s, "://"); ok {
		if scheme = strings.ToLower(scheme); scheme != "http" && scheme != "https" {
			return "", errDomain
		}
		s = rest
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if strings.ContainsAny(s, "@:") {
		return "", errDomain // a user or a port
	}
	host, err := normaliseHost(s)
	if err != nil {
		return "", errDomain
	}
	for strings.HasPrefix(host, "www.") && strings.Count(host, ".") >= 2 {
		host = host[len("www."):]
	}
	return host, nil
}

// normaliseHost is a host name as its lower-case A-label form, with at least two labels of letters,
// digits and inner hyphens, and a top-level label that is not all digits (no IP address).
func normaliseHost(s string) (string, error) {
	s = strings.TrimSuffix(s, ".")
	host, err := idna.Lookup.ToASCII(s)
	if err != nil {
		return "", fmt.Errorf("idna: %w", err)
	}
	if host == "" || len(host) > MaxDomain {
		return "", errDomain
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return "", errDomain
	}
	for _, l := range labels {
		if !ldhLabel(l) {
			return "", errDomain
		}
	}
	if strings.Trim(labels[len(labels)-1], "0123456789") == "" {
		return "", errDomain
	}
	return host, nil
}

// ldhLabel reports whether l is a label of 1 to 63 lower-case letters, digits and hyphens, neither
// starting nor ending with a hyphen.
func ldhLabel(l string) bool {
	if l == "" || len(l) > maxLabel || l[0] == '-' || l[len(l)-1] == '-' {
		return false
	}
	for i := range len(l) {
		c := l[i]
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
			return false
		}
	}
	return true
}

// NormaliseCountry is a country as stored: an ISO 3166-1 alpha-2 code in capitals (de is DE), or ""
// for a country not known (a blank input).
func NormaliseCountry(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" {
		return "", nil
	}
	if !knownCountry(s) {
		return "", errCountry
	}
	return s, nil
}

// normaliseEmails normalises a list of addresses, dropping repeats (the first stays), so the first is
// the main one.
func normaliseEmails(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, s := range in {
		e, err := NormaliseEmail(s)
		if err != nil {
			return nil, fmt.Errorf("emails: %q is %w", clip(s), err)
		}
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	return out, nil
}

// normaliseDomains normalises a list of domains, dropping repeats (the first stays).
func normaliseDomains(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	for _, s := range in {
		d, err := NormaliseDomain(s)
		if err != nil {
			return nil, fmt.Errorf("domains: %q is %w", clip(s), err)
		}
		if !slices.Contains(out, d) {
			out = append(out, d)
		}
	}
	return out, nil
}

// normaliseTags trims each tag and drops repeats whatever their case (the first stays); a blank tag,
// one longer than MaxTag characters or more than MaxTags tags are refused.
func normaliseTags(in []string) ([]string, error) {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		switch {
		case t == "":
			return nil, errors.New("tags: a tag is blank")
		case utf8.RuneCountInString(t) > MaxTag:
			return nil, fmt.Errorf("tags: %q is longer than %d characters", clip(t), MaxTag)
		case hasControl(t):
			return nil, fmt.Errorf("tags: %q holds a control character", clip(t))
		}
		if k := strings.ToLower(t); !seen[k] {
			seen[k] = true
			out = append(out, t)
		}
	}
	if len(out) > MaxTags {
		return nil, fmt.Errorf("tags: at most %d", MaxTags)
	}
	return out, nil
}

// normalisePhones trims each number and label; a number is 1 to MaxPhone characters with at least one
// digit, a label at most MaxPhone characters; neither holds control characters.
func normalisePhones(in []Phone) ([]Phone, error) {
	out := make([]Phone, 0, len(in))
	for _, p := range in {
		p = Phone{Label: strings.TrimSpace(p.Label), Number: strings.TrimSpace(p.Number)}
		switch {
		case p.Number == "" || utf8.RuneCountInString(p.Number) > MaxPhone || !strings.ContainsAny(p.Number, "0123456789"):
			return nil, fmt.Errorf("phones: %q is not a phone number of 1 to %d characters with digits", clip(p.Number), MaxPhone)
		case utf8.RuneCountInString(p.Label) > MaxPhone:
			return nil, fmt.Errorf("phones: the label %q is longer than %d characters", clip(p.Label), MaxPhone)
		case hasControl(p.Number) || hasControl(p.Label):
			return nil, errors.New("phones: a number or label holds a control character")
		}
		out = append(out, p)
	}
	return out, nil
}

// hasControl reports whether s holds a control character (a line break, a tab, ...).
func hasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

// clip is s cut to a length a refusal may quote.
func clip(s string) string {
	const maxQuoted = 64
	if utf8.RuneCountInString(s) <= maxQuoted {
		return s
	}
	return string([]rune(s)[:maxQuoted]) + "…"
}
