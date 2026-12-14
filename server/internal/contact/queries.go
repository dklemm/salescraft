package contact

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// errNoActor is a bug in the caller: a query needs the actor it reads for.
var errNoActor = errors.New("contact: a query needs an actor with a workspace")

// Reader runs the contacts' queries in the actor's workspace. People and organisations are the whole
// workspace's; their relationships are shown only in the business lines the actor may see (docs/SPEC.md
// R-2.6).
type Reader struct {
	store *store.Store
}

// NewReader reads through the store.
func NewReader(st *store.Store) *Reader { return &Reader{store: st} }

// Filter narrows a list of people or organisations. Zero values filter nothing.
type Filter struct {
	// Q is matched, whatever its case, anywhere in the name and in the addresses (people) or domains
	// (organisations).
	Q string
	// Owner keeps the records this member owns.
	Owner uuid.UUID
	// BusinessLine keeps the records with a relationship in use with this line (one the reader may
	// see); Status those whose relationship has this status (in BusinessLine, or in any line the
	// reader may see).
	BusinessLine uuid.UUID
	Status       Status
	// Country keeps the records of this country (ISO 3166-1 alpha-2, any case).
	Country string
	// Deleted adds the deleted records.
	Deleted bool
}

// Cursor is where a list of people or organisations continues: after this name and id.
type Cursor struct {
	Name string    `json:"n"`
	ID   uuid.UUID `json:"i"`
}

// CursorOf is the cursor after a person or organisation.
func CursorOf(name string, id uuid.UUID) Cursor { return Cursor{Name: name, ID: id} }

// listParams are a filter's parameters, as both lists take them.
type listParams struct {
	includeDeleted, byRelationship, allLines bool
	owner, line, afterID                     *uuid.UUID
	country, q, status, afterName            *string
	lines                                    []uuid.UUID
}

func paramsOf(actor *command.Actor, f *Filter, after *Cursor) listParams {
	p := listParams{
		includeDeleted: f.Deleted, allLines: actor.HasAllLines(), lines: slices.Clone(actor.Lines.Lines),
		byRelationship: f.BusinessLine != uuid.Nil || f.Status != "",
	}
	if p.lines == nil {
		p.lines = []uuid.UUID{}
	}
	if f.Owner != uuid.Nil {
		p.owner = &f.Owner
	}
	if f.BusinessLine != uuid.Nil {
		p.line = &f.BusinessLine
	}
	if f.Status != "" {
		s := string(f.Status)
		p.status = &s
	}
	if c := strings.ToUpper(strings.TrimSpace(f.Country)); c != "" {
		p.country = &c
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		pattern := "%" + likeEscaper.Replace(q) + "%"
		p.q = &pattern
	}
	if after != nil {
		p.afterName, p.afterID = &after.Name, &after.ID
	}
	return p
}

// likeEscaper escapes the characters ILIKE gives a meaning (\ is its default escape character).
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// read runs fn in a transaction scoped to the actor's workspace.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	if err := r.store.WithTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error { return fn(q) }); err != nil {
		return fmt.Errorf("contact: read: %w", err)
	}
	return nil
}

// People lists up to limit+1 people by name, then id, after the cursor (nil: from the first): the
// caller cuts the page and makes the next cursor from the last person shown.
func (r *Reader) People(ctx context.Context, actor *command.Actor, f *Filter, after *Cursor, limit int) ([]Person, error) {
	var out []Person
	err := r.read(ctx, actor, func(q *db.Queries) error {
		p := paramsOf(actor, f, after)
		rows, err := q.ListPeople(ctx, db.ListPeopleParams{
			WorkspaceID: actor.Workspace, IncludeDeleted: p.includeDeleted, OwnerID: p.owner, Country: p.country, Q: p.q,
			ByRelationship: p.byRelationship, AllLines: p.allLines, Lines: p.lines, BusinessLineID: p.line, Status: p.status,
			AfterName: p.afterName, AfterID: p.afterID, RowLimit: rowLimit(limit),
		})
		if err != nil {
			return fmt.Errorf("list the people: %w", err)
		}
		out, err = loadPeople(ctx, q, actor, rows)
		return err
	})
	return out, err
}

// Person reads one person, deleted or not, with their relationships in the lines the actor may see.
func (r *Reader) Person(ctx context.Context, actor *command.Actor, id uuid.UUID) (Person, error) {
	var out Person
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := q.GetPerson(ctx, db.GetPersonParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrPersonNotFound
		}
		if err != nil {
			return fmt.Errorf("read the person: %w", err)
		}
		out, err = loadPerson(ctx, q, actor, &row)
		return err
	})
	return out, err
}

// OrganisationPerson is a person who works for an organisation.
type OrganisationPerson struct {
	PersonID uuid.UUID `json:"personId"`
	Name     string    `json:"name"`
	JobTitle string    `json:"jobTitle,omitempty"`
	Primary  bool      `json:"primary" doc:"true: it is the person's main organisation"`
}

// OrganisationDetail is an organisation with the people who work for it.
type OrganisationDetail struct {
	Organisation
	People      []OrganisationPerson `json:"people" nullable:"false" doc:"The people (not deleted) who work for it, by name: the first 100"`
	PeopleCount int64                `json:"peopleCount" doc:"How many people (not deleted) work for it"`
}

// Organisations lists up to limit+1 organisations by name, then id, after the cursor (nil: from the
// first), as People does.
func (r *Reader) Organisations(ctx context.Context, actor *command.Actor, f *Filter, after *Cursor, limit int) ([]Organisation, error) {
	var out []Organisation
	err := r.read(ctx, actor, func(q *db.Queries) error {
		p := paramsOf(actor, f, after)
		rows, err := q.ListOrganisations(ctx, db.ListOrganisationsParams{
			WorkspaceID: actor.Workspace, IncludeDeleted: p.includeDeleted, OwnerID: p.owner, Country: p.country, Q: p.q,
			ByRelationship: p.byRelationship, AllLines: p.allLines, Lines: p.lines, BusinessLineID: p.line, Status: p.status,
			AfterName: p.afterName, AfterID: p.afterID, RowLimit: rowLimit(limit),
		})
		if err != nil {
			return fmt.Errorf("list the organisations: %w", err)
		}
		out, err = loadOrganisations(ctx, q, actor, rows)
		return err
	})
	return out, err
}

// Organisation reads one organisation, deleted or not, with its relationships in the lines the actor
// may see and the people who work for it.
func (r *Reader) Organisation(ctx context.Context, actor *command.Actor, id uuid.UUID) (OrganisationDetail, error) {
	var out OrganisationDetail
	err := r.read(ctx, actor, func(q *db.Queries) error {
		row, err := q.GetOrganisation(ctx, db.GetOrganisationParams{WorkspaceID: actor.Workspace, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrOrganisationNotFound
		}
		if err != nil {
			return fmt.Errorf("read the organisation: %w", err)
		}
		if out.Organisation, err = loadOrganisation(ctx, q, actor, &row); err != nil {
			return err
		}
		people, err := q.ListOrganisationPeople(ctx, db.ListOrganisationPeopleParams{WorkspaceID: actor.Workspace, OrganisationID: id, RowLimit: maxPeopleShown})
		if err != nil {
			return fmt.Errorf("read the organisation's people: %w", err)
		}
		out.People = make([]OrganisationPerson, len(people))
		for i := range people {
			out.People[i] = OrganisationPerson{PersonID: people[i].PersonID, Name: people[i].Name, JobTitle: people[i].JobTitle, Primary: people[i].IsPrimary}
		}
		if out.PeopleCount, err = q.CountOrganisationPeople(ctx, db.CountOrganisationPeopleParams{WorkspaceID: actor.Workspace, OrganisationID: id}); err != nil {
			return fmt.Errorf("count the organisation's people: %w", err)
		}
		return nil
	})
	return out, err
}

// rowLimit is the rows a page of limit items reads: one more, to know whether another page follows.
func rowLimit(limit int) int32 {
	const most = 1000
	return int32(min(max(limit, 0), most) + 1)
}

// loadPerson is one person as the API shows them, to the actor.
func loadPerson(ctx context.Context, q *db.Queries, actor *command.Actor, row *db.Person) (Person, error) {
	out, err := loadPeople(ctx, q, actor, []db.Person{*row})
	if err != nil {
		return Person{}, err
	}
	return out[0], nil
}

// loadPeople are the people as the API shows them, to the actor: with their addresses, phones,
// organisations and their relationships in the lines the actor may see.
func loadPeople(ctx context.Context, q *db.Queries, actor *command.Actor, rows []db.Person) ([]Person, error) {
	out := make([]Person, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	at := make(map[uuid.UUID]*Person, len(rows))
	for i := range rows {
		r := &rows[i]
		custom, err := decodeCustom("person", r.ID, r.Custom)
		if err != nil {
			return nil, err
		}
		out[i] = Person{
			ID: r.ID, Name: r.Name, Title: r.Title, Country: r.Country, Emails: []string{}, Phones: []Phone{},
			Organisations: []PersonOrganisation{}, OwnerID: r.OwnerID, Custom: custom, Relationships: []Relationship{},
			Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: attribution(r.CreatedByKind, r.CreatedByID),
			DeletedAt: r.DeletedAt, MergedInto: r.MergedInto,
		}
		ids[i], at[r.ID] = r.ID, &out[i]
	}
	emails, err := q.ListPersonEmails(ctx, db.ListPersonEmailsParams{WorkspaceID: actor.Workspace, PersonIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the emails: %w", err)
	}
	for _, e := range emails {
		at[e.PersonID].Emails = append(at[e.PersonID].Emails, e.Email)
	}
	phones, err := q.ListPersonPhones(ctx, db.ListPersonPhonesParams{WorkspaceID: actor.Workspace, PersonIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the phones: %w", err)
	}
	for _, p := range phones {
		at[p.PersonID].Phones = append(at[p.PersonID].Phones, Phone{Label: p.Label, Number: p.Number})
	}
	orgs, err := q.ListPersonOrganisations(ctx, db.ListPersonOrganisationsParams{WorkspaceID: actor.Workspace, PersonIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the organisations: %w", err)
	}
	for _, o := range orgs {
		at[o.PersonID].Organisations = append(at[o.PersonID].Organisations,
			PersonOrganisation{OrganisationID: o.OrganisationID, Name: o.Name, JobTitle: o.JobTitle, Primary: o.IsPrimary})
	}
	rels, err := relationshipsOf(ctx, q, actor, ids, nil)
	if err != nil {
		return nil, err
	}
	for i := range rels {
		p := at[*rels[i].PersonID]
		p.Relationships = append(p.Relationships, rels[i])
	}
	return out, nil
}

// loadOrganisation is one organisation as the API shows it, to the actor.
func loadOrganisation(ctx context.Context, q *db.Queries, actor *command.Actor, row *db.Organisation) (Organisation, error) {
	out, err := loadOrganisations(ctx, q, actor, []db.Organisation{*row})
	if err != nil {
		return Organisation{}, err
	}
	return out[0], nil
}

// loadOrganisations are the organisations as the API shows them, to the actor: with their domains and
// their relationships in the lines the actor may see.
func loadOrganisations(ctx context.Context, q *db.Queries, actor *command.Actor, rows []db.Organisation) ([]Organisation, error) {
	out := make([]Organisation, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	ids := make([]uuid.UUID, len(rows))
	at := make(map[uuid.UUID]*Organisation, len(rows))
	for i := range rows {
		r := &rows[i]
		custom, err := decodeCustom("organisation", r.ID, r.Custom)
		if err != nil {
			return nil, err
		}
		out[i] = Organisation{
			ID: r.ID, Name: r.Name, Domains: []string{}, Street: r.Street, PostalCode: r.PostalCode, City: r.City, Region: r.Region,
			Country: r.Country, Size: r.Size, Industry: r.Industry, OwnerID: r.OwnerID, Custom: custom, Relationships: []Relationship{},
			Version: r.Version, CreatedAt: r.CreatedAt, CreatedBy: attribution(r.CreatedByKind, r.CreatedByID),
			DeletedAt: r.DeletedAt, MergedInto: r.MergedInto,
		}
		ids[i], at[r.ID] = r.ID, &out[i]
	}
	domains, err := q.ListOrganisationDomains(ctx, db.ListOrganisationDomainsParams{WorkspaceID: actor.Workspace, OrganisationIds: ids})
	if err != nil {
		return nil, fmt.Errorf("read the domains: %w", err)
	}
	for _, d := range domains {
		at[d.OrganisationID].Domains = append(at[d.OrganisationID].Domains, d.Domain)
	}
	rels, err := relationshipsOf(ctx, q, actor, nil, ids)
	if err != nil {
		return nil, err
	}
	for i := range rels {
		o := at[*rels[i].OrganisationID]
		o.Relationships = append(o.Relationships, rels[i])
	}
	return out, nil
}

// relationshipsOf are the relationships in use of the people and organisations in the lines the
// actor may see, by the line's name.
func relationshipsOf(ctx context.Context, q *db.Queries, actor *command.Actor, people, orgs []uuid.UUID) ([]Relationship, error) {
	lines := slices.Clone(actor.Lines.Lines)
	if lines == nil {
		lines = []uuid.UUID{}
	}
	if people == nil {
		people = []uuid.UUID{}
	}
	if orgs == nil {
		orgs = []uuid.UUID{}
	}
	rows, err := q.ListRelationshipsOf(ctx, db.ListRelationshipsOfParams{
		WorkspaceID: actor.Workspace, PersonIds: people, OrganisationIds: orgs, AllLines: actor.HasAllLines(), Lines: lines,
	})
	if err != nil {
		return nil, fmt.Errorf("read the relationships: %w", err)
	}
	out := make([]Relationship, len(rows))
	for i := range rows {
		if out[i], err = relationshipFrom(&rows[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
