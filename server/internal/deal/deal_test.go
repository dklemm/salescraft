package deal_test

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// R-3.6.1: deal.create puts a deal in the pipeline's first stage (or the one named), at the top of
// its column, with the line's currency, the creator as owner, the value its motion computes, its
// people and organisation; it records the first stage entered.
func TestCreateDeal(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Advisory", "CHF", pipeline.TemplateConsulting)
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).Organisation
	anna := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna"}).Person

	units := money.MustDecimal("10")
	first := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
		PipelineID: p.ID, Title: "  Strategy review  ", OrganisationID: &acme.ID, ExpectedCloseDate: "2027-03-31",
		Motion: deal.Motion{FeeType: deal.FeeTimeAndMaterials, RateMinor: i64(150_000), RateUnit: deal.RateDay, EstimatedUnits: &units},
		People: []deal.PersonRole{{PersonID: anna.ID, Role: deal.RoleChampion}}, Tags: []string{"Q1", " q1 ", "board"},
	})
	if first.BusinessLineID != line || first.StageID != p.Stages[0].ID || first.MotionType != pipeline.MotionConsulting || first.Title != "Strategy review" {
		t.Errorf("deal %+v", first)
	}
	if first.Currency != "CHF" || first.OwnerID == nil || *first.OwnerID != c.owner.ID || first.Status != deal.StatusOpen {
		t.Errorf("currency %s, owner %v, status %s", first.Currency, first.OwnerID, first.Status)
	}
	if first.ValueMinor != 1_500_000 || first.WeightedValueMinor != 150_000 || first.WinProbability != 10 || len(first.ValueIncomplete) != 0 {
		t.Errorf("value %d, weighted %d at %d %%, incomplete %v", first.ValueMinor, first.WeightedValueMinor, first.WinProbability, first.ValueIncomplete)
	}
	if first.OrganisationName != "Acme" || len(first.People) != 1 || first.People[0].Role != deal.RoleChampion || first.People[0].Name != "Anna" {
		t.Errorf("organisation %q, people %+v", first.OrganisationName, first.People)
	}
	if !slices.Equal(first.Tags, []string{"Q1", "board"}) || first.ExpectedCloseDate != "2027-03-31" || first.Motion.EstimatedUnits.String() != "10" {
		t.Errorf("tags %v, close %s, units %s", first.Tags, first.ExpectedCloseDate, first.Motion.EstimatedUnits)
	}
	changes := e.stageChanges(t, c.ws, first.ID)
	if len(changes) != 1 || changes[0].FromStageID != nil || changes[0].ToStageID != first.StageID || changes[0].ActorKind != "user" {
		t.Errorf("stage changes %+v", changes)
	}

	// A second deal, in a later stage named, priced in EUR, unpriced: its value is 0 and says why.
	second := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{
		PipelineID: p.ID, StageID: &p.Stages[2].ID, Title: "Retainer", Currency: "EUR", Motion: deal.Motion{FeeType: deal.FeeRetainer},
	})
	if second.StageID != p.Stages[2].ID || second.Currency != "EUR" || second.ValueMinor != 0 || !slices.Equal(second.ValueIncomplete, []string{"monthlyFeeMinor", "retainerMonths"}) {
		t.Errorf("second deal %+v", second)
	}
	// New deals come first in their column (docs/assumptions/crm-core.md#a6).
	third := e.newDeal(t, c.owner, &p, "Third", &deal.Motion{})
	if third.Rank >= first.Rank {
		t.Errorf("a new deal ranks %q after %q", third.Rank, first.Rank)
	}
}

// R-3.6.1: deal.create refuses a pipeline, stage, organisation, person, owner, product or currency it
// cannot take, and motion fields of another motion type.
func TestCreateDealRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	saasLine, saas := e.newLine(t, c.owner, "Product", "USD", pipeline.TemplateSaaSSales)
	_, other := e.newLine(t, c.owner, "Other", "EUR", pipeline.TemplateGeneric)
	gone := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Gone"}).Organisation
	e.must(t, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: gone.ID})
	ghost := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Ghost"}).Person
	e.must(t, c.owner, "person.delete", contact.PersonInput{PersonID: ghost.ID})
	product := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Wrong line"})
	restricted := e.member(t, c.ws, command.RoleMember, saasLine)
	none := uuid.Must(uuid.NewV7())

	for _, tc := range []struct {
		name string
		in   deal.CreateDealInput
		want *command.Error
	}{
		{"no such pipeline", deal.CreateDealInput{PipelineID: none, Title: "X"}, pipeline.ErrPipelineNotFound},
		{"a stage of another pipeline", deal.CreateDealInput{PipelineID: p.ID, StageID: &other.Stages[0].ID, Title: "X"}, pipeline.ErrStageNotFound},
		{"a SaaS field on a consulting deal", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Motion: deal.Motion{MRRMinor: i64(1)}}, invalid},
		{"a deleted organisation", deal.CreateDealInput{PipelineID: p.ID, Title: "X", OrganisationID: &gone.ID}, contact.ErrOrganisationDeleted},
		{"no such organisation", deal.CreateDealInput{PipelineID: p.ID, Title: "X", OrganisationID: &none}, contact.ErrOrganisationNotFound},
		{"a deleted person", deal.CreateDealInput{PipelineID: p.ID, Title: "X", People: []deal.PersonRole{{PersonID: ghost.ID}}}, contact.ErrPersonDeleted},
		{"an owner who is no member", deal.CreateDealInput{PipelineID: p.ID, Title: "X", OwnerID: &none}, contact.ErrOwnerNotMember},
		{"an owner without the line", deal.CreateDealInput{PipelineID: p.ID, Title: "X", OwnerID: &restricted.ID}, contact.ErrOwnerNoLineAccess},
		{"a product of another line", deal.CreateDealInput{PipelineID: saas.ID, Title: "X", Motion: deal.Motion{ProductID: &product.ID}}, pipeline.ErrProductNotFound},
		{"an unknown currency", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Currency: "XYZ"}, command.Invalid(money.CodeUnknownCurrency, "")},
		{"a blank title", deal.CreateDealInput{PipelineID: p.ID, Title: "  "}, invalid},
		{"no real date", deal.CreateDealInput{PipelineID: p.ID, Title: "X", ExpectedCloseDate: "2027-02-30"}, invalid},
		{"a person twice", deal.CreateDealInput{PipelineID: p.ID, Title: "X", People: []deal.PersonRole{{PersonID: ghost.ID}, {PersonID: ghost.ID}}}, invalid},
		{"an unknown role", deal.CreateDealInput{PipelineID: p.ID, Title: "X", People: []deal.PersonRole{{PersonID: ghost.ID, Role: "sponsor"}}}, invalid},
		{"too large a value", deal.CreateDealInput{PipelineID: saas.ID, Title: "X", Motion: deal.Motion{MRRMinor: i64(deal.MaxAmountMinor)}}, deal.ErrAmountOutOfRange},
		{"a blank tag", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Tags: []string{" "}}, invalid},
		{"too long a tag", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Tags: []string{strings.Repeat("é", deal.MaxTag+1)}}, invalid},
		{"too many tags", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Tags: distinctTags(deal.MaxTags + 1)}, invalid},
		{"a tag with a NUL", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Tags: []string{"a\x00b"}}, invalid},
		{"a tag with a line break", deal.CreateDealInput{PipelineID: p.ID, Title: "X", Tags: []string{"a\nb"}}, invalid},
		{"a title with a NUL", deal.CreateDealInput{PipelineID: p.ID, Title: "X\x00"}, invalid},
		{"a plan with a NUL", deal.CreateDealInput{PipelineID: saas.ID, Title: "X", Motion: deal.Motion{Plan: "Pro\x00"}}, invalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.run(c.owner, "deal.create", tc.in)
			wantError(t, err, tc.want)
		})
	}

	// The tag limits are inclusive: 50 tags of 50 characters are taken (R-3.6.2).
	tags := distinctTags(deal.MaxTags)
	tags[0] = strings.Repeat("é", deal.MaxTag)
	if d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Tags", Tags: tags}); len(d.Tags) != deal.MaxTags {
		t.Errorf("%d tags kept", len(d.Tags))
	}

	// An archived pipeline takes no deals; nor does an archived line; nor a pipeline without stages.
	e.must(t, c.owner, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: other.ID})
	_, err := e.run(c.owner, "deal.create", deal.CreateDealInput{PipelineID: other.ID, Title: "X"})
	wantError(t, err, pipeline.ErrPipelineArchived)
	empty := mustRun[pipeline.Pipeline](t, e, c.owner, "pipeline.create", pipeline.CreatePipelineInput{
		BusinessLineID: line, Name: "Empty", Template: pipeline.TemplateEmpty, MotionType: pipeline.MotionGeneric,
	})
	_, err = e.run(c.owner, "deal.create", deal.CreateDealInput{PipelineID: empty.ID, Title: "X"})
	wantError(t, err, deal.ErrPipelineHasNoStages)
	e.must(t, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: saasLine})
	_, err = e.run(c.owner, "deal.create", deal.CreateDealInput{PipelineID: saas.ID, Title: "X"})
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	// An archived product is not taken.
	live, lp := e.newLine(t, c.owner, "Live", "USD", pipeline.TemplateSaaSSales)
	old := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: live, Name: "Old"})
	e.must(t, c.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: old.ID})
	_, err = e.run(c.owner, "deal.create", deal.CreateDealInput{PipelineID: lp.ID, Title: "X", Motion: deal.Motion{ProductID: &old.ID}})
	wantError(t, err, pipeline.ErrProductArchived)
}

// R-3.6.2: deal.update changes the fields given at the version read, replaces the motion fields as a
// whole and computes the value again; it answers what changed, which the event keeps.
func TestUpdateDeal(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Product", "USD", pipeline.TemplateSaaSSales)
	product := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Pro"})
	acme := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).Organisation
	mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
		EntityType: customfield.EntityDeal, BusinessLineID: &line, Key: "source", Label: "Source", Type: customfield.TypeText,
	})
	d := e.newDeal(t, c.owner, &p, "Seats", &deal.Motion{MRRMinor: i64(1000), Seats: ptr(5)})
	if d.ValueMinor != 12_000 || d.TCVMinor != nil {
		t.Fatalf("value %d, tcv %v", d.ValueMinor, d.TCVMinor)
	}
	up := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{
		DealID: d.ID, Title: ptr("Seats and more"), OrganisationID: &acme.ID, OwnerID: &uuid.Nil, Currency: "EUR",
		ExpectedCloseDate: ptr("2027-01-15"), Tags: []string{"expansion"},
		Motion: &deal.Motion{ProductID: &product.ID, MRRMinor: i64(2000), TermMonths: ptr(24), Plan: "Pro"},
		Custom: contact.Custom{"source": json.RawMessage(`" referral "`)},
	}, d.Version)
	if up.Title != "Seats and more" || up.OwnerID != nil || up.Currency != "EUR" || up.OrganisationName != "Acme" || up.ExpectedCloseDate != "2027-01-15" {
		t.Errorf("updated %+v", up.Deal)
	}
	if up.ValueMinor != 24_000 || up.TCVMinor == nil || *up.TCVMinor != 48_000 || up.Motion.Seats != nil || up.Motion.Plan != "Pro" {
		t.Errorf("value %d, tcv %v, motion %+v", up.ValueMinor, up.TCVMinor, up.Motion)
	}
	fields := map[string]bool{}
	for _, ch := range up.Changes {
		fields[ch.Field] = true
	}
	for _, f := range []string{"title", "organisationId", "ownerId", "currency", "expectedCloseDate", "tags", "motion.productId", "motion.plan", "motion.seats", "motion.mrrMinor", "motion.termMonths", "valueMinor", "custom.source"} {
		if !fields[f] {
			t.Errorf("no change of %s in %+v", f, up.Changes)
		}
	}
	if len(up.Changes) != 13 || string(up.Custom["source"]) != `"referral"` {
		t.Errorf("changes %+v, custom %s", up.Changes, up.Custom["source"])
	}
	// The same values again change nothing; a stale version is a conflict.
	again := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Title: ptr("Seats and more"), Currency: "EUR"}, up.Version)
	if len(again.Changes) != 0 || again.Version != up.Version {
		t.Errorf("an update changing nothing: %+v, version %d", again.Changes, again.Version)
	}
	_, err := e.run(c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Title: ptr("Late")}, d.Version)
	wantError(t, err, command.ErrConflict)
	_, err = e.run(c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Motion: &deal.Motion{AmountMinor: i64(1)}})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Custom: contact.Custom{"nope": json.RawMessage(`1`)}})
	wantError(t, err, invalid)
	_, err = e.run(c.owner, "deal.update", deal.UpdateDealInput{DealID: uuid.Must(uuid.NewV7()), Title: ptr("X")})
	wantError(t, err, deal.ErrDealNotFound)
	// The organisation is removed with the nil id.
	cleared := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, OrganisationID: &uuid.Nil, ExpectedCloseDate: ptr("")})
	if cleared.OrganisationID != nil || cleared.ExpectedCloseDate != "" {
		t.Errorf("cleared %+v", cleared.Deal)
	}
}

// R-3.6.2: deal.update refuses what deal.create refuses (a blank title, no real date, an unknown
// currency, bad tags, a deleted organisation, an owner without the line, an archived product the deal
// does not hold), and leaves the deal as it was.
func TestUpdateDealRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Product", "USD", pipeline.TemplateSaaSSales)
	other, _ := e.newLine(t, c.owner, "Other", "EUR", pipeline.TemplateGeneric)
	gone := mustRun[contact.OrganisationCreated](t, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Gone"}).Organisation
	e.must(t, c.owner, "organisation.delete", contact.OrganisationInput{OrganisationID: gone.ID})
	restricted := e.member(t, c.ws, command.RoleMember, other)
	old := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Old"})
	e.must(t, c.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: old.ID})
	d := e.newDeal(t, c.owner, &p, "Seats", &deal.Motion{MRRMinor: i64(1000)})
	for _, tc := range []struct {
		name string
		in   deal.UpdateDealInput
		want *command.Error
	}{
		{"a blank title", deal.UpdateDealInput{Title: ptr("  ")}, invalid},
		{"a title with a NUL", deal.UpdateDealInput{Title: ptr("a\x00b")}, invalid},
		{"no real date", deal.UpdateDealInput{ExpectedCloseDate: ptr("2027-02-30")}, invalid},
		{"an unknown currency", deal.UpdateDealInput{Currency: "XYZ"}, command.Invalid(money.CodeUnknownCurrency, "")},
		{"a blank tag", deal.UpdateDealInput{Tags: []string{""}}, invalid},
		{"a tag with a NUL", deal.UpdateDealInput{Tags: []string{"a\x00b"}}, invalid},
		{"a deleted organisation", deal.UpdateDealInput{OrganisationID: &gone.ID}, contact.ErrOrganisationDeleted},
		{"an owner without the line", deal.UpdateDealInput{OwnerID: &restricted.ID}, contact.ErrOwnerNoLineAccess},
		{"an archived product", deal.UpdateDealInput{Motion: &deal.Motion{ProductID: &old.ID, MRRMinor: i64(1000)}}, pipeline.ErrProductArchived},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.DealID = d.ID
			_, err := e.run(c.owner, "deal.update", tc.in)
			wantError(t, err, tc.want)
			if got := e.deal(t, c.owner, d.ID); got.Version != d.Version {
				t.Errorf("version %d, want %d", got.Version, d.Version)
			}
		})
	}
}

// A deal keeps the product it holds once the product is archived: its other motion fields still
// change with the product given again; only a newly named archived product is refused (an
// assumption, not confirmed: docs/assumptions/crm-core.md).
func TestUpdateKeepsAnArchivedProductTheDealHolds(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Product", "USD", pipeline.TemplateSaaSSales)
	pro := mustRun[pipeline.Product](t, e, c.owner, "product.create", pipeline.CreateProductInput{BusinessLineID: line, Name: "Pro"})
	d := e.newDeal(t, c.owner, &p, "Seats", &deal.Motion{ProductID: &pro.ID, MRRMinor: i64(1000), Seats: ptr(5)})
	e.must(t, c.owner, "product.archive", pipeline.ArchiveProductInput{ProductID: pro.ID})
	up := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{
		DealID: d.ID, Motion: &deal.Motion{ProductID: &pro.ID, MRRMinor: i64(1000), Seats: ptr(6)},
	}, d.Version)
	if up.Motion.ProductID == nil || *up.Motion.ProductID != pro.ID || up.Motion.Seats == nil || *up.Motion.Seats != 6 {
		t.Errorf("motion %+v", up.Motion)
	}
}

// A change of currency to one with another number of digits after the point is refused while the
// deal holds amounts, unless the motion fields are given with it in the new currency; one with as many
// digits keeps the amounts (an assumption, not confirmed: docs/assumptions/crm-core.md).
func TestUpdateCurrencyOfAnotherScale(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	d := e.newDeal(t, c.owner, &p, "Audit", &deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(100_000)})
	_, err := e.run(c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Currency: "JPY"})
	wantError(t, err, invalid)
	if !strings.Contains(err.Error(), "motion.fixedFeeMinor") {
		t.Errorf("the refusal does not name the amount: %v", err)
	}
	if got := e.deal(t, c.owner, d.ID); got.Currency != "EUR" || got.Version != d.Version {
		t.Errorf("refused, yet %s at version %d", got.Currency, got.Version)
	}
	chf := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Currency: "CHF"})
	if chf.Currency != "CHF" || chf.ValueMinor != 100_000 {
		t.Errorf("EUR to CHF: %s %d", chf.Currency, chf.ValueMinor)
	}
	jpy := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{
		DealID: d.ID, Currency: "JPY", Motion: &deal.Motion{FeeType: deal.FeeFixed, FixedFeeMinor: i64(160_000)},
	})
	if jpy.Currency != "JPY" || jpy.ValueMinor != 160_000 {
		t.Errorf("CHF to JPY with the motion: %s %d", jpy.Currency, jpy.ValueMinor)
	}
	// A deal holding no amounts changes currency freely.
	empty := e.newDeal(t, c.owner, &p, "Empty", &deal.Motion{})
	if up := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.update", deal.UpdateDealInput{DealID: empty.ID, Currency: "BHD"}); up.Currency != "BHD" {
		t.Errorf("an empty deal to BHD: %s", up.Currency)
	}
}

// R-3.6.5: a lost comment may have line breaks and tabs, but no other control character.
func TestLostCommentControlCharacters(t *testing.T) {
	for comment, ok := range map[string]bool{"Too\tdear,\r\nand late": true, "a\x00b": false, "bell\a": false} {
		err := deal.LoseDealInput{Comment: comment}.Validate()
		if (err == nil) != ok {
			t.Errorf("%q: %v", comment, err)
		}
	}
}

// distinctTags are n tags that differ whatever their case.
func distinctTags(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "tag" + strconv.Itoa(i)
	}
	return out
}

// R-3.6.3: deal.move to another stage records the stage change and when the deal entered it; to the
// stage it is in it only reorders; it takes the deal's version, and refuses a closed deal and a
// pipeline of another motion type or line.
func TestMoveDeal(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	line, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	second := mustRun[pipeline.Pipeline](t, e, c.owner, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: line, Name: "Renewals", Template: pipeline.TemplateConsulting})
	generic := mustRun[pipeline.Pipeline](t, e, c.owner, "pipeline.create", pipeline.CreatePipelineInput{BusinessLineID: line, Name: "Partners", Template: pipeline.TemplateGeneric})
	_, elsewhere := e.newLine(t, c.owner, "Elsewhere", "EUR", pipeline.TemplateConsulting)
	a := e.newDeal(t, c.owner, &p, "A", &deal.Motion{})
	b := e.newDeal(t, c.owner, &p, "B", &deal.Motion{}) // above A

	moved := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: p.Stages[1].ID}, a.Version)
	if moved.StageID != p.Stages[1].ID || !moved.StageEnteredAt.After(a.StageEnteredAt) || moved.WinProbability != 20 {
		t.Errorf("moved %+v", moved.Deal)
	}
	if ch := e.stageChanges(t, c.ws, a.ID); len(ch) != 2 || *ch[1].FromStageID != p.Stages[0].ID || ch[1].ToStageID != p.Stages[1].ID {
		t.Errorf("stage changes %+v", ch)
	}
	_, err := e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: p.Stages[2].ID}, a.Version)
	wantError(t, err, command.ErrConflict)

	// Within its column: B goes below C, then back to the top; it stays in its stage.
	cc := e.newDeal(t, c.owner, &p, "C", &deal.Motion{}) // column: C, B
	reordered := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.move", deal.MoveDealInput{DealID: cc.ID, StageID: p.Stages[0].ID, Position: deal.Position{AfterDealID: &b.ID}})
	if reordered.StageEnteredAt != cc.StageEnteredAt || reordered.Rank <= b.Rank || len(e.stageChanges(t, c.ws, cc.ID)) != 1 {
		t.Errorf("reordered %+v (B %q)", reordered.Deal, b.Rank)
	}
	before := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.move", deal.MoveDealInput{DealID: cc.ID, StageID: p.Stages[0].ID, Position: deal.Position{BeforeDealID: &b.ID}})
	if before.Rank >= b.Rank {
		t.Errorf("before B: %q, B %q", before.Rank, b.Rank)
	}
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: cc.ID, StageID: p.Stages[0].ID, Position: deal.Position{AfterDealID: &a.ID}})
	wantError(t, err, invalid) // A is in another stage
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: cc.ID, StageID: p.Stages[0].ID, Position: deal.Position{BeforeDealID: &a.ID}})
	wantError(t, err, invalid) // nor before it

	// To another pipeline of the line and motion type; not to another motion type or line.
	across := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: second.Stages[0].ID})
	if across.PipelineID != second.ID || across.StageID != second.Stages[0].ID {
		t.Errorf("across %+v", across.Deal)
	}
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: generic.Stages[0].ID})
	wantError(t, err, deal.ErrPipelineMotionMismatch)
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: elsewhere.Stages[0].ID})
	wantError(t, err, deal.ErrPipelineMotionMismatch)
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: uuid.Must(uuid.NewV7())})
	wantError(t, err, pipeline.ErrStageNotFound)
	e.must(t, c.owner, "pipeline.archive", pipeline.ArchivePipelineInput{PipelineID: p.ID})
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: p.Stages[3].ID})
	wantError(t, err, pipeline.ErrPipelineArchived)

	// A closed deal is moved only after deal.reopen.
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.win", deal.Target{DealID: a.ID})
	_, err = e.run(c.owner, "deal.move", deal.MoveDealInput{DealID: a.ID, StageID: second.Stages[1].ID})
	wantError(t, err, deal.ErrDealClosed)
}

// R-3.6.4: a column whose keys grow longer than 32 digits is rebalanced, its order kept.
func TestColumnRebalances(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateGeneric)
	top := e.newDeal(t, c.owner, &p, "Top", &deal.Motion{})
	bottom := e.newDeal(t, c.owner, &p, "Bottom", &deal.Motion{})
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.move", deal.MoveDealInput{DealID: bottom.ID, StageID: p.Stages[0].ID, Position: deal.Position{AfterDealID: &top.ID}})
	// Insert again and again right below Top: the keys between Top and the last one inserted grow.
	for range 200 {
		d := e.newDeal(t, c.owner, &p, "D", &deal.Motion{})
		mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.move", deal.MoveDealInput{DealID: d.ID, StageID: p.Stages[0].ID, Position: deal.Position{AfterDealID: &top.ID}})
	}
	col := e.board(t, c.owner, p.ID, &deal.BoardFilter{}).Stages[0]
	if col.Count != 202 || col.Deals[0].ID != top.ID || col.Deals[201].ID != bottom.ID {
		t.Fatalf("column of %d: first %s, last %s", col.Count, col.Deals[0].Title, col.Deals[201].Title)
	}
	for i := 1; i < len(col.Deals); i++ {
		if col.Deals[i-1].Rank >= col.Deals[i].Rank || len(col.Deals[i].Rank) > deal.MaxRankLen {
			t.Fatalf("ranks out of order at %d: %q, %q", i, col.Deals[i-1].Rank, col.Deals[i].Rank)
		}
	}
}

// R-3.6.5: deal.win and deal.lose close an open deal (lost for a reason in use, with a comment);
// deal.reopen opens it at the top of its column; a closed deal is not closed again.
func TestWinLoseReopen(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateConsulting)
	reasons, err := pipeline.NewReader(e.store).LostReasons(t.Context(), c.owner, false)
	if err != nil || len(reasons) == 0 {
		t.Fatalf("lost reasons %v %v", reasons, err)
	}
	d := e.newDeal(t, c.owner, &p, "Deal", &deal.Motion{})
	won := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.win", deal.Target{DealID: d.ID}, d.Version)
	if won.Status != deal.StatusWon || won.WonAt == nil || won.LostAt != nil {
		t.Errorf("won %+v", won.Deal)
	}
	_, err = e.run(c.owner, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: reasons[0].ID})
	wantError(t, err, deal.ErrDealClosed)
	_, err = e.run(c.owner, "deal.win", deal.Target{DealID: d.ID})
	wantError(t, err, deal.ErrDealClosed)
	other := e.newDeal(t, c.owner, &p, "Other", &deal.Motion{})
	reopened := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.reopen", deal.Target{DealID: d.ID})
	if reopened.Status != deal.StatusOpen || reopened.WonAt != nil || reopened.Rank >= other.Rank {
		t.Errorf("reopened %+v (other at %q)", reopened.Deal, other.Rank)
	}
	if again := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.reopen", deal.Target{DealID: d.ID}); len(again.Changes) != 0 {
		t.Errorf("reopening an open deal changed %+v", again.Changes)
	}
	lost := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: reasons[1].ID, Comment: " Went with a rival "})
	if lost.Status != deal.StatusLost || lost.LostAt == nil || lost.LostReasonID == nil || *lost.LostReasonID != reasons[1].ID || lost.LostComment != "Went with a rival" {
		t.Errorf("lost %+v", lost.Deal)
	}
	// Reopening clears the reason; an archived reason, or none, is not taken.
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.reopen", deal.Target{DealID: d.ID})
	e.must(t, c.owner, "lost_reason.archive", pipeline.ArchiveLostReasonInput{LostReasonID: reasons[2].ID})
	_, err = e.run(c.owner, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: reasons[2].ID})
	wantError(t, err, pipeline.ErrLostReasonArchived)
	_, err = e.run(c.owner, "deal.lose", deal.LoseDealInput{DealID: d.ID, LostReasonID: uuid.Must(uuid.NewV7())})
	wantError(t, err, pipeline.ErrLostReasonNotFound)
	open := e.deal(t, c.owner, d.ID)
	if open.LostReasonID != nil || open.LostComment != "" {
		t.Errorf("reopened deal keeps its reason: %+v", open)
	}
}

// R-3.6.6: deal.delete deletes a deal softly: it leaves the lists and the board, its page shows it,
// and it is not changed until deal.restore brings it back at the top of its column.
func TestDeleteAndRestoreDeal(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateGeneric)
	d := e.newDeal(t, c.owner, &p, "Deal", &deal.Motion{AmountMinor: i64(500)})
	del := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.delete", deal.Target{DealID: d.ID})
	if del.DeletedAt == nil {
		t.Fatalf("deleted %+v", del.Deal)
	}
	if got := e.deals(t, c.owner, &deal.Filter{}); len(got) != 0 {
		t.Errorf("a deleted deal is listed: %+v", got)
	}
	if got := e.deals(t, c.owner, &deal.Filter{Deleted: true}); len(got) != 1 {
		t.Errorf("deleted=true lists %d", len(got))
	}
	if col := e.board(t, c.owner, p.ID, &deal.BoardFilter{}).Stages[0]; col.Count != 0 || len(col.Totals) != 0 {
		t.Errorf("a deleted deal is on the board: %+v", col)
	}
	if e.deal(t, c.owner, d.ID).DeletedAt == nil {
		t.Error("the deal's page does not say it is deleted")
	}
	_, err := e.run(c.owner, "deal.update", deal.UpdateDealInput{DealID: d.ID, Title: ptr("X")})
	wantError(t, err, deal.ErrDealDeleted)
	if again := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.delete", deal.Target{DealID: d.ID}); len(again.Changes) != 0 {
		t.Errorf("deleting a deleted deal changed %+v", again.Changes)
	}
	other := e.newDeal(t, c.owner, &p, "Other", &deal.Motion{})
	back := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.restore", deal.Target{DealID: d.ID})
	if back.DeletedAt != nil || back.Rank >= other.Rank {
		t.Errorf("restored %+v (other at %q)", back.Deal, other.Rank)
	}
}

// R-3.6.7: deal.add_person adds a person with a role (other by default) or changes their role;
// deal.remove_person takes them off; both raise the deal's version when they change it.
func TestDealPeople(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateGeneric)
	anna := mustRun[contact.PersonCreated](t, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna"}).Person
	d := e.newDeal(t, c.owner, &p, "Deal", &deal.Motion{})
	added := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.add_person", deal.AddPersonInput{DealID: d.ID, PersonID: anna.ID}, d.Version)
	if len(added.People) != 1 || added.People[0].Role != deal.RoleOther || added.Version != d.Version+1 || len(added.Changes) != 1 {
		t.Errorf("added %+v", added)
	}
	role := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.add_person", deal.AddPersonInput{DealID: d.ID, PersonID: anna.ID, Role: deal.RoleDecisionMaker})
	if role.People[0].Role != deal.RoleDecisionMaker || role.Changes[0].From != "other" || role.Changes[0].To != "decision_maker" {
		t.Errorf("role %+v", role)
	}
	same := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.add_person", deal.AddPersonInput{DealID: d.ID, PersonID: anna.ID, Role: deal.RoleDecisionMaker})
	if len(same.Changes) != 0 || same.Version != role.Version {
		t.Errorf("the same role again: %+v", same)
	}
	if got := e.deals(t, c.owner, &deal.Filter{Person: anna.ID}); len(got) != 1 {
		t.Errorf("Anna's deals: %d", len(got))
	}
	removed := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.remove_person", deal.RemovePersonInput{DealID: d.ID, PersonID: anna.ID})
	if len(removed.People) != 0 || removed.Changes[0].To != nil {
		t.Errorf("removed %+v", removed)
	}
	if again := mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.remove_person", deal.RemovePersonInput{DealID: d.ID, PersonID: anna.ID}); len(again.Changes) != 0 {
		t.Errorf("removing again changed %+v", again.Changes)
	}
	_, err := e.run(c.owner, "deal.add_person", deal.AddPersonInput{DealID: d.ID, PersonID: uuid.Must(uuid.NewV7())})
	wantError(t, err, contact.ErrPersonNotFound)
}

// R-3.6.10: stage.delete with moveDealsTo moves the stage's deals (open, closed and deleted) to the
// other stage, after its own deals, recording the stage changes; without it, a stage that holds deals
// is not deleted.
func TestDeleteStageMovesDeals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateGeneric)
	from, to := p.Stages[1], p.Stages[0]
	stay := e.newDeal(t, c.owner, &p, "Stays", &deal.Motion{})
	var moving []deal.Deal
	for _, n := range []string{"M1", "M2"} {
		d := mustRun[deal.Deal](t, e, c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, StageID: &from.ID, Title: n})
		moving = append(moving, d)
	}
	mustRun[deal.UpdatedDeal](t, e, c.owner, "deal.win", deal.Target{DealID: mustRun[deal.Deal](t, e, c.owner, "deal.create",
		deal.CreateDealInput{PipelineID: p.ID, StageID: &from.ID, Title: "Won"}).ID})
	_, err := e.run(c.owner, "stage.delete", pipeline.DeleteStageInput{StageID: from.ID})
	wantError(t, err, pipeline.ErrStageHasDeals)
	e.must(t, c.owner, "stage.delete", pipeline.DeleteStageInput{StageID: from.ID, MoveDealsTo: &to.ID})
	col := e.board(t, c.owner, p.ID, &deal.BoardFilter{Stage: to.ID}).Stages[0]
	var titles []string
	for _, d := range col.Deals {
		titles = append(titles, d.Title)
	}
	// M2 was created after M1, so it was above it in the deleted stage.
	if !slices.Equal(titles, []string{"Stays", "M2", "M1"}) {
		t.Errorf("column %v", titles)
	}
	for _, d := range moving {
		ch := e.stageChanges(t, c.ws, d.ID)
		if len(ch) != 2 || *ch[1].FromStageID != from.ID || ch[1].ToStageID != to.ID {
			t.Errorf("%s: stage changes %+v", d.Title, ch)
		}
	}
	if got := e.deal(t, c.owner, stay.ID); got.Version != stay.Version {
		t.Errorf("a deal of the other stage changed: version %d", got.Version)
	}
}

// R-3.6.1 (docs/assumptions/crm-core.md#a7): an agent owns no deal it creates, and deals created at
// once in one column get distinct ranks (the column's lock).
func TestAgentsOwnNothingAndConcurrentCreatesRankApart(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	agent := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines()}
	if d := e.newDeal(t, agent, &p, "By an agent", &deal.Motion{}); d.OwnerID != nil || d.CreatedBy.Kind != command.ActorAgent {
		t.Errorf("an agent's deal: owner %v, created by %+v", d.OwnerID, d.CreatedBy)
	}
	const n = 8
	errs := make(chan error, n)
	for range n {
		go func() {
			_, err := e.run(c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Concurrent"})
			errs <- err
		}()
	}
	for range n {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	col := e.board(t, c.owner, p.ID, &deal.BoardFilter{}).Stages[0]
	ranks := map[string]bool{}
	for _, d := range col.Deals {
		ranks[d.Rank] = true
	}
	if col.Count != n+1 || len(ranks) != n+1 {
		t.Errorf("%d deals with %d distinct ranks", col.Count, len(ranks))
	}
}

// crm-core/14: a deal's stage changes and the events of the commands that made them are dated at the
// run's time. On a layer whose clock dates crmd's own runs (crmd admin seed-demo), crmd's deal.create,
// deal.move and stage.delete record them at the clock's time; a person's or an agent's run on that
// layer, and any run on a normal layer, at the real time: the transaction's start, as the deal's
// stage_entered_at.
func TestStageChangesAtTheRunsTime(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Advisory", "EUR", pipeline.TemplateGeneric)
	clock := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	dated := e
	dated.layer = command.NewLayer(e.store, e.layer.Registry(), command.WithDatedClock(func() time.Time { return clock }))
	recent := func(at time.Time) bool { return time.Since(at).Abs() < time.Minute }

	// A normal command: the real time, one with the deal's own and the event's.
	res, err := e.run(c.owner, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Now"})
	if err != nil {
		t.Fatal(err)
	}
	now, ok := res.Output.(deal.Deal)
	if !ok {
		t.Fatalf("deal.create answered %T", res.Output)
	}
	ch := e.stageChanges(t, c.ws, now.ID)
	if len(ch) != 1 || !recent(ch[0].ChangedAt) || !ch[0].ChangedAt.Equal(now.StageEnteredAt) || !e.occurredAt(t, c.ws, res.EventID).Equal(ch[0].ChangedAt) {
		t.Errorf("a normal create: changes %+v, entered %v, event at %v; want one real time", ch, now.StageEnteredAt, e.occurredAt(t, c.ws, res.EventID))
	}

	// crmd itself on the dated layer: create, move a day later, delete the stage two days later.
	system := &command.Actor{Kind: command.ActorSystem, Workspace: c.ws}
	created := mustRun[deal.Deal](t, dated, system, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: "Seeded"})
	clock = clock.Add(24 * time.Hour)
	res, err = dated.run(system, "deal.move", deal.MoveDealInput{DealID: created.ID, StageID: p.Stages[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	if at := e.occurredAt(t, c.ws, res.EventID); !at.Equal(clock) {
		t.Errorf("the move's event occurred at %v, want %v", at, clock)
	}
	clock = clock.Add(24 * time.Hour)
	dated.must(t, system, "stage.delete", pipeline.DeleteStageInput{StageID: p.Stages[1].ID, MoveDealsTo: &p.Stages[2].ID})
	start := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	ch = e.stageChanges(t, c.ws, created.ID)
	want := []time.Time{start, start.Add(24 * time.Hour), start.Add(48 * time.Hour)}
	if len(ch) != len(want) || ch[1].ToStageID != p.Stages[1].ID || ch[2].ToStageID != p.Stages[2].ID {
		t.Fatalf("seeded stage changes %+v", ch)
	}
	for i := range ch {
		if !ch[i].ChangedAt.Equal(want[i]) {
			t.Errorf("stage change %d at %v, want %v", i, ch[i].ChangedAt, want[i])
		}
	}
	if got := e.deal(t, c.owner, created.ID); !got.StageEnteredAt.Equal(want[2]) {
		t.Errorf("entered its stage at %v, want %v", got.StageEnteredAt, want[2])
	}

	// People and agents cannot set the clock: their runs on the dated layer are at the real time.
	agent := &command.Actor{Kind: command.ActorAgent, ID: uuid.Must(uuid.NewV7()), Workspace: c.ws, Role: command.RoleMember, Lines: command.AllLines()}
	for _, a := range []*command.Actor{c.owner, agent} {
		d := mustRun[deal.Deal](t, dated, a, "deal.create", deal.CreateDealInput{PipelineID: p.ID, Title: string(a.Kind)})
		res, err := dated.run(a, "deal.move", deal.MoveDealInput{DealID: d.ID, StageID: p.Stages[2].ID})
		if err != nil {
			t.Fatalf("%s moves: %v", a.Kind, err)
		}
		ch := e.stageChanges(t, c.ws, d.ID)
		if len(ch) != 2 || !ch[0].ChangedAt.Equal(d.StageEnteredAt) || !recent(ch[0].ChangedAt) || !recent(ch[1].ChangedAt) ||
			!recent(e.occurredAt(t, c.ws, res.EventID)) {
			t.Errorf("%s on the dated layer: stage changes %+v, event at %v; want the real time", a.Kind, ch, e.occurredAt(t, c.ws, res.EventID))
		}
	}
}

// occurredAt is when the event occurred.
func (e env) occurredAt(t fataler, ws, event uuid.UUID) time.Time {
	t.Helper()
	var at time.Time
	err := e.store.WithTenant(context.Background(), ws, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT occurred_at FROM events WHERE id = $1", event).Scan(&at)
	})
	if err != nil {
		t.Fatalf("read the event: %v", err)
	}
	return at
}
