package store_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The constraints of migration 25 that only the database enforces (docs/SPEC.md R-3.14.1, R-3.14.6):
// the commands validate first, so no other test reaches these guards, and a caller that skips the
// command (an analysis, an import) must still not store a row outreach_decide would misread.
func TestOutreachConstraints(t *testing.T) {
	s, d := newStore(t)
	ws := newWorkspace(t, s)
	in := func(sql string, args ...any) error { return execIn(t, s, ws, sql, args...) }

	const verify = `INSERT INTO outreach_verified_countries (workspace_id, id, country, note, verified_by_kind)
		VALUES ($1, $2, $3, $4, 'user')`
	for what, c := range map[string]struct {
		country, note, constraint string
	}{
		"a lower-case country":         {"fr", "Checked", "outreach_verified_countries_country_check"},
		"a three-letter country":       {"FRA", "Checked", "outreach_verified_countries_country_check"},
		"a blank note":                 {"FR", "  ", "outreach_verified_countries_note_check"},
		"a note of 1,001 characters":   {"FR", strings.Repeat("n", 1001), "outreach_verified_countries_note_check"},
		"an empty note":                {"FR", "", "outreach_verified_countries_note_check"},
		"a country of one letter":      {"F", "Checked", "outreach_verified_countries_country_check"},
		"a country with a digit in it": {"F1", "Checked", "outreach_verified_countries_country_check"},
	} {
		wantCheck(t, in(verify, ws, newID(t), c.country, c.note), c.constraint, what)
	}
	if err := in(verify, ws, newID(t), "FR", strings.Repeat("n", 1000)); err != nil {
		t.Errorf("a note of 1,000 characters: %v", err)
	}

	const rule = `INSERT INTO outreach_workspace_rules (workspace_id, id, key, countries, channels, bases, explanation, created_by_kind)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'user')`
	type wsRule struct {
		key                        string
		countries, channels, bases []*string
		explanation, constraint    string
	}
	str := func(xs ...string) []*string {
		out := make([]*string, len(xs))
		for i := range xs {
			out[i] = &xs[i]
		}
		return out
	}
	many := make([]string, 251)
	for i := range many {
		many[i] = string(rune('A'+i/26%26)) + string(rune('A'+i%26))
	}
	for what, c := range map[string]wsRule{
		"a key with a leading hyphen":   {key: "-no-sms", constraint: "outreach_workspace_rules_key_check"},
		"a key of 65 characters":        {key: "k" + strings.Repeat("e", 64), constraint: "outreach_workspace_rules_key_check"},
		"a key with a space":            {key: "no sms", constraint: "outreach_workspace_rules_key_check"},
		"no countries":                  {key: "r", countries: str(), constraint: "outreach_workspace_rules_countries_check"},
		"251 countries":                 {key: "r", countries: str(many...), constraint: "outreach_workspace_rules_countries_check"},
		"a NULL country":                {key: "r", countries: append(str("FR"), nil), constraint: "outreach_workspace_rules_countries_check"},
		"a lower-case country":          {key: "r", countries: str("fr"), constraint: "outreach_workspace_rules_countries_check"},
		"no channels":                   {key: "r", channels: str(), constraint: "outreach_workspace_rules_channels_check"},
		"an unknown channel":            {key: "r", channels: str("email", "fax"), constraint: "outreach_workspace_rules_channels_check"},
		"no bases":                      {key: "r", bases: str(), constraint: "outreach_workspace_rules_bases_check"},
		"an unknown basis":              {key: "r", bases: str("warm"), constraint: "outreach_workspace_rules_bases_check"},
		"an explanation of 501 letters": {key: "r", explanation: strings.Repeat("x", 501), constraint: "outreach_workspace_rules_explanation_check"},
	} {
		wantCheck(t, in(rule, ws, newID(t), c.key, c.countries, c.channels, c.bases, c.explanation), c.constraint, what)
	}
	// What the constraints let through: 250 countries, every channel and basis, 500 characters.
	if err := in(rule, ws, newID(t), "k"+strings.Repeat("e", 63), str(many[:250]...),
		str("email", "phone", "linkedin", "sms"), str("cold", "inbound", "consent", "existing_customer", "referral"),
		strings.Repeat("x", 500)); err != nil {
		t.Errorf("the largest valid rule: %v", err)
	}

	// The rules the CRM ships, written by the owner (migrations): countries exactly for jurisdiction
	// countries, and permanent computed from the jurisdiction.
	const seeded = `INSERT INTO outreach_rules (rule_set, version, key, position, jurisdiction, countries, overridable, explanation)
		VALUES ('default', 1, $1, $2, $3, $4, true, 'Why')`
	wantCheck(t, ownerExec(t, d.Owner, seeded, "countries-none", 10, "countries", nil), "outreach_rules_countries", "jurisdiction countries without countries")
	wantCheck(t, ownerExec(t, d.Owner, seeded, "any-listed", 11, "any", []string{"FR"}), "outreach_rules_countries", "jurisdiction any with countries")
	wantCheck(t, ownerExec(t, d.Owner, seeded, "unverified-listed", 12, "unverified", []string{"FR"}), "outreach_rules_countries", "jurisdiction unverified with countries")
	wantCheck(t, ownerExec(t, d.Owner, seeded, "lower", 13, "countries", []string{"fr"}), "outreach_rules_countries_check", "a lower-case country")
	for i, j := range []string{"any", "countries", "unverified"} {
		var countries []string
		if j == "countries" {
			countries = []string{"FR"}
		}
		if err := ownerExec(t, d.Owner, seeded, "permanent-"+j, 20+i, j, countries); err != nil {
			t.Fatalf("a rule of jurisdiction %s: %v", j, err)
		}
		var permanent bool
		if err := d.Owner.QueryRow(t.Context(), "SELECT permanent FROM outreach_rules WHERE key = $1", "permanent-"+j).Scan(&permanent); err != nil {
			t.Fatal(err)
		}
		if permanent != (j != "unverified") {
			t.Errorf("jurisdiction %s: permanent %v", j, permanent)
		}
	}
	wantCode(t, ownerExec(t, d.Owner, `UPDATE outreach_rules SET permanent = false WHERE key = 'permanent-any'`), "428C9", "setting permanent")
}

// R-3.14.1, R-3.14.3: a workspace's setting pins its rule set, for the decision and for the rules
// shown alike; a workspace without one uses the newest version of 'default'. Both read one definition
// (outreach_rule_set), so they cannot disagree.
func TestOutreachRuleSetPinned(t *testing.T) {
	s, d := newStore(t)
	pinned, unpinned := newWorkspace(t, s), newWorkspace(t, s)
	for _, sql := range []string{
		`INSERT INTO outreach_rule_sets (key, version, description) VALUES ('test-set', 1, 'Phone only'), ('default', 2, 'Newer')`,
		`INSERT INTO outreach_rules (rule_set, version, key, position, jurisdiction, channels, overridable, explanation)
		 VALUES ('test-set', 1, 'no-phone', 1, 'any', ARRAY['phone'], true, 'No calls'),
		        ('default', 2, 'no-linkedin', 1, 'any', ARRAY['linkedin'], true, 'No LinkedIn')`,
	} {
		if err := ownerExec(t, d.Owner, sql); err != nil {
			t.Fatal(err)
		}
	}
	err := s.WithTenant(t.Context(), pinned, func(q *db.Queries, _ pgx.Tx) error {
		return q.SetOutreachRuleSet(t.Context(), db.SetOutreachRuleSetParams{WorkspaceID: pinned, RuleSet: "test-set", Version: 1})
	})
	if err != nil {
		t.Fatal(err)
	}

	check := func(ws uuid.UUID, wantSet string, wantVersion int32, want map[string][]string) {
		t.Helper()
		err := s.WithTenant(t.Context(), ws, func(q *db.Queries, _ pgx.Tx) error {
			set, err := q.OutreachRuleSet(t.Context())
			if err != nil {
				return err
			}
			if set.Key != wantSet || set.Version != wantVersion {
				t.Errorf("rule set %s v%d, want %s v%d", set.Key, set.Version, wantSet, wantVersion)
			}
			for _, channel := range []string{"email", "phone", "linkedin"} {
				rows, err := q.OutreachDecide(t.Context(), db.OutreachDecideParams{
					Countries: []string{"DE"}, Channel: channel, Basis: "cold", Status: "prospect",
				})
				if err != nil {
					return err
				}
				var got []string
				for _, r := range rows {
					got = append(got, r.Rule)
				}
				if !slices.Equal(got, want[channel]) {
					t.Errorf("%s v%d, cold %s to DE: rules %v, want %v", wantSet, wantVersion, channel, got, want[channel])
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	check(pinned, "test-set", 1, map[string][]string{"phone": {"no-phone"}})
	check(unpinned, "default", 2, map[string][]string{"linkedin": {"no-linkedin"}})
}

// ownerExec runs one statement as the migration owner, which writes the reference data.
func ownerExec(t *testing.T, owner *pgxpool.Pool, sql string, args ...any) error {
	t.Helper()
	_, err := owner.Exec(t.Context(), sql, args...)
	return err
}
