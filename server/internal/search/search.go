// Package search is the CRM's global search (docs/SPEC.md R-3.3.9): one term finds people (by name,
// email address or phone number), organisations (by name or domain), deals and leads (by title),
// typo-tolerant with trigram similarity (pg_trgm, migration 00010). People and organisations belong to
// the whole workspace; deals and leads only show in the business lines the reader may see (R-2.6). Deleted and merged
// records are left out. The terms never reach logs, spans or metrics.
package search

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

const (
	// MaxTerm is the longest search term, in characters; a term is at least one character.
	MaxTerm = 100
	// PerKind is the most hits of each kind a search answers.
	PerKind = 5
	// MinAnywhere is the shortest term (in characters) found anywhere in a field. A shorter one matches
	// only the start of a field or, by word similarity, of one of its words: one or two letters are
	// part of nearly every record, and scoring them all is past the API's time budget (BenchmarkSearch).
	MinAnywhere = 3
	// minPhoneDigits is the fewest digits a term needs to be searched as a phone number.
	minPhoneDigits = 3
	// threshold is the word similarity (0 to 1) from which a near match counts: low enough for a
	// misspelt short name ("Jonh" finds "John Smith"), high enough to leave out noise.
	threshold = 0.3
)

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("search: a query needs an actor with a workspace")

// ErrTerm refuses a term that is blank, longer than MaxTerm or holds a control character.
var ErrTerm = command.Invalid(command.CodeInvalidInput, fmt.Sprintf("q is 1 to %d characters, not blank, without control characters", MaxTerm))

// PersonHit is a person a search found.
type PersonHit struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email,omitempty" doc:"Their main email address; absent when they have none"`
}

// OrganisationHit is an organisation a search found.
type OrganisationHit struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Domain string    `json:"domain,omitempty" doc:"Its main domain; absent when it has none"`
}

// DealHit is a deal a search found.
type DealHit struct {
	ID             uuid.UUID `json:"id"`
	Title          string    `json:"title"`
	BusinessLineID uuid.UUID `json:"businessLineId"`
	PipelineID     uuid.UUID `json:"pipelineId"`
	Status         string    `json:"status" enum:"open,won,lost"`
}

// LeadHit is a lead a search found.
type LeadHit struct {
	ID             uuid.UUID `json:"id"`
	Title          string    `json:"title"`
	BusinessLineID uuid.UUID `json:"businessLineId"`
	Status         string    `json:"status" enum:"new,qualified,disqualified,converted"`
}

// Results are a search's hits by kind, the best first, at most PerKind of each.
type Results struct {
	People        []PersonHit       `json:"people" nullable:"false"`
	Organisations []OrganisationHit `json:"organisations" nullable:"false"`
	Deals         []DealHit         `json:"deals" nullable:"false"`
	Leads         []LeadHit         `json:"leads" nullable:"false"`
}

// Term is a search term as the queries take it: lower-cased with its spaces collapsed, the LIKE
// patterns of it anywhere (Contains) and at the start (Starts), and its digits when it reads as a phone
// number ("" otherwise).
type Term struct {
	Q, Contains, Starts, Digits string
}

// Pattern is the LIKE pattern a field matches: Contains, or Starts for a term shorter than
// MinAnywhere.
func (t *Term) Pattern() string {
	if utf8.RuneCountInString(t.Q) < MinAnywhere {
		return t.Starts
	}
	return t.Contains
}

// ParseTerm normalises a search term, or refuses it (ErrTerm).
func ParseTerm(raw string) (Term, error) {
	q := strings.Join(strings.Fields(strings.ToLower(raw)), " ")
	if q == "" || utf8.RuneCountInString(raw) > MaxTerm || !utf8.ValidString(raw) || command.HasControl(raw) {
		return Term{}, ErrTerm
	}
	escaped := store.EscapeLike(q)
	return Term{Q: q, Contains: "%" + escaped + "%", Starts: escaped + "%", Digits: phoneDigits(q)}, nil
}

// phoneDigits are the digits of a term written as a phone number (digits, spaces and + - . / ( )),
// with at least minPhoneDigits of them; "" for any other term.
func phoneDigits(q string) string {
	var b strings.Builder
	for _, r := range q {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case unicode.IsSpace(r) || strings.ContainsRune("+-./()", r):
		default:
			return ""
		}
	}
	if b.Len() < minPhoneDigits {
		return ""
	}
	return b.String()
}

// Reader runs the search in the actor's workspace.
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Search finds the people, organisations, deals and leads (of the lines the actor may see) that match
// the term raw, at most PerKind of each, the best first.
func (r *Reader) Search(ctx context.Context, actor *command.Actor, raw string) (Results, error) {
	if actor == nil || actor.Workspace == uuid.Nil {
		return Results{}, errNoActor
	}
	t, err := ParseTerm(raw)
	if err != nil {
		return Results{}, err
	}
	out := Results{People: []PersonHit{}, Organisations: []OrganisationHit{}, Deals: []DealHit{}, Leads: []LeadHit{}}
	err = r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		return search(ctx, q, actor, &t, &out)
	})
	if err != nil {
		return Results{}, fmt.Errorf("search: %w", err)
	}
	trace.SpanFromContext(ctx).SetAttributes(
		attribute.Int("search.people", len(out.People)),
		attribute.Int("search.organisations", len(out.Organisations)),
		attribute.Int("search.deals", len(out.Deals)),
		attribute.Int("search.leads", len(out.Leads)),
	)
	return out, nil
}

func search(ctx context.Context, q *db.Queries, actor *command.Actor, t *Term, out *Results) error {
	if err := q.SetSearchThreshold(ctx, strconv.FormatFloat(threshold, 'f', -1, 64)); err != nil {
		return fmt.Errorf("set the similarity threshold: %w", err)
	}
	ws, pattern := actor.Workspace, t.Pattern()
	people, err := q.SearchPeople(ctx, db.SearchPeopleParams{WorkspaceID: ws, Q: t.Q, Contains: pattern, Digits: t.Digits, RowLimit: PerKind})
	if err != nil {
		return fmt.Errorf("people: %w", err)
	}
	for _, p := range people {
		out.People = append(out.People, PersonHit{ID: p.ID, Name: p.Name, Email: p.Email})
	}
	orgs, err := q.SearchOrganisations(ctx, db.SearchOrganisationsParams{WorkspaceID: ws, Q: t.Q, Contains: pattern, RowLimit: PerKind})
	if err != nil {
		return fmt.Errorf("organisations: %w", err)
	}
	for _, o := range orgs {
		out.Organisations = append(out.Organisations, OrganisationHit{ID: o.ID, Name: o.Name, Domain: o.Domain})
	}
	deals, err := q.SearchDeals(ctx, db.SearchDealsParams{
		WorkspaceID: ws, Q: t.Q, Contains: pattern, AllLines: actor.HasAllLines(), Lines: actor.LineList(), RowLimit: PerKind,
	})
	if err != nil {
		return fmt.Errorf("deals: %w", err)
	}
	for _, d := range deals {
		out.Deals = append(out.Deals, DealHit{ID: d.ID, Title: d.Title, BusinessLineID: d.BusinessLineID, PipelineID: d.PipelineID, Status: d.Status})
	}
	leads, err := q.SearchLeads(ctx, db.SearchLeadsParams{
		WorkspaceID: ws, Q: t.Q, Contains: pattern, AllLines: actor.HasAllLines(), Lines: actor.LineList(), RowLimit: PerKind,
	})
	if err != nil {
		return fmt.Errorf("leads: %w", err)
	}
	for _, l := range leads {
		out.Leads = append(out.Leads, LeadHit{ID: l.ID, Title: l.Title, BusinessLineID: l.BusinessLineID, Status: l.Status})
	}
	return nil
}
