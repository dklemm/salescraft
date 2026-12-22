// Package i18n holds the server's own texts for people in every supported locale (docs/SPEC.md §5.2):
// the emails it sends, and the names a new workspace's data starts with (pipeline template stages,
// lost reasons; package pipeline), one catalogue per locale in locales/<locale>.json. Every catalogue has
// the same keys with the same {placeholders}; each is written for its market (CLAUDE.md
// "Translations are written for the market, not translated").
package i18n

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// DefaultLocale is used for a locale without a catalogue.
const DefaultLocale = "en-US"

// Locales are the supported locales (docs/SPEC.md §5.2), as the database's app_locale domain holds them.
var Locales = []string{"en-US", "en-GB", "de-CH", "de-DE", "fr", "es", "it", "sv", "fi", "nb", "nl", "da"}

// The message keys.
const (
	InviteSubject = "invite.subject"
	InviteBody    = "invite.body"
	// InviteBodyAccount is the invite for someone who has an account with a password: they accept by
	// signing in with it (R-4.5.13).
	InviteBodyAccount = "invite.body.account"
	// InviteBodyOIDC is the invite in a workspace that signs in with its provider: it names the
	// provider and the workspace's address, and carries no token (docs/SPEC.md R-4.5.35).
	InviteBodyOIDC = "invite.body.oidc"
	// InviteBodyOIDCAccount is the invite in a workspace that signs in with its provider, for someone
	// who has an account: it carries the one-time accept link, the only way their identity at the
	// provider joins them to the workspace (docs/SPEC.md R-4.5.27).
	InviteBodyOIDCAccount = "invite.body.oidc.account"
	ResetSubject          = "reset.subject"
	ResetBody             = "reset.body"
)

//go:embed locales/*.json
var files embed.FS

// catalogues are the messages by locale and key, read once at start.
var catalogues = mustLoad()

func mustLoad() map[string]map[string]string {
	cats, err := load()
	if err != nil {
		panic(err) // the catalogues are embedded: a broken one is a build that must not ship (tested)
	}
	return cats
}

func load() (map[string]map[string]string, error) {
	cats := make(map[string]map[string]string, len(Locales))
	for _, locale := range Locales {
		data, err := files.ReadFile("locales/" + locale + ".json")
		if err != nil {
			return nil, fmt.Errorf("i18n: catalogue %s: %w", locale, err)
		}
		var msgs map[string]string
		if err := json.Unmarshal(data, &msgs); err != nil {
			return nil, fmt.Errorf("i18n: catalogue %s: %w", locale, err)
		}
		cats[locale] = msgs
	}
	return cats, nil
}

var placeholder = regexp.MustCompile(`\{([a-z]+)\}`)

// Placeholders returns the sorted, distinct placeholder names a message uses.
func Placeholders(msg string) []string {
	var names []string
	for _, m := range placeholder.FindAllStringSubmatch(msg, -1) {
		names = append(names, m[1])
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Message returns the message with this key in the locale's catalogue (the default locale's when the
// locale has none), without its placeholders filled in.
func Message(locale, key string) (string, bool) {
	cat, ok := catalogues[locale]
	if !ok {
		cat = catalogues[DefaultLocale]
	}
	msg, ok := cat[key]
	return msg, ok
}

// Keys returns the sorted keys of the locale's catalogue; nil when the locale has none.
func Keys(locale string) []string {
	cat, ok := catalogues[locale]
	if !ok {
		return nil
	}
	keys := make([]string, 0, len(cat))
	for k := range cat {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Render returns the message with its {placeholders} replaced by vars. Values are inserted as they
// are, once: a value that itself looks like a placeholder is not expanded again. A placeholder without
// a value is an error, as is an unknown key.
func Render(locale, key string, vars map[string]string) (string, error) {
	msg, ok := Message(locale, key)
	if !ok {
		return "", fmt.Errorf("i18n: no message %q", key)
	}
	var missing []string
	out := placeholder.ReplaceAllStringFunc(msg, func(m string) string {
		name := m[1 : len(m)-1]
		v, ok := vars[name]
		if !ok {
			missing = append(missing, name)
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("i18n: message %q needs %s", key, strings.Join(missing, ", "))
	}
	return out, nil
}
