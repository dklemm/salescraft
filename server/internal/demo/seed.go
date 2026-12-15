package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// ErrNotEmpty refuses a workspace that has CRM data: demo data goes only into a workspace without any
// (docs/assumptions/crm-core.md#a8).
var ErrNotEmpty = errors.New("the workspace has CRM data (business lines, people, organisations, custom fields, activity types or lost reasons): demo data goes only into a workspace without any")

// crmData is whether the workspace has any CRM data: every other CRM record belongs to a line, a
// person or an organisation, or is a setting that would clash with the demo's.
const crmData = `SELECT EXISTS (SELECT 1 FROM business_lines) OR EXISTS (SELECT 1 FROM people)
	OR EXISTS (SELECT 1 FROM organisations) OR EXISTS (SELECT 1 FROM custom_field_defs)
	OR EXISTS (SELECT 1 FROM activity_types) OR EXISTS (SELECT 1 FROM lost_reasons)`

// Config is what Seed runs with.
type Config struct {
	Store *store.Store
	// Registry is the server's commands (app.Commands): Seed runs the plan's through a layer of its own,
	// whose clock it sets to each step's time.
	Registry *command.Registry
	Logger   *slog.Logger
	// TracerProvider traces each command; nil: not traced.
	TracerProvider trace.TracerProvider
}

// Seed fills the workspace with the plan, which New made, through the command layer as crmd itself,
// each command dated at its step's time; it refuses a workspace that has CRM data (ErrNotEmpty).
// Records and activities are owned by and assigned to the members who may work in every line, in turn
// (none: unowned). It logs one info line with the counts. A failed command stops it; the commands
// before it stay (each command commits on its own).
func Seed(ctx context.Context, cfg *Config, workspaceID uuid.UUID, plan *Plan) (Counts, error) {
	actor := &command.Actor{Kind: command.ActorSystem, Workspace: workspaceID}
	if err := checkEmpty(ctx, cfg.Store, workspaceID); err != nil {
		return Counts{}, err
	}
	owners, err := allLineMembers(ctx, cfg.Store, actor)
	if err != nil {
		return Counts{}, err
	}
	tp := cfg.TracerProvider
	if tp == nil {
		tp = noop.NewTracerProvider()
	}
	clock := &stepClock{}
	r := &runner{
		layer: command.NewLayer(cfg.Store, cfg.Registry, command.WithDatedClock(clock.now), command.WithTracerProvider(tp)),
		store: cfg.Store, actor: actor, owners: owners,
		lines: map[int]line{}, products: map[int]uuid.UUID{},
		orgs: map[int]uuid.UUID{}, people: map[int]uuid.UUID{}, deals: map[int]uuid.UUID{}, activities: map[int]uuid.UUID{},
		dealLine: map[int]int{},
	}
	for i, s := range plan.Steps {
		clock.at = s.At
		if err := r.run(ctx, s.Op); err != nil {
			return Counts{}, fmt.Errorf("demo: step %d of %d (%s): %w", i+1, len(plan.Steps), s.Op.Command(), err)
		}
	}
	c := plan.Counts()
	cfg.Logger.InfoContext(ctx, "demo data seeded", "workspace_id", workspaceID, "seed", plan.Seed,
		"business_lines", c.Lines, "products", c.Products, "custom_fields", c.CustomFields,
		"organisations", c.Organisations, "people", c.People, "relationships", c.Relationships,
		"deals", c.Deals, "won", c.Won, "lost", c.Lost, "activities", c.Activities, "notes", c.Notes,
		"commands", c.Commands, "owners", len(owners))
	return c, nil
}

// stepClock is the layer's clock: the time of the step being run.
type stepClock struct{ at time.Time }

func (c *stepClock) now() time.Time { return c.at }

// checkEmpty refuses a workspace that has CRM data.
func checkEmpty(ctx context.Context, st *store.Store, workspaceID uuid.UUID) error {
	var has bool
	err := st.WithTenant(ctx, workspaceID, func(_ *db.Queries, tx pgx.Tx) error {
		return tx.QueryRow(ctx, crmData).Scan(&has)
	})
	if err != nil {
		return fmt.Errorf("demo: read the workspace: %w", err)
	}
	if has {
		return ErrNotEmpty
	}
	return nil
}

// allLineMembers are the user ids of the members who may work in every line, oldest membership first:
// they may own every demo record and be assigned every activity.
func allLineMembers(ctx context.Context, st *store.Store, actor *command.Actor) ([]uuid.UUID, error) {
	members, err := workspace.NewReader(st).Members(ctx, actor)
	if err != nil {
		return nil, fmt.Errorf("demo: read the members: %w", err)
	}
	var ids []uuid.UUID
	for i := range members {
		m := &members[i]
		if m.Role == command.RoleOwner || m.Role == command.RoleAdmin || m.Access.AllLines {
			ids = append(ids, m.UserID)
		}
	}
	return ids, nil
}

// line is a created line: its id, its pipeline and the pipeline's stages in order.
type line struct {
	id, pipeline uuid.UUID
	stages       []uuid.UUID
}

// runner runs the plan's steps, keeping the ids of what they created by their index in the plan.
type runner struct {
	layer       *command.Layer
	store       *store.Store
	actor       *command.Actor
	owners      []uuid.UUID
	lines       map[int]line
	products    map[int]uuid.UUID
	orgs        map[int]uuid.UUID
	people      map[int]uuid.UUID
	deals       map[int]uuid.UUID
	activities  map[int]uuid.UUID
	dealLine    map[int]int // the line of each deal
	lostReasons []uuid.UUID
}

// owner is the member owner index n names, taken round; nil without one.
func (r *runner) owner(n int) *uuid.UUID {
	if n == none || len(r.owners) == 0 {
		return nil
	}
	id := r.owners[n%len(r.owners)]
	return &id
}

// ref is the id the index names in m; nil for none.
func ref(m map[int]uuid.UUID, n int) *uuid.UUID {
	if n == none {
		return nil
	}
	id := m[n]
	return &id
}

// created is what Seed reads of every command's output: the record's id and, for a person or an
// organisation, whether it is new (false: a dedupe hit, which the plan never makes).
type created struct {
	ID      uuid.UUID `json:"id"`
	Created *bool     `json:"created"`
}

// exec runs the command and returns the id of the record it created or changed.
func (r *runner) exec(ctx context.Context, name string, in any) (uuid.UUID, error) {
	res, err := r.layer.Run(ctx, r.actor, name, in, command.Options{})
	if err != nil {
		return uuid.Nil, err //nolint:wrapcheck // Seed names the step
	}
	doc, err := json.Marshal(res.Output)
	if err != nil {
		return uuid.Nil, fmt.Errorf("encode the output: %w", err)
	}
	var out created
	if err := json.Unmarshal(doc, &out); err != nil {
		return uuid.Nil, fmt.Errorf("read the output: %w", err)
	}
	if out.Created != nil && !*out.Created {
		return uuid.Nil, fmt.Errorf("%s found an existing record instead of creating one", name)
	}
	return out.ID, nil
}

// run runs one step.
func (r *runner) run(ctx context.Context, op Op) error {
	var err error
	switch o := op.(type) {
	case LineOp:
		err = r.createLine(ctx, &o)
	case ProductOp:
		r.products[o.Product], err = r.exec(ctx, o.Command(), pipeline.CreateProductInput{BusinessLineID: r.lines[o.Line].id, Name: o.Name})
	case FieldOp:
		id := r.lines[o.Line].id
		_, err = r.exec(ctx, o.Command(), customfield.CreateCustomFieldInput{
			EntityType: o.Entity, BusinessLineID: &id, Key: o.Key, Label: o.Label, Type: o.Type, Options: o.Options,
		})
	case OrganisationOp:
		r.orgs[o.Org], err = r.exec(ctx, o.Command(), contact.CreateOrganisationInput{
			Name: o.Name, Domains: []string{o.Domain}, City: o.City, Country: o.Country, Size: o.Size, Industry: o.Industry, OwnerID: r.owner(o.Owner),
		})
	case PersonOp:
		in := contact.CreatePersonInput{
			Name: o.Name, Title: o.Title, Emails: []string{o.Email}, Country: o.Country, OwnerID: r.owner(o.Owner), OrganisationID: ref(r.orgs, o.Org),
		}
		if o.Phone != "" {
			in.Phones = []contact.Phone{{Label: "work", Number: o.Phone}}
		}
		r.people[o.Person], err = r.exec(ctx, o.Command(), in)
	case RelationshipOp:
		_, err = r.exec(ctx, o.Command(), contact.CreateRelationshipInput{
			BusinessLineID: r.lines[o.Line].id, PersonID: ref(r.people, o.Person), OrganisationID: ref(r.orgs, o.Org),
			Status: o.Status, ContactBasis: o.Basis, OwnerID: r.owner(o.Owner), Tags: o.Tags, Custom: o.Custom,
		})
	case DealOp:
		err = r.createDeal(ctx, &o)
	case MoveOp:
		_, err = r.exec(ctx, o.Command(), deal.MoveDealInput{DealID: r.deals[o.Deal], StageID: r.stageOf(o.Deal, o.Stage)})
	case WinOp:
		_, err = r.exec(ctx, o.Command(), deal.Target{DealID: r.deals[o.Deal]})
	case LoseOp:
		err = r.lose(ctx, &o)
	case ActivityOp:
		r.activities[o.Activity], err = r.exec(ctx, o.Command(), activity.CreateActivityInput{
			ActivityFields: activity.ActivityFields{Type: o.Type, Subject: o.Subject, DueDate: o.DueDate, DurationMinutes: o.Duration, AssigneeID: r.owner(o.Assignee)},
			Links:          activity.Links{DealID: ref(r.deals, o.Deal), PersonID: ref(r.people, o.Person)},
			Done:           o.Done,
		})
	case CompleteOp:
		_, err = r.exec(ctx, o.Command(), activity.CompleteActivityInput{ActivityID: r.activities[o.Activity]})
	case NoteOp:
		_, err = r.exec(ctx, o.Command(), activity.CreateNoteInput{
			Body: o.Body, Pinned: o.Pinned,
			Links: activity.Links{DealID: ref(r.deals, o.Deal), PersonID: ref(r.people, o.Person), OrganisationID: ref(r.orgs, o.Org)},
		})
	default:
		err = fmt.Errorf("unknown step %T", op)
	}
	return err
}

// stageOf is the id of the stage at the position in the pipeline of the deal's line.
func (r *runner) stageOf(dealIndex, stage int) uuid.UUID {
	return r.lines[r.dealLine[dealIndex]].stages[stage]
}

// createLine creates the line with its first pipeline and reads the pipeline's stages.
func (r *runner) createLine(ctx context.Context, o *LineOp) error {
	id, err := r.exec(ctx, o.Command(), workspace.CreateBusinessLineInput{
		Name: o.Name, Colour: o.Colour, DefaultCurrency: o.Currency, PipelineTemplate: o.Template,
	})
	if err != nil {
		return err
	}
	pipes, err := pipeline.NewReader(r.store).Pipelines(ctx, r.actor, pipeline.Filter{BusinessLine: id})
	if err != nil {
		return fmt.Errorf("read the line's pipeline: %w", err)
	}
	if len(pipes) != 1 || len(pipes[0].Stages) != stagesPerLine {
		return fmt.Errorf("the line's template made %d pipelines, want one with %d stages", len(pipes), stagesPerLine)
	}
	l := line{id: id, pipeline: pipes[0].ID}
	for _, s := range pipes[0].Stages {
		l.stages = append(l.stages, s.ID)
	}
	r.lines[o.Line] = l
	return nil
}

// createDeal creates the deal at its pipeline's first stage, with its people and product.
func (r *runner) createDeal(ctx context.Context, o *DealOp) error {
	m := o.Motion
	m.ProductID = ref(r.products, o.Product)
	in := deal.CreateDealInput{
		PipelineID: r.lines[o.Line].pipeline, Title: o.Title, OrganisationID: ref(r.orgs, o.Org), OwnerID: r.owner(o.Owner),
		ExpectedCloseDate: o.ExpectedCloseDate, Motion: m, Tags: o.Tags, Custom: o.Custom,
	}
	for i, p := range o.People {
		role := deal.RoleDecisionMaker
		if i > 0 {
			role = deal.RoleChampion
		}
		in.People = append(in.People, deal.PersonRole{PersonID: r.people[p], Role: role})
	}
	id, err := r.exec(ctx, o.Command(), in)
	if err != nil {
		return err
	}
	r.deals[o.Deal] = id
	r.dealLine[o.Deal] = o.Line
	return nil
}

// lose marks the deal lost with the workspace's lost reason at the step's position.
func (r *runner) lose(ctx context.Context, o *LoseOp) error {
	if r.lostReasons == nil {
		reasons, err := pipeline.NewReader(r.store).LostReasons(ctx, r.actor, false)
		if err != nil {
			return fmt.Errorf("read the lost reasons: %w", err)
		}
		for _, lr := range reasons {
			r.lostReasons = append(r.lostReasons, lr.ID)
		}
	}
	if len(r.lostReasons) == 0 {
		return errors.New("the workspace has no lost reasons")
	}
	_, err := r.exec(ctx, o.Command(), deal.LoseDealInput{
		DealID: r.deals[o.Deal], LostReasonID: r.lostReasons[o.Reason%len(r.lostReasons)], Comment: o.Comment,
	})
	return err
}
