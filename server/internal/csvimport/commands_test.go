package csvimport_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/csvimport"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/lead"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/testutil"
)

const peopleCSV = "E-Mail;Vorname;Nachname;Firma;Website;Land;Tags\r\n" +
	"ada@example.com;Ada;Lovelace;Acme;acme.com;Deutschland;expo\r\n" +
	"bob@example.com;Bob;Builder;Acme Ltd;www.acme.com;;\r\n" +
	"not-an-email;Cyd;;;;;\r\n" +
	"ADA@example.com;Ada;Again;;;;\r\n"

// An upload keeps the file and answers what Sniff found with a suggested mapping; its event records the
// file's name, size and SHA-256, never its content or header. The preview with the same choices is
// what the run then does, in one event: people and organisations created, linked, given relationships
// with the line; the file deleted, the rows' errors kept without their values (docs/SPEC.md R-3.9.7, R-3.9.8, R-3.9.9,
// R-3.9.10).
func TestUploadPreviewAndRun(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	res, err := e.run(tn.owner, csvimport.UploadCommand, csvimport.UploadImportInput{
		Kind: csvimport.KindPeople, BusinessLineID: &tn.line, FileName: " contacts.csv ", Content: []byte(peopleCSV),
	})
	if err != nil {
		t.Fatal(err)
	}
	up, _ := res.Output.(csvimport.UploadedImport)
	wantMapping := csvimport.Mapping{"person.email", "person.first_name", "person.last_name", "organisation.name", "organisation.domain", "person.country", "relationship.tags"}
	if up.Status != csvimport.StatusUploaded || up.Encoding != "utf-8" || up.Delimiter != ";" || up.RowCount != 4 || up.FileName != "contacts.csv" ||
		up.SizeBytes != len(peopleCSV) || len(up.Header) != 7 || !slices.Equal(up.SuggestedMapping, wantMapping) || up.Version != 1 ||
		up.CreatedBy.Kind != command.ActorUser || *up.CreatedBy.ID != tn.owner.ID || up.ExpiresAt.Sub(up.CreatedAt) < 6*24*time.Hour {
		t.Fatalf("uploaded %+v", up)
	}
	args, result := e.eventOf(t, tn.ws, res.EventID)
	for _, leak := range []string{"ada@example.com", "Lovelace", "Vorname", `"content":`} {
		if strings.Contains(args+result, leak) {
			t.Errorf("the upload's event holds %q: %s %s", leak, args, result)
		}
	}
	if !strings.Contains(args, up.ContentSHA256) || !strings.Contains(args, `"sizeBytes":`) {
		t.Errorf("the upload's event arguments %s", args)
	}

	detail, err := e.reader.Get(t.Context(), tn.owner, up.ID, time.Now())
	if err != nil || len(detail.Sample) != 4 || detail.Sample[0][0] != "ada@example.com" || !slices.Equal(detail.SuggestedMapping, wantMapping) {
		t.Fatalf("detail %+v, %v", detail, err)
	}
	in := csvimport.RunImportInput{ImportID: up.ID, Mapping: wantMapping, ContactBasis: contact.BasisInbound, Tags: []string{"import"}}
	preview, err := e.reader.Preview(t.Context(), tn.owner, &in, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if c := preview.Counts; c.Rows != 4 || c.Create != 2 || c.Error != 1 || c.Skip != 1 || c.People.Created != 2 || c.Organisations.Created != 1 || c.Relationships.Created != 3 {
		t.Fatalf("preview counts %+v", preview.Counts)
	}

	res, err = e.run(tn.owner, csvimport.RunCommand, in)
	if err != nil {
		t.Fatal(err)
	}
	done, _ := res.Output.(csvimport.Import)
	if done.Status != csvimport.StatusDone || done.Result == nil || done.Result.Counts != preview.Counts || done.Version != 2 ||
		done.Result.ContactBasis != contact.BasisInbound || done.Result.Duplicates != csvimport.DuplicatesFillEmpty {
		t.Fatalf("run %+v", done)
	}
	if errs := done.Result.Errors; len(errs) != 1 || errs[0].Row != 4 || *errs[0].Column != 0 || errs[0].Code != csvimport.CodeInvalidEmail {
		t.Errorf("errors %+v", errs)
	}
	ada := e.personByEmail(t, tn.ws, "ada@example.com")
	if ada.Name != "Ada Lovelace" || ada.Country != "DE" || len(ada.Organisations) != 1 || ada.Organisations[0].Name != "Acme" {
		t.Errorf("Ada %+v", ada)
	}
	if len(ada.Relationships) != 1 || ada.Relationships[0].ContactBasis != contact.BasisInbound || ada.Relationships[0].Status != contact.StatusProspect ||
		!slices.Equal(ada.Relationships[0].Tags, []string{"import", "expo"}) {
		t.Errorf("Ada's relationships %+v", ada.Relationships)
	}
	bob := e.personByEmail(t, tn.ws, "bob@example.com")
	if len(bob.Organisations) != 1 || bob.Organisations[0].OrganisationID != ada.Organisations[0].OrganisationID {
		t.Errorf("Bob works for %+v, not Ada's organisation", bob.Organisations)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM organisations"); n != 1 {
		t.Errorf("%d organisations", n)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM imports WHERE id = $1 AND content IS NULL", up.ID); n != 1 {
		t.Error("the file is still there after the run")
	}
	args, result = e.eventOf(t, tn.ws, res.EventID)
	if strings.Contains(result, "Vorname") || strings.Contains(result, "not-an-email") || strings.Contains(args, "ada@example.com") {
		t.Errorf("the run's event holds the file: %s %s", args, result)
	}
	refs := e.entitiesOf(t, tn.ws, res.EventID)
	if refs[0].Type != "import" || refs[0].ID != up.ID || !hasRef(refs, "person", ada.ID) || !hasRef(refs, "organisation", ada.Organisations[0].OrganisationID) || !hasRef(refs, "relationship", ada.Relationships[0].ID) {
		t.Errorf("the run's event names %+v", refs)
	}

	// The file is gone: no second run, no preview, no sample; discarding changes nothing.
	_, err = e.run(tn.owner, csvimport.RunCommand, in)
	wantCode(t, err, "import_done")
	_, err = e.reader.Preview(t.Context(), tn.owner, &in, time.Now())
	wantCode(t, err, "import_done")
	if d, err := e.reader.Get(t.Context(), tn.owner, up.ID, time.Now()); err != nil || len(d.Sample) != 0 || d.Result == nil {
		t.Errorf("detail after the run %+v, %v", d, err)
	}
	if again := mustRun[csvimport.Import](t, e, tn.owner, csvimport.DiscardCommand, csvimport.ImportTarget{ImportID: up.ID}); again.Status != csvimport.StatusDone || again.Version != 2 {
		t.Errorf("discarding a done import: %+v", again)
	}
}

// A leads import opens a lead per row with source import and the file's score, set by the importer;
// a person with an open lead in the line gets none; rows that match existing people still get one
// (docs/proposals/inbound.md §3; docs/assumptions/inbound.md#a104).
func TestRunLeads(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	known := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Known", Emails: []string{"known@example.com"}})
	open := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Open", Emails: []string{"open@example.com"}})
	mustRun[lead.Lead](t, e, tn.owner, "lead.create", lead.CreateLeadInput{BusinessLineID: tn.line, PersonID: &open.ID})
	up := e.upload(t, tn.owner, csvimport.KindLeads, &tn.line, "email,name,score,lead\nknown@example.com,,70,Expo\nopen@example.com,,,\nnew@example.com,New,,\n")
	done := mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{
		ImportID: up.ID, Mapping: csvimport.Mapping{"person.email", "person.name", "lead.score", "lead.title"}, Tags: []string{"expo"},
	})
	if c := done.Result.Counts; c.Create != 2 || c.Update != 1 || c.Leads.Created != 2 || c.People.Created != 1 || c.Relationships.Created != 3 {
		t.Fatalf("counts %+v", c)
	}
	type leadRow struct {
		title, source string
		score         *int16
		scoreBy       *string
		tags          []string
	}
	var leads []leadRow
	e.query(t, tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
		rows, err := tx.Query(t.Context(), "SELECT title, source, score, score_by_kind, tags FROM leads WHERE source = 'import' ORDER BY title")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var l leadRow
			if err := rows.Scan(&l.title, &l.source, &l.score, &l.scoreBy, &l.tags); err != nil {
				return err
			}
			leads = append(leads, l)
		}
		return rows.Err()
	})
	if len(leads) != 2 || leads[0].title != "Expo" || *leads[0].score != 70 || *leads[0].scoreBy != "user" || leads[1].title != "New" ||
		leads[1].score != nil || !slices.Equal(leads[0].tags, []string{"expo"}) {
		t.Errorf("leads %+v", leads)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM leads WHERE person_id = $1", known.ID); n != 1 {
		t.Errorf("the known person has %d leads", n)
	}
}

// With overwrite, a matched person's fields take the row's non-empty cells; with skip, they stay; with
// fill_empty (the default) only empty fields are filled; and an organisations import matches by domain
// (docs/assumptions/inbound.md#a12).
func TestRunDuplicateModes(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	mustRun[customfield.CustomField](t, e, tn.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityPerson, Key: "tier", Label: "Tier", Type: customfield.TypeText,
	})
	mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Ada", Title: "CTO", Emails: []string{"ada@example.com"}})
	m := csvimport.Mapping{"person.email", "person.name", "person.title", "person.phone", "person.custom.tier"}
	file := "email,name,title,phone,tier\nada@example.com,Ada King,CEO,+44 1,gold\n"
	for _, tc := range []struct {
		mode               csvimport.Duplicates
		name, title, phone string
	}{
		{csvimport.DuplicatesSkip, "Ada", "CTO", ""},
		{csvimport.DuplicatesFillEmpty, "Ada", "CTO", "+44 1"},
		{csvimport.DuplicatesOverwrite, "Ada King", "CEO", "+44 1"},
	} {
		up := e.upload(t, tn.owner, csvimport.KindPeople, nil, file)
		mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: m, Duplicates: tc.mode})
		ada := e.personByEmail(t, tn.ws, "ada@example.com")
		phone := ""
		if len(ada.Phones) > 0 {
			phone = ada.Phones[0].Number
		}
		if ada.Name != tc.name || ada.Title != tc.title || phone != tc.phone || len(ada.Phones) > 1 {
			t.Errorf("%s: %q %q %v", tc.mode, ada.Name, ada.Title, ada.Phones)
		}
	}

	mustRun[contact.OrganisationCreated](t, e, tn.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.com"}})
	up := e.upload(t, tn.owner, csvimport.KindOrganisations, &tn.line, "Company,Domain,Country\nACME Corp,https://www.acme.com/about,France\nBeta,,Suomi\n")
	done := mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
	if c := done.Result.Counts; c.Update != 1 || c.Create != 1 || c.Organisations.Created != 1 || c.Organisations.Updated != 1 || c.Relationships.Created != 2 {
		t.Errorf("organisations: %+v", c)
	}
	var name, country string
	e.query(t, tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT o.name, o.country FROM organisations o JOIN organisation_domains d ON d.organisation_id = o.id WHERE d.domain = 'acme.com'").Scan(&name, &country)
	})
	if name != "Acme" || country != "FR" {
		t.Errorf("Acme filled as %q %q", name, country)
	}
}

// Refusals: what the input's rules refuse, a file that is no CSV, a mapping the import cannot run
// with, a line the actor may not work in, an import of a line hidden from the actor, and an agent that
// would warm a contact; none writes anything.
func TestImportRefusals(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	in := func(kind csvimport.Kind, line *uuid.UUID, name, content string) csvimport.UploadImportInput {
		return csvimport.UploadImportInput{Kind: kind, BusinessLineID: line, FileName: name, Content: []byte(content)}
	}
	for name, tc := range map[string]struct {
		in   csvimport.UploadImportInput
		code string
	}{
		"leads without a line":   {in(csvimport.KindLeads, nil, "a.csv", "email\na@example.com\n"), command.CodeInvalidInput},
		"no such kind":           {in("deals", nil, "a.csv", "email\n"), command.CodeInvalidInput},
		"a file name of 2 lines": {in(csvimport.KindPeople, nil, "a\nb.csv", "email\n"), command.CodeInvalidInput},
		"an empty file":          {in(csvimport.KindPeople, nil, "a.csv", ""), "import_file_invalid"},
		"a file over 5 MiB":      {in(csvimport.KindPeople, nil, "a.csv", strings.Repeat("a", csvimport.MaxFileBytes+1)), "import_file_invalid"},
		"no CSV":                 {in(csvimport.KindPeople, nil, "a.csv", "a\n\"b\n"), "import_file_invalid"},
		"a line not theirs":      {in(csvimport.KindPeople, &tn.line, "a.csv", "email\n"), "business_line_forbidden"},
		"no such line":           {in(csvimport.KindPeople, new(uuid.Must(uuid.NewV7())), "a.csv", "email\n"), "business_line_not_found"},
	} {
		actor := tn.owner
		if name == "a line not theirs" {
			actor = tn.restricted
		}
		_, err := e.run(actor, csvimport.UploadCommand, tc.in)
		wantCode(t, err, tc.code)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM imports"); n != 0 {
		t.Fatalf("refused uploads left %d imports", n)
	}

	up := e.upload(t, tn.owner, csvimport.KindPeople, &tn.line, "email,basis\na@example.com,consent\n")
	_, err := e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: csvimport.Mapping{"person.title"}})
	wantCode(t, err, "import_mapping_invalid")
	_, err = e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email"}, Duplicates: "merge"})
	wantCode(t, err, command.CodeInvalidInput)
	_, err = e.run(tn.restricted, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email"}})
	wantCode(t, err, "import_not_found")
	_, err = e.reader.Get(t.Context(), tn.restricted, up.ID, time.Now())
	wantCode(t, err, "import_not_found")
	if list, lerr := e.reader.List(t.Context(), tn.restricted, time.Now()); lerr != nil || len(list) != 0 {
		t.Errorf("the restricted member lists %+v, %v", list, lerr)
	}
	agent := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: tn.ws, Role: command.RoleMember, Lines: command.AllLines()}
	for _, run := range []csvimport.RunImportInput{
		{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email"}, ContactBasis: contact.BasisConsent},
		{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email", "relationship.contact_basis"}},
	} {
		_, err = e.run(agent, csvimport.RunCommand, run)
		wantCode(t, err, "forbidden")
		_, err = e.reader.Preview(t.Context(), agent, &run, time.Now())
		wantCode(t, err, "forbidden")
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM people"); n != 0 {
		t.Errorf("refused runs created %d people", n)
	}
	// An agent's cold import runs.
	done := mustRun[csvimport.Import](t, e, agent, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email"}})
	if done.Result.Counts.People.Created != 1 {
		t.Errorf("the agent's import %+v", done.Result.Counts)
	}
}

// import.discard deletes an upload's file; an upload past its 7 days is refused, and loses its file
// when the workspace uploads its next import (docs/proposals/inbound.md §3 "imports").
func TestDiscardAndExpiry(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	up := e.upload(t, tn.owner, csvimport.KindPeople, nil, "email\na@example.com\n")
	gone := mustRun[csvimport.Import](t, e, tn.owner, csvimport.DiscardCommand, csvimport.ImportTarget{ImportID: up.ID})
	if gone.Status != csvimport.StatusDiscarded || gone.Version != 2 {
		t.Fatalf("discarded %+v", gone)
	}
	_, err := e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email"}})
	wantCode(t, err, "import_discarded")
	_, err = e.run(tn.owner, csvimport.DiscardCommand, csvimport.ImportTarget{ImportID: uuid.Must(uuid.NewV7())})
	wantCode(t, err, "import_not_found")

	// crmd itself, on a layer dated 8 days back, uploads an import that has expired by now.
	old := time.Now().Add(-8 * 24 * time.Hour)
	dated := newEnvOn(e.store, command.WithDatedClock(func() time.Time { return old }))
	system := &command.Actor{Kind: command.ActorSystem, Workspace: tn.ws}
	stale := mustRun[csvimport.UploadedImport](t, dated, system, csvimport.UploadCommand, csvimport.UploadImportInput{
		Kind: csvimport.KindPeople, FileName: "old.csv", Content: []byte("email\nold@example.com\n"),
	})
	if d, gerr := e.reader.Get(t.Context(), tn.owner, stale.ID, time.Now()); gerr != nil || d.Status != csvimport.StatusExpired || len(d.Sample) != 0 {
		t.Errorf("an upload past its expiry reads as %+v, %v", d.Import, gerr)
	}
	_, err = e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: stale.ID, Mapping: csvimport.Mapping{"person.email"}})
	wantCode(t, err, "import_expired")
	if n := e.count(t, tn.ws, "SELECT count(*) FROM imports WHERE id = $1 AND content IS NOT NULL", stale.ID); n != 1 {
		t.Fatal("the expired upload lost its file before the next upload")
	}
	e.upload(t, tn.owner, csvimport.KindPeople, nil, "email\nnew@example.com\n")
	if n := e.count(t, tn.ws, "SELECT count(*) FROM imports WHERE id = $1 AND content IS NULL AND status = 'expired'", stale.ID); n != 1 {
		t.Error("the next upload left the expired upload's file")
	}
	list, err := e.reader.List(t.Context(), tn.owner, time.Now())
	if err != nil || len(list) != 3 || list[0].FileName != "contacts.csv" || list[2].ID != stale.ID {
		t.Errorf("list %+v, %v", list, err)
	}
}

// Two runs of one import take turns: the second finds it done, and the rows are imported once.
func TestConcurrentRunsImportOnce(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	up := e.upload(t, tn.owner, csvimport.KindPeople, nil, "email\na@example.com\nb@example.com\n")
	in := csvimport.RunImportInput{ImportID: up.ID, Mapping: csvimport.Mapping{"person.email"}}
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			_, err := e.run(tn.owner, csvimport.RunCommand, in)
			errs <- err
		}()
	}
	var done, refused int
	for range 2 {
		switch err := <-errs; {
		case err == nil:
			done++
		case strings.Contains(err.Error(), "import_done"):
			refused++
		default:
			t.Errorf("run: %v", err)
		}
	}
	if done != 1 || refused != 1 || e.count(t, tn.ws, "SELECT count(*) FROM people") != 2 {
		t.Errorf("%d runs, %d refused, %d people", done, refused, e.count(t, tn.ws, "SELECT count(*) FROM people"))
	}
}

// A file of 10000 rows, the most an import takes, runs within the test's time and leaves no file.
func TestImportOfTheLargestFile(t *testing.T) {
	if testing.Short() {
		t.Skip("imports 10000 rows")
	}
	e := newEnv(t)
	tn := e.newTenant(t)
	var b strings.Builder
	b.WriteString("email,name\n")
	for i := range csvimport.MaxRows {
		fmt.Fprintf(&b, "p%d@example.com,Person %d\n", i, i)
	}
	up := e.upload(t, tn.owner, csvimport.KindPeople, nil, b.String())
	start := time.Now()
	done := mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
	if took := time.Since(start); took > 3*time.Minute {
		t.Errorf("the run took %v", took)
	}
	if done.Result.Counts.People.Created != csvimport.MaxRows || e.count(t, tn.ws, "SELECT count(*) FROM imports WHERE content IS NOT NULL") != 0 {
		t.Errorf("counts %+v", done.Result.Counts)
	}
}

// The largest overwrite import of existing people, with phone and domain columns, runs within the
// same budget as the largest create: each matched person is locked and written once, not once per
// field kind (review finding delta1#1, 2026-12-15).
func TestOverwriteImportOfTheLargestFile(t *testing.T) {
	if testing.Short() {
		t.Skip("imports 10000 rows twice")
	}
	e := newEnv(t)
	tn := e.newTenant(t)
	var b strings.Builder
	b.WriteString("email,name\n")
	for i := range csvimport.MaxRows {
		fmt.Fprintf(&b, "p%d@example.com,Person %d\n", i, i)
	}
	up := e.upload(t, tn.owner, csvimport.KindPeople, nil, b.String())
	mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})

	b.Reset()
	b.WriteString("email,name,phone,domain\n")
	for i := range csvimport.MaxRows {
		fmt.Fprintf(&b, "p%d@example.com,Person %d Renamed,+41 44 %06d,c%d.example.com\n", i, i, i, i%100)
	}
	m := csvimport.Mapping{"person.email", "person.name", "person.phone", "organisation.domain"}
	up = e.upload(t, tn.owner, csvimport.KindPeople, nil, b.String())
	start := time.Now()
	done := mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: m, Duplicates: csvimport.DuplicatesOverwrite})
	if took := time.Since(start); took > 3*time.Minute {
		t.Errorf("the run took %v", took)
	}
	if c := done.Result.Counts; c.People.Updated != csvimport.MaxRows || c.People.Created != 0 || c.Organisations.Created != 100 {
		t.Errorf("counts %+v", c)
	}
	last := csvimport.MaxRows - 1
	p := e.personByEmail(t, tn.ws, fmt.Sprintf("p%d@example.com", last))
	if p.Name != fmt.Sprintf("Person %d Renamed", last) || len(p.Phones) != 1 || len(p.Organisations) != 1 || !p.Organisations[0].Primary {
		t.Errorf("the last person: %+v", p)
	}
}

func hasRef(refs []command.EntityRef, typ string, id uuid.UUID) bool {
	return slices.ContainsFunc(refs, func(r command.EntityRef) bool { return r.Type == typ && r.ID == id })
}

// eventOf is the event's arguments and result, as JSON text.
func (e *env) eventOf(t *testing.T, ws, id uuid.UUID) (args, result string) {
	t.Helper()
	e.query(t, ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT arguments::text, result::text FROM events WHERE id = $1", id).Scan(&args, &result)
	})
	return args, result
}

// entitiesOf are the event's entities.
func (e *env) entitiesOf(t *testing.T, ws, id uuid.UUID) []command.EntityRef {
	t.Helper()
	var raw []byte
	e.query(t, ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(t.Context(), "SELECT entities FROM events WHERE id = $1", id).Scan(&raw)
	})
	var refs []command.EntityRef
	if err := json.Unmarshal(raw, &refs); err != nil {
		t.Fatal(err)
	}
	return refs
}

// A row matching an existing person adds its tags to their relationship with the line (status and
// basis left), and to the existing organisation's, and links them to the row's existing organisation, as their main one since they have
// none, through crm-core's entry points; the event names what changed (docs/SPEC.md R-3.9.9,
// R-3.9.10).
func TestRunOnExistingRecords(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	ada := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Ada", Emails: []string{"ada@example.com"}})
	rel := mustRun[contact.Relationship](t, e, tn.owner, "relationship.create", contact.CreateRelationshipInput{
		BusinessLineID: tn.line, PersonID: &ada.ID, Status: contact.StatusCustomer, ContactBasis: contact.BasisConsent, Tags: []string{"vip"},
	})
	acme := mustRun[contact.OrganisationCreated](t, e, tn.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.com"}})
	acmeRel := mustRun[contact.Relationship](t, e, tn.owner, "relationship.create", contact.CreateRelationshipInput{BusinessLineID: tn.line, OrganisationID: &acme.ID})

	up := e.upload(t, tn.owner, csvimport.KindPeople, &tn.line, "Email,Domain,Tags\nada@example.com,acme.com,expo\n")
	res, err := e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
	if err != nil {
		t.Fatal(err)
	}
	done, _ := res.Output.(csvimport.Import)
	if c := done.Result.Counts; c.People.Updated != 1 || c.Relationships.Updated != 2 || c.Relationships.Created != 0 || c.Organisations.Created != 0 {
		t.Errorf("counts %+v", c)
	}
	var (
		tags, acmeTags []string
		status, basis  string
		primaryOrg     uuid.UUID
		primary, links int
	)
	e.query(t, tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
		if err := tx.QueryRow(t.Context(), "SELECT tags, status, contact_basis FROM relationships WHERE id = $1", rel.ID).Scan(&tags, &status, &basis); err != nil {
			return err
		}
		if err := tx.QueryRow(t.Context(), "SELECT tags FROM relationships WHERE id = $1", acmeRel.ID).Scan(&acmeTags); err != nil {
			return err
		}
		return tx.QueryRow(t.Context(), "SELECT count(*), count(*) FILTER (WHERE is_primary), max(organisation_id::text)::uuid FROM person_organisations WHERE person_id = $1", ada.ID).
			Scan(&links, &primary, &primaryOrg)
	})
	if !slices.Equal(tags, []string{"vip", "expo"}) || status != "customer" || basis != "consent" || !slices.Equal(acmeTags, []string{"expo"}) {
		t.Errorf("the relationship: %v %s %s", tags, status, basis)
	}
	if links != 1 || primary != 1 || primaryOrg != acme.ID {
		t.Errorf("links %d, main %d, to %s", links, primary, primaryOrg)
	}
	refs := e.entitiesOf(t, tn.ws, res.EventID)
	if !hasRef(refs, "relationship", rel.ID) || !hasRef(refs, "relationship", acmeRel.ID) || !hasRef(refs, "person", ada.ID) || !hasRef(refs, "organisation", acme.ID) {
		t.Errorf("event entities %v", refs)
	}
}

// A person with a main organisation keeps it: the import's link, decided under their lock by
// person.link_organisation's rules, is a second link that is not their main one.
func TestRunLinkKeepsAMainOrganisationSetMeanwhile(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	ada := mustRun[contact.PersonCreated](t, e, tn.owner, "person.create", contact.CreatePersonInput{Name: "Ada", Emails: []string{"ada@example.com"}})
	acme := mustRun[contact.OrganisationCreated](t, e, tn.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme", Domains: []string{"acme.com"}})
	beta := mustRun[contact.OrganisationCreated](t, e, tn.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Beta", Domains: []string{"beta.io"}})
	main := true
	mustRun[contact.UpdatedPerson](t, e, tn.owner, "person.link_organisation", contact.LinkOrganisationInput{PersonID: ada.ID, OrganisationID: beta.ID, Primary: &main})
	up := e.upload(t, tn.owner, csvimport.KindPeople, nil, "Email,Domain\nada@example.com,acme.com\n")
	mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
	orgs := e.personByEmail(t, tn.ws, "ada@example.com").Organisations
	if len(orgs) != 2 || orgs[0].OrganisationID != beta.ID || !orgs[0].Primary || orgs[1].OrganisationID != acme.ID || orgs[1].Primary {
		t.Errorf("organisations %+v", orgs)
	}
}

// A run keeps the first MaxStoredErrors row errors, in the file's order, and counts the rest
// (R-3.9.10, docs/assumptions/inbound.md#a114).
func TestRunKeepsTheFirstErrors(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	for _, tc := range []struct{ rows, omitted int }{{csvimport.MaxStoredErrors, 0}, {csvimport.MaxStoredErrors + 1, 1}} {
		var b strings.Builder
		b.WriteString("email,name\n")
		for i := range tc.rows {
			fmt.Fprintf(&b, "not-an-email-%d,Person %d\n", i, i)
		}
		up := e.upload(t, tn.owner, csvimport.KindPeople, nil, b.String())
		done := mustRun[csvimport.Import](t, e, tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
		errs := done.Result.Errors
		if len(errs) != csvimport.MaxStoredErrors || done.Result.ErrorsOmitted != tc.omitted || done.Result.Counts.Error != tc.rows {
			t.Errorf("%d rows: %d errors kept, %d omitted, counts %+v", tc.rows, len(errs), done.Result.ErrorsOmitted, done.Result.Counts)
			continue
		}
		if last := errs[len(errs)-1]; last.Row != csvimport.MaxStoredErrors+1 || last.Code != csvimport.CodeInvalidEmail {
			t.Errorf("%d rows: the last error kept is %+v, want line %d's", tc.rows, last, csvimport.MaxStoredErrors+1)
		}
	}
}

// An import in its worst case, a leads import whose every row has a new person, a new organisation
// and their relationships with the line, holds a bounded number of advisory locks per row in its one
// transaction: the run is paused on its last row's address, and the locks it holds then counted. The
// largest file (MaxRows rows) at that rate fits twice over in production's lock table
// (deploy/compose.yml's max_locks_per_transaction times the default max_connections), as the stock
// setting (64) does not (docs/SPEC.md R-3.9.10, §4.6). TestImportOfTheLargestFile runs MaxRows rows.
func TestLargestImportLocks(t *testing.T) {
	if testing.Short() {
		t.Skip("imports 1000 rows")
	}
	e := newEnv(t)
	tn := e.newTenant(t)
	const rows = 1000
	var b strings.Builder
	b.WriteString("email,name,company,domain\n")
	for i := range rows {
		fmt.Fprintf(&b, "p%d@example.com,Person %d,Company %d,c%d.example.com\n", i, i, i, i)
	}
	last := fmt.Sprintf("p%d@example.com", rows-1)
	up := e.upload(t, tn.owner, csvimport.KindLeads, &tn.line, b.String())

	locked, release, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held <- e.store.WithTenant(t.Context(), tn.ws, func(q *db.Queries, _ pgx.Tx) error {
			if err := q.LockContactKey(t.Context(), db.LockContactKeyParams{WorkspaceID: tn.ws, Key: "email:" + last}); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	type outcome struct {
		res command.Result
		err error
	}
	ran := make(chan outcome, 1)
	start := time.Now()
	go func() {
		res, err := e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
		ran <- outcome{res, err}
	}()
	locks := 0
	for deadline := time.Now().Add(2 * time.Minute); locks == 0; {
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("the run never reached its last row")
		}
		time.Sleep(200 * time.Millisecond)
		e.query(t, tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT count(*) FROM pg_locks l WHERE l.locktype = 'advisory' AND l.granted AND l.pid = "+
				"(SELECT w.pid FROM pg_locks w JOIN pg_database d ON d.oid = w.database WHERE d.datname = current_database() AND w.locktype = 'advisory' AND NOT w.granted LIMIT 1)").Scan(&locks)
		})
	}
	close(release)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	out := <-ran
	if out.err != nil {
		t.Fatalf("the run: %v", out.err)
	}
	if took := time.Since(start); took > 2*time.Minute {
		t.Errorf("the run took %v", took)
	}
	done, _ := out.res.Output.(csvimport.Import)
	if c := done.Result.Counts; c.People.Created != rows || c.Organisations.Created != rows || c.Leads.Created != rows || c.Relationships.Created != 2*rows {
		t.Errorf("counts %+v", c)
	}
	// An address, a domain and two relationships per row, the last row's still to come.
	const perRow, defaultMaxConnections = 4, 100
	if locks < perRow*(rows-1) || locks > perRow*rows {
		t.Fatalf("the run holds %d advisory locks after %d rows, not %d per row", locks, rows-1, perRow)
	}
	largest := perRow * csvimport.MaxRows
	if slots := composeLocksPerTransaction(t) * defaultMaxConnections; csvimport.MaxConcurrentRuns*largest > slots {
		t.Errorf("%d of the largest import hold %d advisory locks; production's lock table has %d slots",
			csvimport.MaxConcurrentRuns, csvimport.MaxConcurrentRuns*largest, slots)
	}
}

// composeLocksPerTransaction is the max_locks_per_transaction deploy/compose.yml runs Postgres with,
// which the test container runs with too.
func composeLocksPerTransaction(t *testing.T) int {
	t.Helper()
	raw, err := os.ReadFile("../../../deploy/compose.yml")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`"max_locks_per_transaction=(\d+)"`).FindSubmatch(raw)
	if m == nil {
		t.Fatal("deploy/compose.yml sets no max_locks_per_transaction")
	}
	n, err := strconv.Atoi(string(m[1]))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The test container's lock table is production's (testutil.MaxLocksPerTransaction).
func TestComposeLockTable(t *testing.T) {
	if got := composeLocksPerTransaction(t); got != testutil.MaxLocksPerTransaction {
		t.Errorf("deploy/compose.yml sets max_locks_per_transaction %d; the test container %d", got, testutil.MaxLocksPerTransaction)
	}
}

// At most MaxConcurrentRuns import.run transactions run at once, whatever import or tenant they are of;
// a further run waits for one to end, before its transaction begins, and then runs (docs/SPEC.md
// R-3.9.10, §4.6; the lock table is sized for that many of the largest import). Three runs whose one row
// needs an address a test transaction holds: two reach it and wait for it inside their transactions,
// the third never begins, and all three import once it is released.
func TestRunsAtOnceAreCapped(t *testing.T) {
	e := newEnv(t)
	tn := e.newTenant(t)
	const address = "same@example.com"
	const runs = csvimport.MaxConcurrentRuns + 1
	ups := make([]csvimport.UploadedImport, runs)
	for i := range ups {
		ups[i] = e.upload(t, tn.owner, csvimport.KindPeople, &tn.line, "email,name\n"+address+",Same Person\n")
	}

	locked, release, held := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held <- e.store.WithTenant(t.Context(), tn.ws, func(q *db.Queries, _ pgx.Tx) error {
			if err := q.LockContactKey(t.Context(), db.LockContactKeyParams{WorkspaceID: tn.ws, Key: "email:" + address}); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	}()
	<-locked
	errs := make(chan error, runs)
	for _, up := range ups {
		go func() {
			_, err := e.run(tn.owner, csvimport.RunCommand, csvimport.RunImportInput{ImportID: up.ID, Mapping: up.SuggestedMapping})
			errs <- err
		}()
	}
	waiting := func() int {
		n := 0
		e.query(t, tn.ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database "+
				"WHERE d.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted").Scan(&n)
		})
		return n
	}
	for deadline := time.Now().Add(time.Minute); waiting() < csvimport.MaxConcurrentRuns; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("the runs never reached the address")
		}
	}
	// Time for a third run to reach the address too, were it let in.
	time.Sleep(time.Second)
	got := waiting()
	close(release)
	if err := <-held; err != nil {
		t.Fatal(err)
	}
	for range runs {
		if err := <-errs; err != nil {
			t.Errorf("a run: %v", err)
		}
	}
	if got != csvimport.MaxConcurrentRuns {
		t.Errorf("%d runs waited on the address at once, want %d", got, csvimport.MaxConcurrentRuns)
	}
}
