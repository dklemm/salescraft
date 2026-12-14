package workspace_test

import (
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-3.2.1: A new line takes the first colour no line in use has, then the colours in turn; its currency is
// the usual one of the workspace's default locale unless chosen (docs/SPEC.md §3.2).
func TestCreateBusinessLineDefaults(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	var got []workspace.Colour
	for i := range len(workspace.Colours) + 2 {
		l := mustRun[workspace.BusinessLine](t, e, r.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Line " + string(rune('A'+i))})
		got = append(got, l.Colour)
		if l.DefaultCurrency != "USD" || l.ArchivedAt != nil {
			t.Errorf("line %d: currency %s, archived %v", i, l.DefaultCurrency, l.ArchivedAt)
		}
	}
	want := append(slices.Clone(workspace.Colours), workspace.Colours[0], workspace.Colours[1])
	if !slices.Equal(got, want) {
		t.Errorf("colours %v, want %v", got, want)
	}

	chosen := mustRun[workspace.BusinessLine](t, e, r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "Swiss", Colour: "tomato", DefaultCurrency: "CHF"})
	if chosen.Colour != "tomato" || chosen.DefaultCurrency != "CHF" {
		t.Errorf("chosen %+v", chosen)
	}
	for _, in := range []workspace.CreateBusinessLineInput{
		{Name: "Purple", Colour: "purple"},
		{Name: "Template", PipelineTemplate: "kanban"},
		{Name: "Empty", PipelineTemplate: pipeline.TemplateEmpty},
	} {
		_, err := e.run(r.owner, "business_line.create", in)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	for _, code := range []money.Code{"XXY", "eur", "CLF"} {
		_, err := e.run(r.owner, "business_line.create", workspace.CreateBusinessLineInput{Name: "Money", DefaultCurrency: code})
		wantError(t, err, command.Invalid(money.CodeUnknownCurrency, ""))
	}
}

// The published contract offers exactly the colours the command accepts: every Colour field's enum
// tag lists Colours, in their order.
func TestColourEnumTagsAreColours(t *testing.T) {
	names := make([]string, len(workspace.Colours))
	for i, c := range workspace.Colours {
		names[i] = string(c)
	}
	want := strings.Join(names, ",")
	colour := reflect.TypeFor[workspace.Colour]()
	found := 0
	for _, typ := range []reflect.Type{
		reflect.TypeFor[workspace.BusinessLine](), reflect.TypeFor[workspace.CreateBusinessLineInput](), reflect.TypeFor[workspace.UpdateBusinessLineInput](),
	} {
		for f := range typ.Fields() {
			if f.Type != colour && f.Type != reflect.PointerTo(colour) {
				continue
			}
			found++
			if got := f.Tag.Get("enum"); got != want {
				t.Errorf("%s.%s enum %q, want %q", typ.Name(), f.Name, got, want)
			}
		}
	}
	if found != 3 {
		t.Errorf("%d Colour fields, want 3", found)
	}
}

func TestDefaultCurrency(t *testing.T) {
	for locale, want := range map[string]money.Code{
		"en-US": "USD", "en-GB": "GBP", "de-CH": "CHF", "sv": "SEK", "nb": "NOK", "da": "DKK",
		"de-DE": "EUR", "fr": "EUR", "es": "EUR", "it": "EUR", "fi": "EUR", "nl": "EUR", "xx": "EUR",
	} {
		got := workspace.DefaultCurrency(locale)
		if got != want {
			t.Errorf("DefaultCurrency(%s) = %s, want %s", locale, got, want)
		}
		if _, ok := got.Exponent(); !ok {
			t.Errorf("DefaultCurrency(%s) = %s is no currency", locale, got)
		}
	}
}

// R-3.2.2: docs/assumptions/crm-core.md#a3: creating a line with a template creates its first pipeline in the
// same command and event, named after the line, with the template's stages, and the lost reasons a
// workspace starts with. The event's lines are the new line's.
func TestCreateBusinessLineWithPipeline(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	res, err := e.run(r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "Advisory", PipelineTemplate: pipeline.TemplateConsulting})
	if err != nil {
		t.Fatal(err)
	}
	line, _ := res.Output.(workspace.BusinessLine)
	ps, err := pipeline.NewReader(e.store).Pipelines(t.Context(), r.member, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(ps) != 1 {
		t.Fatalf("pipelines %+v, %v", ps, err)
	}
	if p := ps[0]; p.Name != "Advisory" || p.MotionType != pipeline.MotionConsulting || len(p.Stages) != 5 {
		t.Errorf("pipeline %+v", p)
	}
	var types []string
	for _, ref := range res.Entities {
		types = append(types, ref.Type)
		if ref.Type != "lost_reason" && (ref.BusinessLine == nil || *ref.BusinessLine != line.ID) {
			t.Errorf("entity %+v is not in the new line", ref)
		}
	}
	if len(types) != 1+1+5+6 || types[0] != "business_line" || types[1] != "pipeline" {
		t.Errorf("entities %v", types)
	}
	evs := e.events(t, r.ws)
	last := evs[len(evs)-1]
	if last.Command != "business_line.create" || eventLines(t, e, r.ws, last.ID) != 1 {
		t.Errorf("the event %s has %d lines", last.Command, eventLines(t, e, r.ws, last.ID))
	}

	// A line whose name is taken is refused before any pipeline is made.
	_, err = e.run(r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "advisory", PipelineTemplate: pipeline.TemplateGeneric})
	wantError(t, err, workspace.ErrBusinessLineNameTaken)
}

// R-3.2.2, docs/assumptions/crm-core.md#a3: when the first pipeline cannot be created after the line
// was inserted, the whole command fails with the pipeline's error and writes nothing: no line, no
// pipeline, no lost reasons, no event. A trigger of the test's own refuses the pipeline as a taken
// name would.
func TestCreateBusinessLineRollsBackWhenThePipelineFails(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	su := e.db.Superuser(t)
	_, err := su.Exec(t.Context(), `
		CREATE FUNCTION test_refuse_pipeline() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'refused by the test' USING ERRCODE = 'unique_violation', CONSTRAINT = 'pipelines_name';
		END $$;
		CREATE TRIGGER test_refuse_pipeline BEFORE INSERT ON pipelines
			FOR EACH ROW WHEN (NEW.name = 'Doomed') EXECUTE FUNCTION test_refuse_pipeline();`)
	if err != nil {
		t.Fatal(err)
	}
	count := func(table string) int {
		t.Helper()
		var n int
		q := "SELECT count(*) FROM " + pgx.Identifier{table}.Sanitize() + " WHERE workspace_id = $1"
		if qerr := su.QueryRow(t.Context(), q, r.ws).Scan(&n); qerr != nil {
			t.Fatal(qerr)
		}
		return n
	}
	tables := []string{"business_lines", "pipelines", "stages", "lost_reasons", "events", "event_lines"}
	before := map[string]int{}
	for _, table := range tables {
		before[table] = count(table)
	}
	_, err = e.run(r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "Doomed", PipelineTemplate: pipeline.TemplateConsulting})
	wantError(t, err, pipeline.ErrPipelineNameTaken)
	for _, table := range tables {
		if n := count(table); n != before[table] {
			t.Errorf("%s: %d rows after the failed command, %d before", table, n, before[table])
		}
	}
	// The same line without a pipeline is created: only the pipeline step failed.
	mustRun[workspace.BusinessLine](t, e, r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "Doomed"})
}

// eventLines counts the business lines recorded for the event.
func eventLines(t *testing.T, e env, ws, event uuid.UUID) int {
	t.Helper()
	var n int
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT count(*) FROM event_lines WHERE event_id = $1", event).Scan(&n)
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// R-3.2.1: business_line.update changes the fields given, at the version read.
func TestUpdateBusinessLine(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	id := e.newLine(t, r.owner, "Consulting")
	e.newLine(t, r.owner, "Product X")

	up := mustRun[workspace.UpdatedBusinessLine](t, e, r.admin, "business_line.update", workspace.UpdateBusinessLineInput{
		BusinessLineID: id, Name: new(" Advisory "), DefaultCurrency: new(money.Code("GBP")),
	}, 1)
	want := []command.Change{{Field: "name", From: "Consulting", To: "Advisory"}, {Field: "defaultCurrency", From: money.Code("USD"), To: money.Code("GBP")}}
	if up.Name != "Advisory" || up.Colour != "indigo" || up.DefaultCurrency != "GBP" || up.Version != 2 || !slices.Equal(up.Changes, want) {
		t.Errorf("updated %+v", up)
	}
	colour := mustRun[workspace.UpdatedBusinessLine](t, e, r.owner, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, Colour: new(workspace.Colour("pink"))})
	if colour.Colour != "pink" || colour.Name != "Advisory" || len(colour.Changes) != 1 {
		t.Errorf("recoloured %+v", colour)
	}
	nothing := mustRun[workspace.UpdatedBusinessLine](t, e, r.owner, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, Name: new("Advisory")})
	if len(nothing.Changes) != 0 || nothing.Version != colour.Version {
		t.Errorf("an update that changes nothing: %+v", nothing)
	}

	_, err := e.run(r.owner, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, Name: new("Stale")}, 1)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(r.owner, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, Name: new("PRODUCT X")})
	wantError(t, err, workspace.ErrBusinessLineNameTaken)
	_, err = e.run(r.owner, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: uuid.Must(uuid.NewV7()), Name: new("X")})
	wantError(t, err, workspace.ErrBusinessLineNotFound)
	for _, in := range []workspace.UpdateBusinessLineInput{
		{BusinessLineID: id, Name: new(" ")},
		{BusinessLineID: id, Colour: new(workspace.Colour(""))},
	} {
		_, err = e.run(r.owner, "business_line.update", in)
		wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
	}
	_, err = e.run(r.owner, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, DefaultCurrency: new(money.Code(""))})
	wantError(t, err, command.Invalid(money.CodeUnknownCurrency, ""))

	// Another workspace's line is not found.
	_, other := e.newWorkspace(t)
	_, err = e.run(other, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, Name: new("Mine")})
	wantError(t, err, workspace.ErrBusinessLineNotFound)
}

// R-3.2.1: an archived line keeps its records and name, leaves the list of lines in use and is not changed until restored.
func TestArchiveAndRestoreBusinessLine(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	id := e.newLine(t, r.owner, "Consulting")
	e.newLine(t, r.owner, "Product X")

	arch := mustRun[workspace.UpdatedBusinessLine](t, e, r.admin, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: id}, 1)
	if arch.ArchivedAt == nil || arch.Version != 2 || len(arch.Changes) != 1 || arch.Changes[0].Field != "archivedAt" || arch.Changes[0].To == nil {
		t.Errorf("archived %+v", arch)
	}
	again := mustRun[workspace.UpdatedBusinessLine](t, e, r.admin, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: id})
	if len(again.Changes) != 0 || again.Version != 2 {
		t.Errorf("archiving again changed %+v", again)
	}
	_, err := e.run(r.admin, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: id}, 1)
	wantError(t, err, command.ErrConflict)

	// An archived line leaves the list of lines in use, keeps its name, and is not changed until restored.
	lines, err := e.reader.BusinessLines(t.Context(), r.member, false)
	if err != nil || len(lines) != 1 || lines[0].Name != "Product X" {
		t.Errorf("lines in use %+v, %v", lines, err)
	}
	all, err := e.reader.BusinessLines(t.Context(), r.member, true)
	if err != nil || len(all) != 2 || all[0].ArchivedAt == nil {
		t.Errorf("all lines %+v, %v", all, err)
	}
	_, err = e.run(r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: "consulting"})
	wantError(t, err, workspace.ErrBusinessLineNameTaken)
	_, err = e.run(r.admin, "business_line.update", workspace.UpdateBusinessLineInput{BusinessLineID: id, Name: new("Advisory")})
	wantError(t, err, pipeline.ErrBusinessLineArchived)

	restored := mustRun[workspace.UpdatedBusinessLine](t, e, r.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: id}, 2)
	if restored.ArchivedAt != nil || restored.Version != 3 || len(restored.Changes) != 1 {
		t.Fatalf("restored %+v", restored)
	}
	if to, ok := restored.Changes[0].To.(*time.Time); !ok || to != nil {
		t.Errorf("restored changes %+v, want archivedAt to null", restored.Changes)
	}
	if again := mustRun[workspace.UpdatedBusinessLine](t, e, r.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: id}); len(again.Changes) != 0 {
		t.Errorf("restoring a line in use changed %+v", again.Changes)
	}
	_, err = e.run(r.owner, "business_line.restore", workspace.BusinessLineInput{BusinessLineID: uuid.Must(uuid.NewV7())})
	wantError(t, err, workspace.ErrBusinessLineNotFound)
}

// R-2.1: the line commands are for owners and admins; members and agents are refused.
func TestBusinessLineCommandsAreForOwnersAndAdmins(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	id := e.newLine(t, r.owner, "Consulting")
	inputs := map[string]any{
		"business_line.update":  workspace.UpdateBusinessLineInput{BusinessLineID: id, Name: new("X")},
		"business_line.archive": workspace.BusinessLineInput{BusinessLineID: id},
		"business_line.restore": workspace.BusinessLineInput{BusinessLineID: id},
	}
	for name, in := range inputs {
		for _, a := range []*command.Actor{r.member, asAgent(r.owner), asAgent(r.member)} {
			_, err := e.run(a, name, in)
			wantError(t, err, command.ErrForbidden)
		}
	}
}

// R-2.6: the list of lines shows a member with chosen lines only those, archived or not; the events
// of a line record it, so a reader's timeline can leave out a hidden line's events.
func TestBusinessLinesFollowLineAccess(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	mine, theirs := e.newLine(t, r.owner, "Mine"), e.newLine(t, r.owner, "Theirs")
	restrictedMember := e.addMember(t, r.ws, command.RoleMember, []uuid.UUID{mine})
	mustRun[workspace.UpdatedBusinessLine](t, e, r.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: theirs})
	for _, archived := range []bool{false, true} {
		lines, err := e.reader.BusinessLines(t.Context(), restrictedMember.actor, archived)
		if err != nil || len(lines) != 1 || lines[0].ID != mine {
			t.Errorf("archived=%v: lines %+v, %v", archived, lines, err)
		}
	}
	evs := e.events(t, r.ws)
	if last := evs[len(evs)-1]; last.Command != "business_line.archive" || eventLines(t, e, r.ws, last.ID) != 1 {
		t.Errorf("the archive event %s records %d lines", last.Command, eventLines(t, e, r.ws, last.ID))
	}
}

// A business line's errors are declared once (in package pipeline), so business_line_not_found and
// business_line_archived read the same whichever command reports them.
func TestBusinessLineErrorsAreDeclaredOnce(t *testing.T) {
	if workspace.ErrBusinessLineNotFound != pipeline.ErrBusinessLineNotFound || workspace.ErrBusinessLineArchived != pipeline.ErrBusinessLineArchived {
		t.Error("package workspace declares its own business line errors")
	}
}

// R-3.2.2: the first pipeline is named after the line, so the longest line name is a pipeline name
// too: a line of MaxBusinessLineName characters gets its pipeline, one character more is refused.
func TestLongestLineNameNamesItsPipeline(t *testing.T) {
	e := newEnv(t)
	r := newRoles(t, e)
	name := strings.Repeat("ü", workspace.MaxBusinessLineName)
	line := mustRun[workspace.BusinessLine](t, e, r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: name, PipelineTemplate: pipeline.TemplateGeneric})
	ps, err := pipeline.NewReader(e.store).Pipelines(t.Context(), r.admin, pipeline.Filter{BusinessLine: line.ID})
	if err != nil || len(ps) != 1 || ps[0].Name != name {
		t.Errorf("pipelines %+v, %v", ps, err)
	}
	_, err = e.run(r.admin, "business_line.create", workspace.CreateBusinessLineInput{Name: name + "x", PipelineTemplate: pipeline.TemplateGeneric})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
}
