// Package demo is the demo data of `crmd admin seed-demo` (docs/SPEC.md §4.6, "Demo data"): New makes
// the plan for a seed, a deterministic list of ordinary commands with fictional content, each at a
// time in the last 120 days; Seed runs it in a workspace without CRM data through the command layer,
// as crmd itself (actor system) with the layer's clock set to each step's time, so the records, events
// and audit trail are real and dated as if the team had worked in the CRM for months.
package demo

import (
	"encoding/json"
	"time"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// Span is how far back the demo data goes.
const Span = 120 * 24 * time.Hour

// none is an index that names no record (no organisation, no owner).
const none = -1

// Plan is the demo data for a seed: the steps, in the order they run (by time).
type Plan struct {
	Seed  int64
	Now   time.Time
	Steps []Step
}

// Step is one command at its time.
type Step struct {
	At time.Time
	Op Op
}

// Op is one command of the plan, with the records it names by their index in the plan (the ids exist
// only once Seed has created them). Owners and assignees are indexes into the workspace's members who
// may work in every line, taken round (none: unowned).
type Op interface {
	// Command is the name of the command the step runs.
	Command() string
}

// LineOp creates business line Line with its first pipeline from Template.
type LineOp struct {
	Line     int
	Name     string
	Colour   workspace.Colour
	Currency money.Code
	Template pipeline.Template
}

// ProductOp creates product Product of line Line.
type ProductOp struct {
	Product, Line int
	Name          string
}

// FieldOp creates a custom field of line Line.
type FieldOp struct {
	Line    int
	Entity  customfield.EntityType
	Key     string
	Label   string
	Type    customfield.Type
	Options []customfield.Option
}

// OrganisationOp creates organisation Org.
type OrganisationOp struct {
	Org                         int
	Name, Domain, City, Country string
	Size, Industry              string
	Owner                       int
}

// PersonOp creates person Person, working for organisation Org (none: no organisation).
type PersonOp struct {
	Person                      int
	Name, Title, Email, Country string
	Phone                       string
	Org, Owner                  int
}

// RelationshipOp creates the relationship of person Person or organisation Org (the other is none)
// with line Line.
type RelationshipOp struct {
	Line, Person, Org int
	Status            contact.Status
	Basis             contact.Basis
	Owner             int
	Tags              []string
	Custom            contact.Custom
}

// DealOp creates deal Deal in the pipeline of line Line, at its first stage, for organisation Org with
// People. Motion's productId is left out: Product names the line's product (none: no product).
type DealOp struct {
	Deal, Line, Org   int
	People            []int
	Title             string
	Owner             int
	ExpectedCloseDate string
	Motion            deal.Motion
	Product           int
	Tags              []string
	Custom            contact.Custom
}

// MoveOp moves deal Deal to stage Stage (its position in the pipeline, from 0).
type MoveOp struct{ Deal, Stage int }

// WinOp marks deal Deal won.
type WinOp struct{ Deal int }

// LoseOp marks deal Deal lost for the workspace's lost reason Reason (its position, from 0).
type LoseOp struct {
	Deal, Reason int
	Comment      string
}

// ActivityOp plans activity Activity, or logs it done, for deal Deal or person Person (the other is
// none).
type ActivityOp struct {
	Activity, Deal, Person int
	Type, Subject, DueDate string
	Duration               int
	Done                   bool
	Assignee               int
}

// CompleteOp marks activity Activity done.
type CompleteOp struct{ Activity int }

// NoteOp writes a note on deal Deal, person Person or organisation Org (two of them none).
type NoteOp struct {
	Deal, Person, Org int
	Body              string
	Pinned            bool
}

// Command is business_line.create.
func (LineOp) Command() string { return workspace.CreateBusinessLine.Info().Name }

// Command is product.create.
func (ProductOp) Command() string { return pipeline.CreateProduct.Info().Name }

// Command is custom_field.create.
func (FieldOp) Command() string { return customfield.CreateCustomField.Info().Name }

// Command is organisation.create.
func (OrganisationOp) Command() string { return contact.CreateOrganisation.Info().Name }

// Command is person.create.
func (PersonOp) Command() string { return contact.CreatePerson.Info().Name }

// Command is relationship.create.
func (RelationshipOp) Command() string { return contact.CreateRelationship.Info().Name }

// Command is deal.create.
func (DealOp) Command() string { return deal.CreateDeal.Info().Name }

// Command is deal.move.
func (MoveOp) Command() string { return deal.MoveDealCommand.Info().Name }

// Command is deal.win.
func (WinOp) Command() string { return deal.WinDeal.Info().Name }

// Command is deal.lose.
func (LoseOp) Command() string { return deal.LoseDeal.Info().Name }

// Command is activity.create.
func (ActivityOp) Command() string { return activity.CreateActivity.Info().Name }

// Command is activity.complete.
func (CompleteOp) Command() string { return activity.CompleteActivity.Info().Name }

// Command is note.create.
func (NoteOp) Command() string { return activity.CreateNote.Info().Name }

// Counts is how many records of each kind a plan creates (Seed logs them).
type Counts struct {
	Lines, Products, CustomFields int
	Organisations, People         int
	Relationships                 int
	Deals, Won, Lost              int
	Activities, Completed, Notes  int
	Commands                      int
}

// Counts counts the plan's records.
func (p *Plan) Counts() Counts {
	c := Counts{Commands: len(p.Steps)}
	for _, s := range p.Steps {
		switch s.Op.(type) {
		case LineOp:
			c.Lines++
		case ProductOp:
			c.Products++
		case FieldOp:
			c.CustomFields++
		case OrganisationOp:
			c.Organisations++
		case PersonOp:
			c.People++
		case RelationshipOp:
			c.Relationships++
		case DealOp:
			c.Deals++
		case WinOp:
			c.Won++
		case LoseOp:
			c.Lost++
		case ActivityOp:
			c.Activities++
		case CompleteOp:
			c.Completed++
		case NoteOp:
			c.Notes++
		}
	}
	return c
}

// rawJSON is v as a custom field value.
func rawJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err) // strings and numbers always encode
	}
	return b
}
