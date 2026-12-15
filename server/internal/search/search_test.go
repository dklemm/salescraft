package search_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/search"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

// R-3.3.9: search finds people by name (also misspelt), email address and phone number,
// organisations by name and domain, deals by title; whatever the case; the best match first.
func TestSearchFinds(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	_, pipe := e.lineWithPipeline(t, owner, "Consulting")
	john := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{
		Name: "John Smith", Emails: []string{"john.smith@acme.example"}, Phones: []contact.Phone{{Number: "+41 (44) 668-18-00"}},
	}).Person
	joanna := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Joanna Smithers"}).Person
	jorg := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Jörg Müller"}).Person
	acme := mustRun[contact.OrganisationCreated](t, e, owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme Corporation", Domains: []string{"acme.example"}}).Organisation
	globex := mustRun[contact.OrganisationCreated](t, e, owner, "organisation.create", contact.CreateOrganisationInput{Name: "Globex", Domains: []string{"globex-industries.example"}}).Organisation
	d := mustRun[deal.Deal](t, e, owner, "deal.create", deal.CreateDealInput{PipelineID: pipe, Title: "Website relaunch"})

	// Each term finds these first, best first (near matches of other records may follow).
	cases := []struct {
		q                  string
		people, orgs, deal []uuid.UUID
	}{
		{q: "John Smith", people: []uuid.UUID{john.ID}},
		{q: "jonh", people: []uuid.UUID{john.ID}},                             // misspelt
		{q: "smith", people: []uuid.UUID{john.ID, joanna.ID}},                 // a word's start; the closer name first
		{q: "JOHN.SMITH@ACME", people: []uuid.UUID{john.ID}},                  // an address, whatever its case
		{q: "668 18 00", people: []uuid.UUID{john.ID}},                        // a phone number, whatever its spacing
		{q: "+41446681800", people: []uuid.UUID{john.ID}},                     // and its punctuation
		{q: "jörg", people: []uuid.UUID{jorg.ID}},                             // beyond ASCII
		{q: "acme", orgs: []uuid.UUID{acme.ID}, people: []uuid.UUID{john.ID}}, // a name, and John's address
		{q: "acme corportion", orgs: []uuid.UUID{acme.ID}},                    // misspelt
		{q: "globex-industries", orgs: []uuid.UUID{globex.ID}},                // a domain
		{q: "relaunch", deal: []uuid.UUID{d.ID}},
		{q: "website relanch", deal: []uuid.UUID{d.ID}},
	}
	for _, c := range cases {
		r := e.find(t, owner, c.q)
		if got := personIDs(r); !startsWith(got, c.people) {
			t.Errorf("%q: people %v, want %v first", c.q, r.People, c.people)
		}
		if got := organisationIDs(r); !startsWith(got, c.orgs) {
			t.Errorf("%q: organisations %v, want %v first", c.q, r.Organisations, c.orgs)
		}
		if got := dealIDs(r); !startsWith(got, c.deal) {
			t.Errorf("%q: deals %v, want %v first", c.q, r.Deals, c.deal)
		}
	}
	// Nothing near: nothing found.
	if r := e.find(t, owner, "zzzzqqq"); len(r.People)+len(r.Organisations)+len(r.Deals) != 0 {
		t.Errorf("zzzzqqq found %+v", r)
	}
	// An unrelated name is not found.
	if got := personIDs(e.find(t, owner, "globex")); slices.Contains(got, jorg.ID) {
		t.Errorf("globex found Jörg")
	}
	// A hit carries what the palette shows.
	r := e.find(t, owner, "john")
	if len(r.People) == 0 || r.People[0].Email != "john.smith@acme.example" || r.People[0].Name != "John Smith" {
		t.Errorf("person hit = %+v", r.People)
	}
	r = e.find(t, owner, "acme corp")
	if len(r.Organisations) != 1 || r.Organisations[0].Domain != "acme.example" {
		t.Errorf("organisation hit = %+v", r.Organisations)
	}
	r = e.find(t, owner, "relaunch")
	if len(r.Deals) != 1 || r.Deals[0].PipelineID != pipe || r.Deals[0].Status != "open" || r.Deals[0].BusinessLineID != d.BusinessLineID {
		t.Errorf("deal hit = %+v", r.Deals)
	}
}

// startsWith reports whether got begins with want, in its order.
func startsWith(got, want []uuid.UUID) bool {
	return len(got) >= len(want) && slices.Equal(got[:len(want)], want)
}

// R-3.3.9: an exact match ranks above a prefix, a prefix above a near spelling; at most 5 of a kind.
func TestSearchRanksAndLimits(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	near := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Annas"}).Person
	prefix := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Anna Berg"}).Person
	exact := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Anna"}).Person
	r := e.find(t, owner, "anna")
	if got := personIDs(r); len(got) < 3 || got[0] != exact.ID || got[1] != prefix.ID && got[1] != near.ID {
		t.Errorf("ranking = %+v", r.People)
	}
	for i := range 8 {
		mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Many " + strings.Repeat("x", i+1)})
	}
	if r = e.find(t, owner, "many"); len(r.People) != search.PerKind {
		t.Errorf("%d people, want at most %d", len(r.People), search.PerKind)
	}
}

// R-3.3.9: one term ranks the whole field first, then its start, the start of one of its words,
// anywhere else in it, and a near spelling last.
func TestSearchRanksByTier(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	var want []uuid.UUID
	for _, name := range []string{"Anan", "Joanna", "Lee Anna", "Annabel Lee", "Anna"} {
		want = append([]uuid.UUID{mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: name}).ID}, want...)
	}
	if got := personIDs(e.find(t, owner, "anna")); !slices.Equal(got, want) {
		t.Errorf("ranking %v, want %v (Anna, Annabel Lee, Lee Anna, Joanna, Anan)", got, want)
	}
}

// A term shorter than search.MinAnywhere finds the start of a field or of one of its words, never the
// middle of a word (R-3.3.9; assumed 2026-12-15, not confirmed; docs/assumptions/crm-core.md#a97): one
// or two letters are part of nearly every record (BenchmarkSearch).
func TestSearchShortTermsMatchStarts(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	anna := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Anna"}).Person
	lee := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Lee Anderson"}).Person
	joanna := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Joanna"}).Person
	for q, want := range map[string][]uuid.UUID{
		"an": {anna.ID, lee.ID}, "a": {anna.ID, lee.ID}, "nn": {}, "jo": {joanna.ID}, "ann": {anna.ID, lee.ID, joanna.ID}, // from 3 characters anywhere (Joanna), and near (Anderson)
	} {
		got := personIDs(e.find(t, owner, q))
		slices.SortFunc(got, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		slices.SortFunc(want, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
}

// R-3.3.9: app_search_score's tier is that of the term's best place in the field: the start of any of
// its words counts, even after an earlier occurrence inside a word ("son" in "jason sonder"), and the
// term's regular expression characters are taken as they are.
func TestSearchScoreTiers(t *testing.T) {
	d := testutil.NewDB(t)
	for _, c := range []struct {
		field, q string
		tier     float64
	}{
		{"son", "son", 3},
		{"sonder", "son", 2},
		{"jason sonder", "son", 1},
		{"joanne annersten", "ann", 1},
		{"anna.berg@example.com", "berg", 1},
		{"jason", "son", 0.5},
		{"c a+b", "a+b", 1},
		{"ca+b", "a+b", 0.5},
		{"c a.b", "a.b", 1},
		{"c axb", "a.b", 0},
		{"x (anna)", "(anna", 1},
		{"x [a]", "[a]", 1},
		{`x a\b`, `a\b`, 1},
		{"x a|b", "a|b", 1},
		{"x ab", "a|b", 0},
	} {
		var tier float64
		err := d.App.QueryRow(t.Context(),
			"SELECT round((app_search_score($1, $2) - word_similarity($2, $1) - similarity($2, $1))::numeric, 2)::float8", c.field, c.q).Scan(&tier)
		if err != nil {
			t.Fatalf("%q in %q: %v", c.q, c.field, err)
		}
		if tier != c.tier {
			t.Errorf("%q in %q: tier %v, want %v", c.q, c.field, tier, c.tier)
		}
	}
}

// R-3.3.9: deleted and merged records are left out; another workspace's records never show.
func TestSearchLeavesOut(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	_, pipe := e.lineWithPipeline(t, owner, "Consulting")
	gone := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Deleted Dora", Emails: []string{"dora@example.com"}}).Person
	mustRun[contact.UpdatedPerson](t, e, owner, "person.delete", contact.PersonInput{PersonID: gone.ID})
	sv := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Merle Survivor"}).Person
	m := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Merle Merged"}).Person
	mustRun[contact.MergedPeople](t, e, owner, "person.merge", contact.MergePeopleInput{SurvivorID: sv.ID, MergedID: m.ID})
	org := mustRun[contact.OrganisationCreated](t, e, owner, "organisation.create", contact.CreateOrganisationInput{Name: "Defunct Ltd", Domains: []string{"defunct.example"}}).Organisation
	mustRun[contact.UpdatedOrganisation](t, e, owner, "organisation.delete", contact.OrganisationInput{OrganisationID: org.ID})
	d := mustRun[deal.Deal](t, e, owner, "deal.create", deal.CreateDealInput{PipelineID: pipe, Title: "Cancelled project"})
	mustRun[deal.UpdatedDeal](t, e, owner, "deal.delete", deal.Target{DealID: d.ID})

	for _, q := range []string{"dora", "defunct", "cancelled project"} {
		if r := e.find(t, owner, q); len(r.People)+len(r.Organisations)+len(r.Deals) != 0 {
			t.Errorf("%q found %+v", q, r)
		}
	}
	if got := personIDs(e.find(t, owner, "merle")); !slices.Equal(got, []uuid.UUID{sv.ID}) {
		t.Errorf("merle: %v, want only the survivor", got)
	}

	_, stranger := e.newWorkspace(t)
	mustRun[contact.PersonCreated](t, e, stranger, "person.create", contact.CreatePersonInput{Name: "Merle Elsewhere"})
	if got := personIDs(e.find(t, owner, "merle")); !slices.Equal(got, []uuid.UUID{sv.ID}) {
		t.Errorf("another workspace's person showed: %v", got)
	}
}

// R-3.3.9: a term is 1 to 100 characters, not blank, without control characters; LIKE's wildcards in
// it are matched as themselves.
func TestSearchTerms(t *testing.T) {
	e := newEnv(t)
	_, owner := e.newWorkspace(t)
	mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Percy Percent"})
	for _, q := range []string{"", "   ", strings.Repeat("a", search.MaxTerm+1), "a\x00b", "a\nb"} {
		if _, err := e.reader.Search(context.Background(), owner, q); !errors.Is(err, search.ErrTerm) {
			t.Errorf("%q: %v, want %s", q, err, search.ErrTerm.Code)
		}
	}
	if r := e.find(t, owner, strings.Repeat("a", search.MaxTerm)); r.People == nil {
		t.Error("a term of the most characters is refused")
	}
	for _, q := range []string{"%", "_", `\`, "%%%"} {
		if r := e.find(t, owner, q); len(r.People) != 0 {
			t.Errorf("%q matched %+v", q, r.People)
		}
	}
	if _, err := e.reader.Search(context.Background(), &command.Actor{}, "x"); err == nil {
		t.Error("a search without a workspace ran")
	}
}

// R-3.3.9: leads are found by title, typo-tolerant, in the lines the reader may see; deleted ones are
// left out.
func TestSearchFindsLeadsOfTheReadersLines(t *testing.T) {
	e := newEnv(t)
	ws, owner := e.newWorkspace(t)
	line, _ := e.lineWithPipeline(t, owner, "Partners")
	hidden, _ := e.lineWithPipeline(t, owner, "Products")
	member := e.member(t, ws, command.RoleMember, line)
	anna := mustRun[contact.PersonCreated](t, e, owner, "person.create", contact.CreatePersonInput{Name: "Anna"}).ID
	seen := mustRun[lead.Lead](t, e, owner, "lead.create", lead.CreateLeadInput{BusinessLineID: line, PersonID: &anna, Title: "Trade fair Basel"})
	mustRun[lead.Lead](t, e, owner, "lead.create", lead.CreateLeadInput{BusinessLineID: hidden, PersonID: &anna, Title: "Trade fair Bern"})
	gone := mustRun[lead.Lead](t, e, owner, "lead.create", lead.CreateLeadInput{BusinessLineID: line, PersonID: &anna, Title: "Trade fair Chur"})
	mustRun[lead.UpdatedLead](t, e, owner, "lead.delete", lead.LeadTarget{LeadID: gone.ID})

	r := e.find(t, member, "trade fiar")
	if len(r.Leads) != 1 || r.Leads[0].ID != seen.ID || r.Leads[0].Title != "Trade fair Basel" || r.Leads[0].Status != "new" {
		t.Errorf("the member found %+v", r.Leads)
	}
	if r = e.find(t, owner, "trade fair"); len(r.Leads) != 2 {
		t.Errorf("the owner found %+v", r.Leads)
	}
}
