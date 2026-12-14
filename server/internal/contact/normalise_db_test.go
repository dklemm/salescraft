package contact_test

import (
	"context"
	"testing"
	"unicode"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// Property (docs/SPEC.md R-3.3.2): every address NormaliseEmail gives back is one person_emails stores:
// Postgres's own lower() leaves it unchanged (app_email_ok), so a normalised address is never refused
// by the table's CHECK, whatever letters (cased, title-case, other scripts) its local part has.
func TestNormalisedEmailsSatisfyTheTable(t *testing.T) {
	d := testutil.NewDB(t)
	letters := rapid.RuneFrom([]rune{'İ', 'ǅ', 'ẞ', 'ß', 'Σ', 'ς', 'K', 'Å', 'ﬀ', '.', '+', '-', '_'},
		unicode.Lu, unicode.Ll, unicode.Lt, unicode.Lo, unicode.Nd)
	check := func(t *rapid.T, email string) {
		var ok bool
		err := d.App.QueryRow(context.Background(), "SELECT app_email_ok($1) AND position('@' IN $1) > 1", email).Scan(&ok)
		if err != nil || !ok {
			t.Fatalf("person_emails refuses the normalised %q (%v)", email, err)
		}
	}
	stored := 0
	rapid.Check(t, func(rt *rapid.T) {
		local := rapid.StringOfN(letters, 1, 30, -1).Draw(rt, "local")
		host := rapid.SampledFrom([]string{"example.com", "Bücher.Example", "SUB.EXAMPLE.CO.UK"}).Draw(rt, "host")
		e, err := contact.NormaliseEmail(local + "@" + host)
		if err != nil {
			return
		}
		check(rt, e)
		stored++
	})
	if stored == 0 {
		t.Error("no generated address was an address: the property checked nothing")
	}
}
