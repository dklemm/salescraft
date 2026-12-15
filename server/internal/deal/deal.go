// Package deal is the deals of the CRM core (docs/SPEC.md §3.4, §3.6): a deal belongs to one
// business line and sits in a stage of one of its pipelines, takes the pipeline's motion type and is
// valued by it (Value, pure and property-tested), and is ordered by hand in its board column (rank
// keys, Between). It holds the deal commands (the data permission: every role, and agents by their
// policy), the stage history they write, and the queries that list deals, show one and give a
// pipeline's board with totals per currency.
//
// Deals are line records: a deal of a line hidden from the reader does not exist for them (R-2.6).
// Deals are deleted softly and restored; a deleted deal is not changed.
package deal

import (
	"encoding/json"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The limits of a deal.
const (
	// MaxTitle is the longest title, in characters.
	MaxTitle = 200
	// MaxLostComment is the longest comment on a lost deal, in characters.
	MaxLostComment = 1000
	// MaxTags is the most tags of a deal; MaxTag the longest tag, in characters.
	MaxTags = contact.MaxTags
	MaxTag  = contact.MaxTag
	// MaxPeople is the most people one deal.create adds.
	MaxPeople = 50
)

// Status is a deal's status: open on the board, or closed as won or lost.
type Status string

// The statuses.
const (
	StatusOpen Status = "open"
	StatusWon  Status = "won"
	StatusLost Status = "lost"
)

// Role is a person's role in a deal.
type Role string

// The roles.
const (
	RoleDecisionMaker Role = "decision_maker"
	RoleChampion      Role = "champion"
	RoleInfluencer    Role = "influencer"
	RoleUser          Role = "user"
	RoleBlocker       Role = "blocker"
	RoleOther         Role = "other"
)

// Roles are every role.
var Roles = []Role{RoleDecisionMaker, RoleChampion, RoleInfluencer, RoleUser, RoleBlocker, RoleOther}

// Valid reports whether r is one of Roles.
func (r Role) Valid() bool { return slices.Contains(Roles, r) }

// The expected outcomes of this package's commands and queries (docs/SPEC.md §5.3).
var (
	ErrDealNotFound = command.NotFound("deal_not_found", "no such deal in this workspace")
	ErrDealDeleted  = &command.Error{Kind: command.KindConflict, Code: "deal_deleted", Detail: "the deal is deleted; restore it first"}
	// ErrDealClosed: the deal is won or lost; reopen it first.
	ErrDealClosed = &command.Error{Kind: command.KindConflict, Code: "deal_closed", Detail: "the deal is won or lost; reopen it first"}
	// ErrPipelineMotionMismatch: a deal moves only to a pipeline of its line and motion type.
	ErrPipelineMotionMismatch = command.Invalid("pipeline_motion_mismatch", "a deal moves only to a pipeline of the same business line and motion type")
	// ErrPipelineHasNoStages: a deal needs a stage, and the pipeline has none.
	ErrPipelineHasNoStages = command.Invalid(command.CodeInvalidInput, "the pipeline has no stages: add one first")
)

// Participant is a person of a deal, with their role in it.
type Participant struct {
	PersonID uuid.UUID `json:"personId"`
	Name     string    `json:"name"`
	Role     Role      `json:"role" enum:"decision_maker,champion,influencer,user,blocker,other"`
	Deleted  bool      `json:"deleted,omitempty" doc:"true: the person is deleted"`
}

// Deal is a deal as the API shows it.
type Deal struct {
	ID                  uuid.UUID           `json:"id"`
	BusinessLineID      uuid.UUID           `json:"businessLineId"`
	PipelineID          uuid.UUID           `json:"pipelineId"`
	StageID             uuid.UUID           `json:"stageId"`
	MotionType          pipeline.MotionType `json:"motionType" enum:"consulting,saas_sales,generic" doc:"The pipeline's: it decides the motion fields and the value"`
	Title               string              `json:"title"`
	OrganisationID      *uuid.UUID          `json:"organisationId,omitempty"`
	OrganisationName    string              `json:"organisationName,omitempty" doc:"The organisation's name"`
	OwnerID             *uuid.UUID          `json:"ownerId,omitempty" doc:"The member who owns the deal (a user id with access to the line); absent: nobody"`
	Status              Status              `json:"status" enum:"open,won,lost"`
	WonAt               *time.Time          `json:"wonAt,omitempty"`
	LostAt              *time.Time          `json:"lostAt,omitempty"`
	LostReasonID        *uuid.UUID          `json:"lostReasonId,omitempty"`
	LostComment         string              `json:"lostComment,omitempty"`
	ExpectedCloseDate   string              `json:"expectedCloseDate,omitempty" format:"date"`
	Currency            money.Code          `json:"currency" doc:"The ISO 4217 code of every amount of the deal"`
	Motion              Motion              `json:"motion" doc:"The fields of the deal's motion type"`
	ValueMinor          int64               `json:"valueMinor" doc:"The value its motion computes (an ARR for saas_sales), in minor units; 0 until priced"`
	WeightedValueMinor  int64               `json:"weightedValueMinor" doc:"The value × the stage's win probability, rounded half to even"`
	TCVMinor            *int64              `json:"tcvMinor,omitempty" doc:"saas_sales with a term: the total contract value, MRR × term months"`
	ValueIncomplete     []string            `json:"valueIncomplete" nullable:"false" doc:"The motion fields the value still needs; empty when it is complete"`
	WinProbability      int                 `json:"winProbability" minimum:"0" maximum:"100" doc:"The stage's win probability, in percent"`
	Tags                []string            `json:"tags" nullable:"false"`
	Custom              contact.Custom      `json:"custom" nullable:"false" doc:"The custom field values by key"`
	People              []Participant       `json:"people" nullable:"false" doc:"In the order they were added"`
	Rank                string              `json:"rank" doc:"Orders the open deals of a stage on the board (compare as bytes)"`
	StageEnteredAt      time.Time           `json:"stageEnteredAt"`
	TouchedAt           time.Time           `json:"touchedAt" doc:"When a stage change or a completed activity last touched the deal"`
	RottingDays         int                 `json:"rottingDays" minimum:"0" doc:"The stage's rotting threshold in days; 0: deals in it never rot"`
	IdleDays            int                 `json:"idleDays" minimum:"0" doc:"Whole calendar days since the deal was last touched, in your time zone (tz; a command's answer: UTC)"`
	Rotting             bool                `json:"rotting" doc:"true: open, and untouched for its stage's rotting threshold or longer, in days as idleDays counts them"`
	NextActivity        *NextActivity       `json:"nextActivity,omitempty" doc:"Its open activity due first; absent when it has none"`
	NextActivityMissing bool                `json:"nextActivityMissing" doc:"true: open, and no open activity is planned (the next-activity rule)"`
	Version             int64               `json:"version"`
	CreatedAt           time.Time           `json:"createdAt"`
	CreatedBy           contact.Attribution `json:"createdBy"`
	DeletedAt           *time.Time          `json:"deletedAt,omitempty" doc:"When the deal was deleted; absent while it is in use"`
}

// dealContext is what a deal's answer shows besides its row: its stage's win probability and rotting
// threshold, its organisation's name, its people and its next activity.
type dealContext struct {
	winProbability   int
	rottingDays      int
	organisationName string
	people           []Participant
	next             *db.Activity
}

// dealFrom is the deal as the API shows it, its flags as seen in the view.
func dealFrom(d *db.Deal, c *dealContext, at view) (Deal, error) {
	custom := contact.Custom{}
	if err := json.Unmarshal(d.Custom, &custom); err != nil {
		return Deal{}, fmt.Errorf("deal %s: read its custom values: %w", d.ID, err)
	}
	m, err := motionFrom(d)
	if err != nil {
		return Deal{}, err
	}
	motion := pipeline.MotionType(d.MotionType)
	v, err := Value(motion, &m)
	if err != nil {
		return Deal{}, fmt.Errorf("deal %s: %w", d.ID, err)
	}
	weighted, err := Weighted(d.ValueMinor, c.winProbability)
	if err != nil {
		return Deal{}, err
	}
	tags := d.Tags
	if tags == nil {
		tags = []string{}
	}
	people := c.people
	if people == nil {
		people = []Participant{}
	}
	incomplete := v.Incomplete
	if incomplete == nil {
		incomplete = []string{}
	}
	open := d.Status == string(StatusOpen) && d.DeletedAt == nil
	var next *NextActivity
	if c.next != nil {
		next = nextActivityOf(c.next, at)
	}
	return Deal{
		RottingDays: c.rottingDays, IdleDays: IdleDays(d.TouchedAt, at.now, at.loc),
		Rotting: Rotting(open, c.rottingDays, d.TouchedAt, at.now, at.loc), NextActivity: next,
		NextActivityMissing: NextActivityMissing(open, boolCount(c.next != nil)),
		ID:                  d.ID, BusinessLineID: d.BusinessLineID, PipelineID: d.PipelineID, StageID: d.StageID, MotionType: motion,
		Title: d.Title, OrganisationID: d.OrganisationID, OrganisationName: c.organisationName, OwnerID: d.OwnerID,
		Status: Status(d.Status), WonAt: d.WonAt, LostAt: d.LostAt, LostReasonID: d.LostReasonID, LostComment: d.LostComment,
		ExpectedCloseDate: store.DateText(d.ExpectedCloseDate), Currency: money.Code(d.Currency), Motion: m,
		ValueMinor: d.ValueMinor, WeightedValueMinor: weighted, TCVMinor: v.TCV, ValueIncomplete: incomplete,
		WinProbability: c.winProbability, Tags: tags, Custom: custom, People: people, Rank: d.Rank,
		StageEnteredAt: d.StageEnteredAt, TouchedAt: d.TouchedAt, Version: d.Version, CreatedAt: d.CreatedAt,
		CreatedBy: contact.Attribution{Kind: command.ActorKind(d.CreatedByKind), ID: d.CreatedByID}, DeletedAt: d.DeletedAt,
	}, nil
}

// nextActivityOf is the deal's next activity as its card shows it, due as seen in the view.
func nextActivityOf(a *db.Activity, at view) *NextActivity {
	var day *time.Time
	if a.DueDate.Valid {
		day = &a.DueDate.Time
	}
	return &NextActivity{
		ID: a.ID, Type: a.Type, Subject: a.Subject, DueDate: store.DateText(a.DueDate), DueAt: a.DueAt, AssigneeID: a.AssigneeID,
		Due: DueOf(day, a.DueAt, a.DoneAt != nil, at.now, at.loc),
	}
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// refs are the event's references to the deal (in its line) and its organisation.
func (d *Deal) refs() []command.EntityRef {
	refs := []command.EntityRef{command.InLine("deal", d.ID, d.BusinessLineID)}
	if d.OrganisationID != nil {
		refs = append(refs, command.EntityRef{Type: "organisation", ID: *d.OrganisationID})
	}
	return refs
}

// motionFrom is the deal's motion fields as the API shows them.
func motionFrom(d *db.Deal) (Motion, error) {
	m := Motion{
		FeeType: FeeType(deref(d.FeeType)), FixedFeeMinor: d.FixedFeeMinor, RateMinor: d.RateMinor, RateUnit: RateUnit(deref(d.RateUnit)),
		MonthlyFeeMinor: d.MonthlyFeeMinor, RetainerMonths: intPtr(d.RetainerMonths), ExpectedStart: store.DateText(d.ExpectedStart),
		ProductID: d.ProductID, Plan: deref(d.Plan), Seats: intPtr(d.Seats), MRRMinor: d.MrrMinor, TermMonths: intPtr(d.TermMonths),
		TrialStart: store.DateText(d.TrialStart), TrialEnd: store.DateText(d.TrialEnd), AmountMinor: d.AmountMinor,
	}
	if d.EstimatedUnits.Valid {
		u, err := decimalFrom(d.EstimatedUnits)
		if err != nil {
			return Motion{}, fmt.Errorf("deal %s: estimated units: %w", d.ID, err)
		}
		m.EstimatedUnits = &u
	}
	return m, nil
}

// motionColumns are the motion fields as the database takes them.
type motionColumns struct {
	feeType, rateUnit, plan                 *string
	fixedFee, rate, monthlyFee, mrr, amount *int64
	retainerMonths, seats, termMonths       *int32
	estimatedUnits                          pgtype.Numeric
	expectedStart, trialStart, trialEnd     pgtype.Date
}

// columnsOf is the motion fields, which Check accepted, as the database takes them.
func columnsOf(m *Motion) motionColumns {
	c := motionColumns{
		feeType: textPtr(string(m.FeeType)), rateUnit: textPtr(string(m.RateUnit)), plan: textPtr(strings.TrimSpace(m.Plan)),
		fixedFee: m.FixedFeeMinor, rate: m.RateMinor, monthlyFee: m.MonthlyFeeMinor, mrr: m.MRRMinor, amount: m.AmountMinor,
		retainerMonths: int32Ptr(m.RetainerMonths), seats: int32Ptr(m.Seats), termMonths: int32Ptr(m.TermMonths),
		expectedStart: dateOf(m.ExpectedStart), trialStart: dateOf(m.TrialStart), trialEnd: dateOf(m.TrialEnd),
	}
	if u := m.EstimatedUnits; u != nil {
		c.estimatedUnits = numericOf(*u)
	}
	return c
}

// numericOf is a decimal as Postgres numeric.
func numericOf(d money.Decimal) pgtype.Numeric {
	var n pgtype.Numeric
	if err := n.Scan(d.String()); err != nil {
		panic(fmt.Sprintf("deal: the decimal %s is no numeric: %v", d, err)) // a Decimal's text is always a numeric
	}
	return n
}

// decimalFrom is a Postgres numeric as a decimal, with its scale (numeric(12,2): 2 digits).
func decimalFrom(n pgtype.Numeric) (money.Decimal, error) {
	coef, scale := new(big.Int).Set(n.Int), int(-n.Exp)
	for ; scale < 0; scale++ {
		coef.Mul(coef, big.NewInt(10))
	}
	if !coef.IsInt64() {
		return money.Decimal{}, fmt.Errorf("deal: numeric beyond int64: %w", money.ErrInvalidDecimal)
	}
	d, err := money.NewDecimal(coef.Int64(), scale)
	if err != nil {
		return money.Decimal{}, fmt.Errorf("deal: numeric: %w", err)
	}
	return plainDecimal(d), nil
}

// plainDecimal is d without trailing zeros after its point ("12.50" is "12.5", "3.00" is "3"), the
// form the API shows estimated units in whatever scale they were stored with.
func plainDecimal(d money.Decimal) money.Decimal {
	s := d.String()
	if !strings.Contains(s, ".") {
		return d
	}
	p, err := money.ParseDecimal(strings.TrimSuffix(strings.TrimRight(s, "0"), "."))
	if err != nil {
		return d // fewer digits of the same number always parse
	}
	return p
}

// dateOf is a YYYY-MM-DD date, which Check accepted, as Postgres takes it ("": NULL).
func dateOf(s string) pgtype.Date {
	t, err := parseDate(s)
	if err != nil || t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func textPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	i := int(*v)
	return &i
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	i := int32(*v) //nolint:gosec // checked to be at most MaxSeats or MaxMonths
	return &i
}
