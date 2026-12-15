package deal_test

import (
	"strconv"
	"testing"

	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// BenchmarkBoard reads the board of a pipeline of 8 stages holding 500 open deals, each with an
// organisation and a person, at the default limit of 100 cards per column: the hot spot whose budget
// is 500 open deals under 1 s (.agents/review-context.md). Run with go test -bench Board.
func BenchmarkBoard(b *testing.B) {
	e := newEnv(b)
	c := e.newCast(b)
	_, p := e.newLine(b, c.owner, "Partners", "EUR", pipeline.TemplateGeneric)
	for i := len(p.Stages); i < 8; i++ {
		e.must(b, c.owner, "stage.create", pipeline.CreateStageInput{PipelineID: p.ID, Name: "Extra " + strconv.Itoa(i), WinProbability: 50})
	}
	stages, err := pipeline.NewReader(e.store).Pipelines(b.Context(), c.owner, pipeline.Filter{})
	if err != nil || len(stages) != 1 || len(stages[0].Stages) != 8 {
		b.Fatalf("pipelines %v %v", stages, err)
	}
	p = stages[0]
	const orgs = 25
	var (
		orgIDs []contact.Organisation
		people []contact.Person
	)
	for i := range orgs {
		orgIDs = append(orgIDs, mustRun[contact.OrganisationCreated](b, e, c.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Org " + strconv.Itoa(i)}).Organisation)
		people = append(people, mustRun[contact.PersonCreated](b, e, c.owner, "person.create", contact.CreatePersonInput{Name: "Person " + strconv.Itoa(i)}).Person)
	}
	for i := range 500 {
		mustRun[deal.Deal](b, e, c.owner, "deal.create", deal.CreateDealInput{
			PipelineID: p.ID, StageID: &p.Stages[i%8].ID, Title: "Deal " + strconv.Itoa(i), OrganisationID: &orgIDs[i%orgs].ID,
			People: []deal.PersonRole{{PersonID: people[i%orgs].ID}}, Motion: deal.Motion{AmountMinor: i64(int64(i) * 100)},
		})
	}
	for b.Loop() {
		if _, err := e.reader.Board(b.Context(), c.owner, p.ID, &deal.BoardFilter{}, nil, 100); err != nil {
			b.Fatal(err)
		}
	}
}
