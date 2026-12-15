// Package contact is the people, organisations and relationships of the CRM core (docs/SPEC.md
// §3.3): people and organisations belong to the whole workspace (D2), a relationship is a person's or
// an organisation's standing with one business line. It holds their commands (the data permission:
// every role, and agents by their policy), the queries that list and show them, the normalisation of
// email addresses, domains and countries (what dedupe compares and the outreach rules read), and the
// reference lookup the custom field validator checks person_ref and org_ref values with (NewRefs).
//
// Creating a person whose address, or an organisation whose domain, the workspace already has gives
// the existing record back (created: false) instead of a second one. Records are deleted softly and
// restored; a deleted record is not changed. Two people, or two organisations, are merged into one
// (merge.go): every reference to the one merged away moves to the survivor.
package contact

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The limits of a record.
const (
	// MaxName is the longest name of a person or organisation, in characters.
	MaxName = 200
	// MaxText is the longest title, street, city or region, in characters.
	MaxText = 200
	// MaxPostalCode is the longest postal code; MaxIndustry the longest industry, in characters.
	MaxPostalCode = 20
	MaxIndustry   = 100
	// MaxEmails, MaxPhones and MaxDomains bound the lists of one record.
	MaxEmails  = 20
	MaxPhones  = 20
	MaxDomains = 20
	// maxPeopleShown is the most people an organisation's page lists (peopleCount counts them all).
	maxPeopleShown = 100
)

// Status is a relationship's status with its business line.
type Status string

// The statuses (docs/SPEC.md §3.3).
const (
	StatusProspect     Status = "prospect"
	StatusActive       Status = "active"
	StatusCustomer     Status = "customer"
	StatusFormer       Status = "former"
	StatusPartner      Status = "partner"
	StatusDoNotContact Status = "do_not_contact"
)

// Statuses are every status.
var Statuses = []Status{StatusProspect, StatusActive, StatusCustomer, StatusFormer, StatusPartner, StatusDoNotContact}

// Valid reports whether s is one of Statuses.
func (s Status) Valid() bool { return slices.Contains(Statuses, s) }

// Basis is a contact basis: why a business line may contact the person or organisation (docs/SPEC.md §3.14).
type Basis string

// The contact bases.
const (
	BasisCold             Basis = "cold"
	BasisInbound          Basis = "inbound"
	BasisConsent          Basis = "consent"
	BasisExistingCustomer Basis = "existing_customer"
	BasisReferral         Basis = "referral"
)

// Bases are every contact basis.
var Bases = []Basis{BasisCold, BasisInbound, BasisConsent, BasisExistingCustomer, BasisReferral}

// Valid reports whether b is one of Bases.
func (b Basis) Valid() bool { return slices.Contains(Bases, b) }

// Sizes are an organisation's size buckets, by number of employees.
var Sizes = []string{"1-10", "11-50", "51-200", "201-500", "501-1000", "1001-5000", "5001+"}

// The expected outcomes of this package's commands (docs/SPEC.md §5.3).
var (
	ErrPersonNotFound   = command.NotFound("person_not_found", "no such person in this workspace")
	ErrPersonDeleted    = &command.Error{Kind: command.KindConflict, Code: "person_deleted", Detail: "the person is deleted; restore them first"}
	ErrPersonEmailTaken = &command.Error{Kind: command.KindConflict, Code: "person_email_taken", Detail: "another person has this email address"}

	ErrOrganisationNotFound    = command.NotFound("organisation_not_found", "no such organisation in this workspace")
	ErrOrganisationDeleted     = &command.Error{Kind: command.KindConflict, Code: "organisation_deleted", Detail: "the organisation is deleted; restore it first"}
	ErrOrganisationDomainTaken = &command.Error{Kind: command.KindConflict, Code: "organisation_domain_taken", Detail: "another organisation has this domain"}

	ErrRelationshipNotFound = command.NotFound("relationship_not_found", "no such relationship in this workspace")
	ErrRelationshipExists   = &command.Error{Kind: command.KindConflict, Code: "relationship_exists", Detail: "the person or organisation already has a relationship with this business line"}

	ErrOwnerNotMember    = command.Invalid("owner_not_member", "the owner must be a member of this workspace")
	ErrOwnerNoLineAccess = command.Invalid("owner_no_line_access", "the owner must be a member with access to the record's business line")
)

// Attribution is who created a record: a person (a user), an agent, the system (crmd itself), or an
// integration (a capture token or an ingest key). The enum lists command.ActorKinds; a test holds the
// two together.
type Attribution struct {
	Kind command.ActorKind `json:"kind" enum:"user,agent,system,integration" doc:"A person (a user), an agent, crmd itself, or an integration (a capture token or an ingest key)"`
	ID   *uuid.UUID        `json:"id,omitempty" doc:"The user, agent or integration; absent for the system"`
}

func attribution(kind string, id *uuid.UUID) Attribution {
	return Attribution{Kind: command.ActorKind(kind), ID: id}
}

// Creator is the attribution of a record the actor creates, as the database keeps it.
func Creator(actor *command.Actor) (kind string, id *uuid.UUID) {
	if actor.Kind == command.ActorSystem {
		return string(actor.Kind), nil
	}
	a := actor.ID
	return string(actor.Kind), &a
}

// Phone is a phone number as entered, with an optional label.
type Phone struct {
	Label  string `json:"label,omitempty" maxLength:"50" doc:"What the number is, e.g. mobile or work"`
	Number string `json:"number" minLength:"1" maxLength:"50" doc:"As entered, with at least one digit"`
}

// Custom is a record's custom values by key (docs/SPEC.md R-3.8.6), as the validator normalised them.
type Custom = map[string]json.RawMessage

// decodeCustom reads a record's custom values. The column holds a JSON object this package wrote, so
// one that does not read back is a broken invariant.
func decodeCustom(what string, id uuid.UUID, b []byte) (Custom, error) {
	out := Custom{}
	if err := json.Unmarshal(b, &out); err != nil {
		return nil, fmt.Errorf("%s %s: read its custom values: %w", what, id, err)
	}
	return out, nil
}

// CustomValues validates the custom values written to a record of the entity type (of the line, for
// a relationship) against the fields the actor may see, as customfield.Validate does; a refusal is 422
// invalid_input with every reason. On create every required field needs a value.
func CustomValues(ctx context.Context, tx command.Tx, actor *command.Actor, entity customfield.EntityType, line *uuid.UUID,
	raw Custom, mode customfield.Mode,
) (customfield.Values, error) {
	if mode == customfield.ModeUpdate && len(raw) == 0 {
		return customfield.Values{}, nil
	}
	defs, err := customfield.Defs(ctx, tx.Q, actor, entity)
	if err != nil {
		return nil, fmt.Errorf("custom fields: %w", err)
	}
	vals, err := customfield.Validate(ctx, defs, customfield.Record{EntityType: entity, BusinessLine: line}, raw, mode, NewRefs(tx.Q, actor.Workspace))
	var refused *customfield.InvalidValuesError
	if errors.As(err, &refused) {
		return nil, fmt.Errorf("custom values: %w", refused.Command())
	}
	if err != nil {
		return nil, fmt.Errorf("custom values: %w", err)
	}
	return vals, nil
}

// MergeCustom applies validated values to a record's custom values: a nil value clears its key, the
// others replace theirs. It returns the new object as JSON and a change per key whose value changed
// (field custom.<key>).
func MergeCustom(old Custom, vals customfield.Values) ([]byte, []command.Change, error) {
	merged := make(Custom, len(old)+len(vals))
	for k, v := range old {
		merged[k] = v
	}
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	changes := []command.Change{}
	for _, k := range keys {
		before, had := old[k]
		if vals[k] == nil {
			if had {
				delete(merged, k)
				changes = append(changes, command.Change{Field: "custom." + k, From: before, To: nil})
			}
			continue
		}
		after, err := json.Marshal(vals[k])
		if err != nil {
			return nil, nil, fmt.Errorf("encode custom.%s: %w", k, err)
		}
		if had && jsonEqual(before, after) {
			continue
		}
		merged[k] = after
		var from any
		if had {
			from = before
		}
		changes = append(changes, command.Change{Field: "custom." + k, From: from, To: json.RawMessage(after)})
	}
	b, err := json.Marshal(merged)
	if err != nil {
		return nil, nil, fmt.Errorf("encode the custom values: %w", err)
	}
	return b, changes, nil
}

// jsonEqual reports whether two JSON values are equal as values (the database may space or order
// them differently from encoding/json).
func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	ja, errA := json.Marshal(x)
	jb, errB := json.Marshal(y)
	return errA == nil && errB == nil && bytes.Equal(ja, jb)
}

// OwnerOf resolves the owner of a record the actor writes: the one asked for (uuid.Nil: none), which
// must be a member of the workspace and, for a record of a business line, one with access to it; or,
// when none is asked for on create (dflt), the actor if they are such a member (agents and the system
// never own records; docs/assumptions/crm-core.md#a7).
func OwnerOf(ctx context.Context, tx command.Tx, actor *command.Actor, asked, line *uuid.UUID, dflt bool) (*uuid.UUID, error) {
	if asked == nil {
		if !dflt || actor.Kind != command.ActorUser {
			return nil, nil //nolint:nilnil // no owner is a valid answer, not a failure
		}
		self := actor.ID
		if err := checkOwner(ctx, tx, actor, self, line); err != nil {
			var cmdErr *command.Error
			if errors.As(err, &cmdErr) {
				return nil, nil //nolint:nilnil // the actor cannot own it: the record has no owner
			}
			return nil, err
		}
		return &self, nil
	}
	if *asked == uuid.Nil {
		return nil, nil //nolint:nilnil // the nil id asks for no owner
	}
	if err := checkOwner(ctx, tx, actor, *asked, line); err != nil {
		return nil, err
	}
	o := *asked
	return &o, nil
}

// checkOwner refuses an owner who is not a member of the workspace, or, for a record of a line, has
// no access to it.
func checkOwner(ctx context.Context, tx command.Tx, actor *command.Actor, owner uuid.UUID, line *uuid.UUID) error {
	acc, err := tx.Q.GetMemberAccess(ctx, db.GetMemberAccessParams{WorkspaceID: actor.Workspace, UserID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrOwnerNotMember
	}
	if err != nil {
		return fmt.Errorf("read the owner's membership: %w", err)
	}
	if line != nil && !acc.AllLines && !slices.Contains(acc.Lines, *line) {
		return ErrOwnerNoLineAccess
	}
	return nil
}

// ownerChange is the change of an owner, as the API shows owners: null for none.
func ownerChange(changes []command.Change, from, to *uuid.UUID) []command.Change {
	return command.AddIDChange(changes, "ownerId", from, to)
}

// listChange appends the change of a list field when the two lists differ.
func listChange[T comparable](changes []command.Change, field string, from, to []T) []command.Change {
	if slices.Equal(from, to) {
		return changes
	}
	return append(changes, command.Change{Field: field, From: from, To: to})
}

// lockLine share-locks a business line the actor may see and that is not archived: a command that
// adds or changes a record of the line holds it, so the line is not archived meanwhile (docs/SPEC.md
// R-3.2.1). A line hidden from the actor is not found (R-2.6).
func lockLine(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) error {
	_, err := ShareLine(ctx, tx, actor, id, pipeline.ErrBusinessLineNotFound)
	return err
}

// ShareLine share-locks a business line the actor may see and that is not archived, and answers it:
// a command that adds or changes a record of the line holds it, so the line is not archived meanwhile
// (docs/SPEC.md R-3.2.1). hidden is the answer for a line hidden from the actor (R-2.6), e.g. the
// not-found of the record that names the line.
func ShareLine(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, hidden *command.Error) (db.BusinessLine, error) {
	l, err := tx.Q.ShareBusinessLine(ctx, db.ShareBusinessLineParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(l.ID)):
		return db.BusinessLine{}, hidden
	case err != nil:
		return db.BusinessLine{}, fmt.Errorf("read the business line: %w", err)
	case l.ArchivedAt != nil:
		return db.BusinessLine{}, pipeline.ErrBusinessLineArchived
	}
	return l, nil
}

// DeletedChange is the change of a record deleted or restored.
func DeletedChange(from, to *time.Time) []command.Change {
	return []command.Change{{Field: "deletedAt", From: timeOrNil(from), To: timeOrNil(to)}}
}

func timeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}

// Commands are this package's commands.
func Commands() []command.Command {
	return []command.Command{
		CreateOrganisation, UpdateOrganisation, DeleteOrganisation, RestoreOrganisation, MergeOrganisations,
		CreatePerson, UpdatePerson, DeletePerson, RestorePerson, MergePeople, LinkOrganisation, UnlinkOrganisation,
		CreateRelationship, UpdateRelationship, DeleteRelationship,
	}
}
