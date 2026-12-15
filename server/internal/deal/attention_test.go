package deal_test

import (
	"context"
	"slices"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// BenchmarkAttention reads what Today shows of an owner's deals (docs/SPEC.md R-3.7.8) when they own
// 2,000 open deals, each with an organisation and a person, none with a next activity and all of
// them rotting: both lists are full, at Today's limit of 100. GET /v1/today is the landing page, under
// the API's 300 ms p95 (.agents/review-context.md). Run with go test -bench Attention.
func BenchmarkAttention(b *testing.B) {
	e := newEnv(b)
	c := e.newCast(b)
	_, p := e.newLine(b, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	org := mustRun[contact.OrganisationCreated](b, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Acme"}).Organisation
	person := mustRun[contact.PersonCreated](b, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Anna"}).Person
	for i := range 2000 {
		mustRun[deal.Deal](b, e, c.owner, "deal.create", deal.CreateDealInput{
			PipelineID: p.ID, Title: "Deal " + strconv.Itoa(i), OrganisationID: &org.ID,
			People: []deal.PersonRole{{PersonID: person.ID}}, Motion: deal.Motion{AmountMinor: i64(int64(i) * 100)},
		})
	}
	err := e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
		_, xerr := tx.Exec(context.Background(), "UPDATE deals SET touched_at = now() - interval '60 days' * random() - interval '30 days'")
		return xerr
	})
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		missing, rotting, aerr := e.reader.Attention(b.Context(), c.owner, c.owner.ID, uuid.Nil, 100)
		if aerr != nil || len(missing) != 100 || len(rotting) != 100 {
			b.Fatalf("attention: %d missing, %d rotting, %v", len(missing), len(rotting), aerr)
		}
	}
}

// R-3.7.8: each list of what Today shows of an owner's deals holds at most the limit: the longest
// untouched first of those without a next activity, the longest idle first of the rotting ones.
func TestAttentionLimit(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, p := e.newLine(t, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	ids := map[string]uuid.UUID{}
	for title, days := range map[string]int{"Twenty": 20, "Forty": 40, "Thirty": 30, "Fresh": 0} {
		d := e.newDeal(t, c.owner, &p, title, &deal.Motion{})
		ids[title] = d.ID
		err := e.store.WithTenant(context.Background(), c.ws, func(_ *db.Queries, tx pgx.Tx) error {
			_, xerr := tx.Exec(context.Background(), "UPDATE deals SET touched_at = now() - make_interval(days => $2) WHERE id = $1", d.ID, days)
			return xerr
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	titlesOf := func(ds []deal.Deal) []string {
		out := []string{}
		for i := range ds {
			out = append(out, ds[i].Title)
		}
		return out
	}
	for limit, want := range map[int][2][]string{
		1:   {{"Forty"}, {"Forty"}},
		2:   {{"Forty", "Thirty"}, {"Forty", "Thirty"}},
		100: {{"Forty", "Thirty", "Twenty", "Fresh"}, {"Forty", "Thirty", "Twenty"}},
	} {
		missing, rotting, err := e.reader.Attention(t.Context(), c.owner, c.owner.ID, uuid.Nil, limit)
		if err != nil {
			t.Fatal(err)
		}
		if got := titlesOf(missing); !slices.Equal(got, want[0]) {
			t.Errorf("limit %d: without a next activity %v, want %v", limit, got, want[0])
		}
		if got := titlesOf(rotting); !slices.Equal(got, want[1]) {
			t.Errorf("limit %d: rotting %v, want %v", limit, got, want[1])
		}
		for _, d := range rotting {
			if !d.Rotting || !d.NextActivityMissing || d.OrganisationName != "" || d.People == nil {
				t.Errorf("limit %d: %s read in full with its flags: %+v", limit, d.Title, d)
			}
		}
	}
}
