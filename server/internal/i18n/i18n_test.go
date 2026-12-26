package i18n_test

import (
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/i18n"
)

// Every catalogue has exactly the default locale's keys, each with the same placeholders, and no
// empty message (the translation parity check of the localisation rules).
func TestCataloguesAgree(t *testing.T) {
	keys := i18n.Keys(i18n.DefaultLocale)
	for _, key := range []string{i18n.InviteSubject, i18n.InviteBody, i18n.InviteBodyAccount, i18n.InviteBodyOIDC, i18n.InviteBodyOIDCAccount, i18n.ResetSubject, i18n.ResetBody} {
		if !slices.Contains(keys, key) {
			t.Errorf("the default catalogue has no %s", key)
		}
	}
	for _, locale := range i18n.Locales {
		if got := i18n.Keys(locale); !slices.Equal(got, keys) {
			t.Errorf("%s: keys %v, want exactly %v", locale, got, keys)
		}
		for _, key := range keys {
			want, _ := i18n.Message(i18n.DefaultLocale, key)
			got, ok := i18n.Message(locale, key)
			if !ok || strings.TrimSpace(got) == "" {
				t.Errorf("%s: no message %s", locale, key)
				continue
			}
			if !slices.Equal(i18n.Placeholders(got), i18n.Placeholders(want)) {
				t.Errorf("%s %s: placeholders %v, want %v", locale, key, i18n.Placeholders(got), i18n.Placeholders(want))
			}
		}
	}
}

// Swiss German never uses "ß" (CLAUDE.md, locales).
func TestSwissGermanHasNoEszett(t *testing.T) {
	for _, key := range i18n.Keys("de-CH") {
		if msg, _ := i18n.Message("de-CH", key); strings.Contains(msg, "ß") {
			t.Errorf("de-CH %s contains ß: %q", key, msg)
		}
	}
}

func TestRender(t *testing.T) {
	got, err := i18n.Render("fr", i18n.InviteSubject, map[string]string{"inviter": "Olive", "workspace": "Acme"})
	if err != nil || got != "Olive vous invite à rejoindre Acme" {
		t.Errorf("Render = %q, %v", got, err)
	}
	// A locale without a catalogue falls back to the default.
	if got, err := i18n.Render("xx", i18n.ResetSubject, map[string]string{"workspace": "Acme"}); err != nil || got != "Reset your password for Acme" {
		t.Errorf("fallback = %q, %v", got, err)
	}
	if _, err := i18n.Render("en-US", i18n.InviteSubject, map[string]string{"inviter": "Olive"}); err == nil {
		t.Error("a missing value rendered")
	}
	if i18n.Keys("xx") != nil {
		t.Error("a locale without a catalogue has keys")
	}
	if _, err := i18n.Render("en-US", "no.such.key", nil); err == nil {
		t.Error("an unknown key rendered")
	}
}

// Values are inserted once, whatever they hold: a value that looks like a placeholder (an inviter
// named "{link}") stays as it is and never pulls in another value.
func TestRenderInsertsValuesVerbatim(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		inviter := rapid.String().Draw(t, "inviter")
		workspace := rapid.String().Draw(t, "workspace")
		got, err := i18n.Render("en-US", i18n.InviteSubject, map[string]string{"inviter": inviter, "workspace": workspace, "link": "SECRET"})
		if err != nil {
			t.Fatal(err)
		}
		if want := inviter + " invited you to " + workspace; got != want {
			t.Fatalf("Render = %q, want %q", got, want)
		}
	})
}

// R-4.5.35: in every locale the invite of a workspace that signs in with its provider names the
// inviter, the workspace, the provider and the workspace's address, and nothing else is filled in (no
// token travels with it).
func TestOIDCInviteInEveryLocale(t *testing.T) {
	want := []string{"inviter", "link", "provider", "workspace"}
	vars := map[string]string{"inviter": "Olive", "workspace": "Acme", "provider": "Acme SSO", "link": "https://acme.crm.test"}
	for _, locale := range i18n.Locales {
		msg, _ := i18n.Message(locale, i18n.InviteBodyOIDC)
		if got := i18n.Placeholders(msg); !slices.Equal(got, want) {
			t.Errorf("%s: placeholders %v, want %v", locale, got, want)
		}
		body, err := i18n.Render(locale, i18n.InviteBodyOIDC, vars)
		if err != nil {
			t.Fatalf("%s: %v", locale, err)
		}
		for _, v := range vars {
			if !strings.Contains(body, v) {
				t.Errorf("%s: %q is not in %q", locale, v, body)
			}
		}
		if !strings.Contains(body, "\nhttps://acme.crm.test\n") {
			t.Errorf("%s: the address is not on a line of its own: %q", locale, body)
		}
	}
}

// R-4.5.27, R-4.5.35 (docs/decisions/2026-12-22-an-existing-user-of-another-workspace-is-linked-by-a-provide.md):
// in every locale the invite of a workspace that signs in with its provider, to someone who has an
// account, names the inviter, the workspace and the provider and carries the one-time accept link on a
// line of its own, the only way that account joins with the provider.
func TestOIDCInviteToAnAccountInEveryLocale(t *testing.T) {
	want := []string{"inviter", "link", "provider", "workspace"}
	link := "https://acme.crm.test/accept-invite#token=T0KEN"
	vars := map[string]string{"inviter": "Olive", "workspace": "Acme", "provider": "Acme SSO", "link": link}
	for _, locale := range i18n.Locales {
		msg, _ := i18n.Message(locale, i18n.InviteBodyOIDCAccount)
		if got := i18n.Placeholders(msg); !slices.Equal(got, want) {
			t.Errorf("%s: placeholders %v, want %v", locale, got, want)
		}
		body, err := i18n.Render(locale, i18n.InviteBodyOIDCAccount, vars)
		if err != nil {
			t.Fatalf("%s: %v", locale, err)
		}
		for _, v := range vars {
			if !strings.Contains(body, v) {
				t.Errorf("%s: %q is not in %q", locale, v, body)
			}
		}
		if !strings.Contains(body, "\n"+link+"\n") {
			t.Errorf("%s: the link is not on a line of its own: %q", locale, body)
		}
		if plain, _ := i18n.Message(locale, i18n.InviteBodyOIDC); plain == msg {
			t.Errorf("%s: the invite to an account is the one without a link", locale)
		}
	}
}
