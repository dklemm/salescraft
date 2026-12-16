package csvimport_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/csvimport"
	"github.com/chaordic-io/crm/server/internal/customfield"
)

// rowsOf are the data rows of CSV text (a header line first), as Sniff reads them.
func rowsOf(t *testing.T, text string) []csvimport.Row {
	t.Helper()
	f, err := csvimport.Sniff([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return f.Rows
}

func emptyLookups() *csvimport.Lookups {
	return &csvimport.Lookups{
		People: map[string]*csvimport.ExistingPerson{}, Organisations: map[string]*csvimport.ExistingOrganisation{},
		Relationships: map[uuid.UUID]csvimport.ExistingRelationship{}, OpenLeadPeople: map[uuid.UUID]bool{}, OpenLeadOrgs: map[uuid.UUID]bool{},
	}
}

func options(kind csvimport.Kind, line *uuid.UUID) *csvimport.Options {
	return &csvimport.Options{Kind: kind, Line: line, Duplicates: csvimport.DuplicatesFillEmpty, Status: contact.StatusProspect, Basis: contact.BasisCold, Tags: []string{}}
}

func actions(plans []csvimport.ImportRowPlan) []csvimport.Action {
	out := make([]csvimport.Action, len(plans))
	for i := range plans {
		out[i] = plans[i].Action
	}
	return out
}

func codes(p *csvimport.ImportRowPlan) []string {
	var out []string
	for _, e := range p.Errors {
		c := e.Code
		if e.Column != nil {
			c = fmt.Sprintf("%d:%s", *e.Column, c)
		}
		out = append(out, c)
	}
	return out
}

// Each row is a create, a skip (it repeats an earlier row's email address: the first wins) or an error
// with the column and code of each bad cell, never its value (docs/SPEC.md R-3.9.9). Countries are read
// from codes and from names in the 12 locales' languages.
func TestPlanPeopleRows(t *testing.T) {
	m := csvimport.Mapping{csvimport.PersonEmail, csvimport.PersonFirstName, csvimport.PersonLastName, csvimport.PersonCountry, csvimport.PersonPhone, ""}
	rows := rowsOf(t, "Email,First,Last,Country,Phone,Notes\n"+
		"Ada@Example.com,Ada,Lovelace,Deutschland,+44 1,x\n"+ // 2: create, DE from its German name
		"ada@example.com,Ada,L,,,\n"+ // 3: repeats line 2's address: skip
		"not-an-email,Bob,,Atlantis,no digits,\n"+ // 4: three bad cells
		",,,DE,,\n"+ // 5: a country, but no one
		",Cyd,,DEU,,\n"+ // 6: no address, a name: created
		"dee@example.com,,,Schweiz,,\n") // 7: only an address: named by it
	plans := csvimport.Plan(rows, m, options(csvimport.KindPeople, nil), emptyLookups())
	want := []csvimport.Action{csvimport.ActionCreate, csvimport.ActionSkip, csvimport.ActionError, csvimport.ActionError, csvimport.ActionCreate, csvimport.ActionCreate}
	if got := actions(plans); !slices.Equal(got, want) {
		t.Fatalf("actions %v, want %v", got, want)
	}
	if p := plans[0].Person; p.Name != "Ada Lovelace" || p.Action != csvimport.ActionCreate || plans[0].Row != 2 ||
		!slices.Equal(p.Fields, []string{"name", "email", "country", "phone"}) {
		t.Errorf("line 2: %+v", plans[0].Person)
	}
	if got := codes(&plans[2]); !slices.Equal(got, []string{"0:invalid_email", "4:invalid_phone", "3:invalid_country"}) {
		t.Errorf("line 4 errors %v", got)
	}
	if got := codes(&plans[3]); !slices.Equal(got, []string{csvimport.CodeMissingIdentity}) {
		t.Errorf("line 5 errors %v", got)
	}
	if plans[5].Person.Name != "dee@example.com" {
		t.Errorf("line 7 named %q", plans[5].Person.Name)
	}
	c := csvimport.Count(plans)
	if c.Rows != 6 || c.Create != 3 || c.Skip != 1 || c.Error != 2 || c.People.Created != 3 || c.Relationships.Created != 0 {
		t.Errorf("counts %+v", c)
	}
	raw, err := json.Marshal(plans[2])
	if err != nil || strings.Contains(string(raw), "not-an-email") || strings.Contains(string(raw), "Atlantis") {
		t.Errorf("an error row's plan shows its values: %s", raw)
	}
}

// A row matching an existing person fills their empty fields (fill_empty), leaves them (skip) or
// replaces their fields with its non-empty cells (overwrite); an empty cell never clears a field; a
// deleted person is an error (docs/assumptions/inbound.md#a12).
func TestPlanDuplicates(t *testing.T) {
	id := uuid.Must(uuid.NewV7())
	org := uuid.Must(uuid.NewV7())
	lk := emptyLookups()
	lk.People["ada@example.com"] = &csvimport.ExistingPerson{ID: id, Name: "Ada", Title: "CTO", Phones: []string{"+1"}, Custom: contact.Custom{"tier": json.RawMessage(`"gold"`)}}
	lk.People["gone@example.com"] = &csvimport.ExistingPerson{ID: uuid.Must(uuid.NewV7()), Name: "Gone", Deleted: true}
	lk.Organisations["acme.com"] = &csvimport.ExistingOrganisation{ID: org, Name: "Acme", Country: "GB"}
	lk.Defs = []customfield.Def{{EntityType: customfield.EntityPerson, Key: "tier", Type: customfield.TypeText}}
	m := csvimport.Mapping{csvimport.PersonEmail, csvimport.PersonName, csvimport.PersonTitle, csvimport.PersonCountry, csvimport.PersonPhone, "person.custom.tier", csvimport.OrganisationDomain}
	rows := rowsOf(t, "e,n,t,c,p,tier,d\nada@example.com,Ada King,CEO,FR,+2,silver,acme.com\ngone@example.com,,,,,,\n")
	for mode, want := range map[csvimport.Duplicates][]string{
		csvimport.DuplicatesFillEmpty: {"country", "organisation"},
		csvimport.DuplicatesSkip:      {},
		csvimport.DuplicatesOverwrite: {"name", "title", "country", "phone", "custom.tier", "organisation"},
	} {
		opts := options(csvimport.KindPeople, nil)
		opts.Duplicates = mode
		plans := csvimport.Plan(rows, m, opts, lk)
		p := plans[0].Person
		if p == nil || *p.ID != id || !slices.Equal(p.Fields, want) {
			t.Errorf("%s: %+v, want fields %v", mode, p, want)
			continue
		}
		wantAction := csvimport.ActionUpdate
		if len(want) == 0 {
			wantAction = csvimport.ActionUnchanged
		}
		if p.Action != wantAction || plans[0].Action != wantAction {
			t.Errorf("%s: person %s, row %s", mode, p.Action, plans[0].Action)
		}
		if o := plans[0].Organisation; o.Action != csvimport.ActionUnchanged || *o.ID != org {
			t.Errorf("%s: the organisation %+v", mode, o)
		}
		if got := codes(&plans[1]); !slices.Equal(got, []string{csvimport.CodePersonDeleted}) {
			t.Errorf("%s: a deleted person: %v", mode, got)
		}
	}
}

// An overwrite adds the row's phone number only to a person with room for it: one with
// contact.MaxPhones numbers keeps them, as person.update would refuse one more.
func TestPlanPhoneLimit(t *testing.T) {
	full, room := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	phones := make([]string, contact.MaxPhones)
	for i := range phones {
		phones[i] = fmt.Sprintf("+1%d", i)
	}
	lk := emptyLookups()
	lk.People["full@example.com"] = &csvimport.ExistingPerson{ID: full, Name: "Full", Phones: phones}
	lk.People["room@example.com"] = &csvimport.ExistingPerson{ID: room, Name: "Room", Phones: phones[:contact.MaxPhones-1]}
	opts := options(csvimport.KindPeople, nil)
	opts.Duplicates = csvimport.DuplicatesOverwrite
	plans := csvimport.Plan(rowsOf(t, "e,p\nfull@example.com,+99\nroom@example.com,+99\n"), csvimport.Mapping{csvimport.PersonEmail, csvimport.PersonPhone}, opts, lk)
	if p := plans[0].Person; p.Action != csvimport.ActionUnchanged || len(p.Fields) != 0 {
		t.Errorf("a person with %d numbers: %+v", contact.MaxPhones, p)
	}
	if p := plans[1].Person; p.Action != csvimport.ActionUpdate || !slices.Equal(p.Fields, []string{"phone"}) {
		t.Errorf("a person with room for one more: %+v", p)
	}
}

// A people import's rows share an organisation by domain (else name): the first row creates it, later
// ones link to it; with a line every record gets a relationship, the row's own one with its basis
// column (docs/assumptions/inbound.md#a11), existing ones only tags added.
func TestPlanOrganisationsAndRelationships(t *testing.T) {
	line := uuid.Must(uuid.NewV7())
	known, rel := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	lk := emptyLookups()
	lk.People["old@example.com"] = &csvimport.ExistingPerson{ID: known, Name: "Old"}
	lk.Relationships[known] = csvimport.ExistingRelationship{ID: rel, Tags: []string{"vip"}}
	m := csvimport.Mapping{csvimport.PersonEmail, csvimport.OrganisationName, csvimport.OrganisationDomain, csvimport.RelationshipBasis, csvimport.RelationshipTags}
	rows := rowsOf(t, "e,o,d,b,t\n"+
		"a@example.com,Acme,acme.com,Consent,fair\n"+
		"b@example.com,ACME Ltd,www.acme.com,,\n"+
		"c@example.com,Beta,,,\n"+
		"d@example.com,beta,,referral,\n"+
		"old@example.com,Beta,,,vip\n"+
		"e@example.com,,,warm,\n")
	opts := options(csvimport.KindPeople, &line)
	opts.Tags = []string{"expo"}
	plans := csvimport.Plan(rows, m, opts, lk)
	if got := actions(plans); !slices.Equal(got, []csvimport.Action{"create", "create", "create", "create", "update", "error"}) {
		t.Fatalf("actions %v", got)
	}
	if o := plans[1].Organisation; o.Action != csvimport.ActionUnchanged || o.ID != nil || o.Relationship != csvimport.ActionUnchanged {
		t.Errorf("line 3 repeats line 2's organisation: %+v", o)
	}
	if o := plans[3].Organisation; o.Action != csvimport.ActionUnchanged {
		t.Errorf("line 5 repeats line 4's organisation by name: %+v", o)
	}
	if p := plans[0].Person; p.Relationship != csvimport.ActionCreate || plans[0].Organisation.Relationship != csvimport.ActionCreate {
		t.Errorf("line 2: relationships %s %s", p.Relationship, plans[0].Organisation.Relationship)
	}
	if p := plans[4].Person; p.Action != csvimport.ActionUpdate || !slices.Equal(p.Fields, []string{"organisation"}) || p.Relationship != csvimport.ActionUpdate {
		t.Errorf("line 6 links the existing person and tags their relationship: %+v", p)
	}
	if got := codes(&plans[5]); !slices.Equal(got, []string{"3:invalid_contact_basis"}) {
		t.Errorf("line 7: %v", got)
	}
	c := csvimport.Count(plans)
	if c.Organisations.Created != 2 || c.People.Created != 4 || c.People.Updated != 1 || c.Relationships.Created != 6 || c.Relationships.Updated != 1 {
		t.Errorf("counts %+v", c)
	}
}

// A leads import opens a lead per row, titled by its column, else the person's name, else the
// organisation's; a person (or, without one, an organisation) with an open lead in the line gets none
// (docs/assumptions/inbound.md#a104); a required custom field without a value is an error.
func TestPlanLeads(t *testing.T) {
	line := uuid.Must(uuid.NewV7())
	open := uuid.Must(uuid.NewV7())
	lk := emptyLookups()
	lk.People["open@example.com"] = &csvimport.ExistingPerson{ID: open, Name: "Open"}
	lk.OpenLeadPeople[open] = true
	lk.Defs = []customfield.Def{
		{
			EntityType: customfield.EntityLead, Key: "budget", Type: customfield.TypeSingleSelect, Required: true, BusinessLine: &line,
			Options: []customfield.Option{{Key: "low", Label: "Low"}, {Key: "high", Label: "High"}},
		},
	}
	m := csvimport.Mapping{csvimport.PersonEmail, csvimport.PersonName, csvimport.OrganisationName, csvimport.LeadTitle, csvimport.LeadScore, "lead.custom.budget"}
	rows := rowsOf(t, "e,n,o,t,s,b\n"+
		"a@example.com,Ada,,Website,80,high\n"+
		",,Acme,,,LOW\n"+
		"open@example.com,,,,,low\n"+
		"b@example.com,Bob,,,101,medium\n"+
		"c@example.com,Cyd,,,,\n")
	plans := csvimport.Plan(rows, m, options(csvimport.KindLeads, &line), lk)
	if got := actions(plans); !slices.Equal(got, []csvimport.Action{"create", "create", "update", "error", "error"}) {
		t.Fatalf("actions %v", got)
	}
	if l := plans[0].Lead; l.Title != "Website" || *l.Score != 80 || l.Action != csvimport.ActionCreate {
		t.Errorf("line 2 lead %+v", l)
	}
	if l := plans[1].Lead; l.Title != "Acme" || l.Score != nil {
		t.Errorf("line 3 lead %+v", l)
	}
	if l := plans[2].Lead; l.Action != csvimport.ActionUnchanged {
		t.Errorf("line 4 lead %+v", l)
	}
	if got := codes(&plans[3]); !slices.Equal(got, []string{"4:invalid_score", "5:custom_field_invalid"}) {
		t.Errorf("line 5 errors %v", got)
	}
	if e := plans[4].Errors; len(e) != 1 || e[0].Code != csvimport.CodeCustomFieldRequired || e[0].Field != "lead.custom.budget" || e[0].Column != nil {
		t.Errorf("line 6 errors %+v", e)
	}
}

// A mapping the import cannot run with is refused, saying why (import_mapping_invalid).
func TestCheckMapping(t *testing.T) {
	line := uuid.Must(uuid.NewV7())
	defs := []customfield.Def{
		{EntityType: customfield.EntityPerson, Key: "tier", Type: customfield.TypeText},
		{EntityType: customfield.EntityPerson, Key: "old", Type: customfield.TypeText, Archived: true},
		{EntityType: customfield.EntityPerson, Key: "fee", Type: customfield.TypeMoney},
		{EntityType: customfield.EntityLead, Key: "elsewhere", Type: customfield.TypeText, BusinessLine: new(uuid.Must(uuid.NewV7()))},
	}
	header := []string{"a", "b", "c"}
	for name, tc := range map[string]struct {
		m    csvimport.Mapping
		kind csvimport.Kind
		line *uuid.UUID
		want string
	}{
		"fine":                      {csvimport.Mapping{"person.email", "person.custom.tier"}, csvimport.KindPeople, nil, ""},
		"more columns than header":  {csvimport.Mapping{"", "", "", "person.email"}, csvimport.KindPeople, nil, "has 4 columns"},
		"twice":                     {csvimport.Mapping{"person.email", "person.email"}, csvimport.KindPeople, nil, "twice"},
		"no such target":            {csvimport.Mapping{"person.email", "person.shoe_size"}, csvimport.KindPeople, nil, "not a field"},
		"a person in an org import": {csvimport.Mapping{"organisation.name", "person.email"}, csvimport.KindOrganisations, nil, "takes no person"},
		"a lead in a people import": {csvimport.Mapping{"person.email", "lead.title"}, csvimport.KindPeople, nil, "takes no lead"},
		"a relationship, no line":   {csvimport.Mapping{"person.email", "relationship.tags"}, csvimport.KindPeople, nil, "business line"},
		"an archived field":         {csvimport.Mapping{"person.email", "person.custom.old"}, csvimport.KindPeople, nil, "archived"},
		"a money field":             {csvimport.Mapping{"person.email", "person.custom.fee"}, csvimport.KindPeople, nil, "money"},
		"another line's field":      {csvimport.Mapping{"person.email", "lead.custom.elsewhere"}, csvimport.KindLeads, &line, "no lead custom field"},
		"no identity":               {csvimport.Mapping{"person.title"}, csvimport.KindPeople, nil, "email address or name"},
		"no organisation identity":  {csvimport.Mapping{"organisation.country"}, csvimport.KindOrganisations, nil, "name or domain"},
		"a leads import by org":     {csvimport.Mapping{"organisation.domain"}, csvimport.KindLeads, &line, ""},
	} {
		err := csvimport.CheckMapping(tc.m, header, tc.kind, tc.line, defs)
		var ce *command.Error
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tc.want != "" && (!asError(err, &ce) || ce.Code != "import_mapping_invalid" || !strings.Contains(ce.Detail, tc.want)):
			t.Errorf("%s: got %v, want import_mapping_invalid about %q", name, err, tc.want)
		}
	}
}

func asError(err error, target **command.Error) bool {
	ce, ok := err.(*command.Error) //nolint:errorlint // CheckMapping answers the *command.Error itself
	*target = ce
	return ok
}

// SuggestMapping recognises header names in the 12 locales' languages, whatever their case, accents
// and punctuation, and custom fields by key; the generic "name" and "country" are the person's, or
// the organisation's in an organisations import; each target goes to its first column.
func TestSuggestMapping(t *testing.T) {
	line := uuid.Must(uuid.NewV7())
	defs := []customfield.Def{{EntityType: customfield.EntityPerson, Key: "linkedin_url", Type: customfield.TypeURL}}
	for name, tc := range map[string]struct {
		header []string
		kind   csvimport.Kind
		want   csvimport.Mapping
	}{
		"English":   {[]string{"Email", "First Name", "Last Name", "Company", "Website", "Phone", "LinkedIn URL"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "organisation.domain", "person.phone", "person.custom.linkedin_url"}},
		"German":    {[]string{"E-Mail-Adresse", "Vorname", "Nachname", "Firma", "Land", "Telefonnummer"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.country", "person.phone"}},
		"French":    {[]string{"Courriel", "Prénom", "Nom", "Société", "Pays", "Téléphone"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.country", "person.phone"}},
		"Spanish":   {[]string{"Correo electrónico", "Nombre", "Apellidos", "Empresa", "País"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.country"}},
		"Italian":   {[]string{"Indirizzo email", "Nome", "Cognome", "Azienda", "Paese"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.country"}},
		"Swedish":   {[]string{"E-post", "Förnamn", "Efternamn", "Företag", "Titel"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.title"}},
		"Finnish":   {[]string{"Sähköposti", "Etunimi", "Sukunimi", "Yritys", "Maa"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.country"}},
		"Norwegian": {[]string{"E-postadresse", "Fornavn", "Etternavn", "Bedrift", "Telefon"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "person.phone"}},
		"Danish":    {[]string{"E-mail", "Fornavn", "Efternavn", "Virksomhed", "Hjemmeside"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "organisation.domain"}},
		"Dutch":     {[]string{"E-mailadres", "Voornaam", "Achternaam", "Bedrijf", "Website"}, csvimport.KindPeople, csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "organisation.domain"}},
		"organisations read name and country as theirs": {[]string{"Name", "Domain", "Country", "Email"}, csvimport.KindOrganisations, csvimport.Mapping{"organisation.name", "organisation.domain", "organisation.country", ""}},
		"leads, and the first column wins":              {[]string{"Mail", "E-Mail", "Lead", "Score", "Tags", "Status", "Notes"}, csvimport.KindLeads, csvimport.Mapping{"person.email", "", "lead.title", "lead.score", "relationship.tags", "relationship.status", ""}},
	} {
		if got := csvimport.SuggestMapping(tc.header, tc.kind, &line, false, defs); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// A suggestion holds only what the run takes from the caller: no relationship field without a line,
// and no contact basis column for an agent (R-3.9.9, R-3.9.10).
func TestSuggestMappingForTheRun(t *testing.T) {
	line := uuid.Must(uuid.NewV7())
	header := []string{"Email", "Tags", "Status", "Legal basis"}
	for name, tc := range map[string]struct {
		line  *uuid.UUID
		agent bool
		want  csvimport.Mapping
	}{
		"a member, with a line": {&line, false, csvimport.Mapping{"person.email", "relationship.tags", "relationship.status", "relationship.contact_basis"}},
		"an agent, with a line": {&line, true, csvimport.Mapping{"person.email", "relationship.tags", "relationship.status", ""}},
		"without a line":        {nil, false, csvimport.Mapping{"person.email", "", "", ""}},
	} {
		if got := csvimport.SuggestMapping(header, csvimport.KindPeople, tc.line, tc.agent, nil); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// Whatever the header, kind, line and caller, the run takes the mapping SuggestMapping suggests, unless
// nothing in the header says who a row is; and it suggests no contact basis column to an agent.
func TestSuggestMappingProperties(t *testing.T) {
	line := uuid.Must(uuid.NewV7())
	defs := []customfield.Def{
		{EntityType: customfield.EntityPerson, Key: "linkedin_url", Type: customfield.TypeURL},
		{EntityType: customfield.EntityOrganisation, Key: "industry", Type: customfield.TypeText},
		{EntityType: customfield.EntityLead, Key: "budget", Type: customfield.TypeMoney},
		{EntityType: customfield.EntityLead, Key: "source", Type: customfield.TypeText, Archived: true},
	}
	names := []string{
		"Email", "E-Mail", "Name", "First name", "Last name", "Phone", "Title", "Country", "Company", "Domain",
		"Website", "Company country", "Lead", "Score", "Status", "Tags", "Legal basis", "LinkedIn URL", "industry",
		"budget", "source", "Notes", "",
	}
	rapid.Check(t, func(t *rapid.T) {
		header := rapid.SliceOfN(rapid.SampledFrom(names), 1, 12).Draw(t, "header")
		kind := rapid.SampledFrom([]csvimport.Kind{csvimport.KindPeople, csvimport.KindOrganisations, csvimport.KindLeads}).Draw(t, "kind")
		var l *uuid.UUID
		if kind == csvimport.KindLeads || rapid.Bool().Draw(t, "line") {
			l = &line
		}
		agent := rapid.Bool().Draw(t, "agent")
		m := csvimport.SuggestMapping(header, kind, l, agent, defs)
		if agent && slices.Contains(m, csvimport.RelationshipBasis) {
			t.Fatalf("an agent is suggested %q", m)
		}
		err := csvimport.CheckMapping(m, header, kind, l, defs)
		var ce *command.Error
		if err != nil && (!asError(err, &ce) || !strings.HasPrefix(ce.Detail, "map a column to")) {
			t.Fatalf("the run refuses the suggestion %q of %q: %v", m, header, err)
		}
	})
}

// ParseCountry reads alpha-2 and alpha-3 codes and country names in the 12 locales' languages, and
// nothing else.
func TestParseCountry(t *testing.T) {
	for in, want := range map[string]string{
		"de": "DE", "DEU": "DE", "Germany": "DE", "Deutschland": "DE", "Allemagne": "DE", "Alemania": "DE", "Germania": "DE",
		"Tyskland": "DE", "Saksa": "DE", "Duitsland": "DE", " switzerland ": "CH", "Schweiz": "CH", "Suisse": "CH", "Svizzera": "CH",
		"Sveitsi": "CH", "États-Unis": "US", "etats unis": "US", "USA": "US", "UK": "GB", "United Kingdom": "GB", "Storbritannien": "GB",
		"Österreich": "AT", "osterreich": "AT", "Sverige": "SE", "Suomi": "FI", "Norge": "NO", "Danmark": "DK", "Nederland": "NL",
		"Atlantis": "", "": "", "ZZ": "", "XYZ": "", "D": "",
	} {
		got, ok := csvimport.ParseCountry(in)
		if got != want || ok != (want != "") {
			t.Errorf("%q: %q %v, want %q", in, got, ok, want)
		}
	}
}

// Plan is deterministic and keeps the rows' order; a file of one person's rows creates them once and
// skips the rest; the counts add up to the rows.
func TestPlanProperties(t *testing.T) {
	m := csvimport.Mapping{csvimport.PersonEmail, csvimport.PersonName, csvimport.OrganisationDomain, csvimport.PersonCountry}
	cell := func(choices ...string) *rapid.Generator[string] { return rapid.SampledFrom(choices) }
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(0, 40).Draw(t, "rows")
		rows := make([]csvimport.Row, n)
		for i := range rows {
			rows[i] = csvimport.Row{Line: i + 2, Cells: []string{
				cell("", "a@example.com", "B@example.com", "bad", "c@example.com").Draw(t, "email"),
				cell("", "Ada", "Bob").Draw(t, "name"),
				cell("", "acme.com", "beta.io", "bad domain").Draw(t, "domain"),
				cell("", "DE", "France", "Mars").Draw(t, "country"),
			}}
		}
		line := uuid.Must(uuid.NewV7())
		opts := options(csvimport.KindPeople, &line)
		first := csvimport.Plan(rows, m, opts, emptyLookups())
		if again := csvimport.Plan(rows, m, opts, emptyLookups()); !reflect.DeepEqual(first, again) {
			t.Fatal("two plans of the same rows differ")
		}
		emails := map[string]bool{}
		for i := range first {
			if first[i].Row != rows[i].Line {
				t.Fatalf("plan %d is of line %d, not %d", i, first[i].Row, rows[i].Line)
			}
			if first[i].Action == csvimport.ActionCreate && slices.Contains(first[i].Person.Fields, "email") {
				e := strings.ToLower(strings.TrimSpace(rows[i].Cells[0]))
				if emails[e] {
					t.Fatalf("%s created twice", e)
				}
				emails[e] = true
			}
		}
		c := csvimport.Count(first)
		if c.Create+c.Update+c.Unchanged+c.Skip+c.Error != c.Rows || c.Rows != n {
			t.Fatalf("counts %+v of %d rows", c, n)
		}
	})
	rapid.Check(t, func(t *rapid.T) {
		n := rapid.IntRange(1, 50).Draw(t, "rows")
		rows := make([]csvimport.Row, n)
		for i := range rows {
			email := rapid.SampledFrom([]string{"ada@example.com", "ADA@example.com", " ada@Example.com "}).Draw(t, "email")
			rows[i] = csvimport.Row{Line: i + 2, Cells: []string{email, "Ada", "", ""}}
		}
		c := csvimport.Count(csvimport.Plan(rows, m, options(csvimport.KindPeople, nil), emptyLookups()))
		if c.Create != 1 || c.Skip != n-1 || c.People.Created != 1 {
			t.Fatalf("a file of one person's %d rows: %+v", n, c)
		}
	})
}
