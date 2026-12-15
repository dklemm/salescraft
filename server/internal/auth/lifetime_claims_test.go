package auth_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/chaordic-io/crm/server/internal/auth"
)

// numbers finds the whole numbers a message states.
var numbers = regexp.MustCompile(`\d+`)

// claimsDays checks that a message states the day count, and no other number.
func claimsDays(t *testing.T, where, message string, days int) {
	t.Helper()
	found := numbers.FindAllString(message, -1)
	if len(found) == 0 {
		t.Errorf("%s states no day count: %q", where, message)
	}
	for _, n := range found {
		if n != strconv.Itoa(days) {
			t.Errorf("%s says %s, InviteLifetime is %d days: %q", where, n, days, message)
		}
	}
}

// CLAUDE.md "Claims match the code": what the invite dialog (web/src/i18n/locales/*/members.json,
// invite.description) and the invitation email (internal/i18n/locales, invite.body*) tell people about
// how long the link works is InviteLifetime, in every locale (R-4.5.10, R-4.5.11).
func TestInviteLifetimeClaims(t *testing.T) {
	if auth.InviteLifetime%(24*time.Hour) != 0 {
		t.Fatalf("InviteLifetime %v is not whole days: the texts below claim days", auth.InviteLifetime)
	}
	days := int(auth.InviteLifetime / (24 * time.Hour))

	web, err := filepath.Glob(filepath.Join("..", "..", "..", "web", "src", "i18n", "locales", "*", "members.json"))
	if err != nil || len(web) != 12 {
		t.Fatalf("web members catalogues: %d found, want 12 (%v)", len(web), err)
	}
	for _, path := range web {
		var catalogue struct {
			Invite struct {
				Description string `json:"description"`
			} `json:"invite"`
		}
		read(t, path, &catalogue)
		claimsDays(t, path+" invite.description", catalogue.Invite.Description, days)
	}

	mail, err := filepath.Glob(filepath.Join("..", "i18n", "locales", "*.json"))
	if err != nil || len(mail) != 12 {
		t.Fatalf("mail catalogues: %d found, want 12 (%v)", len(mail), err)
	}
	for _, path := range mail {
		var catalogue map[string]string
		read(t, path, &catalogue)
		for _, key := range []string{"invite.body", "invite.body.account"} {
			message, ok := catalogue[key]
			if !ok {
				t.Errorf("%s has no %s", path, key)
				continue
			}
			claimsDays(t, path+" "+key, message, days)
		}
	}
}

func read(t *testing.T, path string, into any) {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // G304: a path globbed from the repository's own catalogues
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
}
