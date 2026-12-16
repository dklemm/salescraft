package contact

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Organisation is an organisation as the API shows it.
type Organisation struct {
	ID            uuid.UUID      `json:"id"`
	Name          string         `json:"name"`
	Domains       []string       `json:"domains" nullable:"false" doc:"Lower-cased, without www., internationalised ones as A-labels (xn--); the first is the main one"`
	Street        string         `json:"street,omitempty"`
	PostalCode    string         `json:"postalCode,omitempty"`
	City          string         `json:"city,omitempty"`
	Region        string         `json:"region,omitempty"`
	Country       string         `json:"country,omitempty" doc:"ISO 3166-1 alpha-2 code; absent when not known"`
	Size          string         `json:"size,omitempty" enum:"1-10,11-50,51-200,201-500,501-1000,1001-5000,5001+" doc:"Employees; absent when not known"`
	Industry      string         `json:"industry,omitempty"`
	OwnerID       *uuid.UUID     `json:"ownerId,omitempty" doc:"The member who owns the organisation (a user id); absent: nobody"`
	Custom        Custom         `json:"custom" nullable:"false" doc:"The custom field values by key"`
	Relationships []Relationship `json:"relationships" nullable:"false" doc:"The organisation's relationships with the business lines you may see"`
	Version       int64          `json:"version"`
	CreatedAt     time.Time      `json:"createdAt"`
	CreatedBy     Attribution    `json:"createdBy"`
	DeletedAt     *time.Time     `json:"deletedAt,omitempty" doc:"When the organisation was deleted; absent while it is not"`
	MergedInto    *uuid.UUID     `json:"mergedInto,omitempty" doc:"The organisation this one was merged into"`
}

// orgText are the text fields of an organisation, in the order of orgTextFields.
type orgText struct {
	street, postalCode, city, region, industry string
}

// orgFields are the fields of an organisation a create or update writes, normalised.
type orgFields struct {
	name, country, size string
	text                orgText
	domains             []string
}

// textLimits are the longest street, postal code, city, region and industry.
var textLimits = []struct {
	field string
	max   int
}{{"street", MaxText}, {"postalCode", MaxPostalCode}, {"city", MaxText}, {"region", MaxText}, {"industry", MaxIndustry}}

// checkOrgFields refuses an organisation's fields that break their rules; nil ones are not given.
func checkOrgFields(name, country, size *string, text []*string) error {
	if name != nil {
		if err := command.CheckName("the name", *name, MaxName); err != nil {
			return fmt.Errorf("check the name: %w", err)
		}
	}
	for i, t := range text {
		if t != nil {
			if err := checkText(textLimits[i].field, *t, textLimits[i].max); err != nil {
				return err
			}
		}
	}
	if country != nil {
		if _, err := NormaliseCountry(*country); err != nil {
			return command.Invalid(command.CodeInvalidInput, "country is "+err.Error())
		}
	}
	if size != nil && *size != "" && !slices.Contains(Sizes, *size) {
		return command.Invalid(command.CodeInvalidInput, "size is one of "+strings.Join(Sizes, ", "))
	}
	return nil
}

// normaliseDomainList normalises a write's domains; nil stays nil (not given).
func normaliseDomainList(domains []string) ([]string, error) {
	if len(domains) > MaxDomains {
		return nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("an organisation has at most %d domains", MaxDomains))
	}
	if domains == nil {
		return nil, nil
	}
	out, err := normaliseDomains(domains)
	if err != nil {
		return nil, command.Invalid(command.CodeInvalidInput, err.Error())
	}
	return out, nil
}

// CreateOrganisationInput is the input of organisation.create.
type CreateOrganisationInput struct {
	Name       string     `json:"name" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	Domains    []string   `json:"domains,omitempty" maxItems:"20" doc:"Web domains, the main one first (a web address is read as its domain: https://www.example.com/about is example.com). One the workspace already has gives that organisation back instead of a new one"`
	Street     string     `json:"street,omitempty" maxLength:"200"`
	PostalCode string     `json:"postalCode,omitempty" maxLength:"20"`
	City       string     `json:"city,omitempty" maxLength:"200"`
	Region     string     `json:"region,omitempty" maxLength:"200"`
	Country    string     `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, in any case"`
	Size       string     `json:"size,omitempty" enum:"1-10,11-50,51-200,201-500,501-1000,1001-5000,5001+" doc:"Employees"`
	Industry   string     `json:"industry,omitempty" maxLength:"100"`
	OwnerID    *uuid.UUID `json:"ownerId,omitempty" doc:"A member of the workspace (a user id); absent: you, if you are one"`
	Custom     Custom     `json:"custom,omitempty" doc:"Custom field values by key (the organisation fields; every required one)"`
}

// VersionOf is NoVersion: a new organisation has no version to check.
func (CreateOrganisationInput) VersionOf() string { return command.NoVersion }

func (in CreateOrganisationInput) fields() (orgFields, error) { //nolint:gocritic // hugeParam: the input is passed by value throughout
	text := []*string{&in.Street, &in.PostalCode, &in.City, &in.Region, &in.Industry}
	if err := checkOrgFields(&in.Name, &in.Country, &in.Size, text); err != nil {
		return orgFields{}, err
	}
	domains, err := normaliseDomainList(in.Domains)
	if err != nil {
		return orgFields{}, err
	}
	country, _ := NormaliseCountry(in.Country) // checked above
	return orgFields{
		name: strings.TrimSpace(in.Name), country: country, size: in.Size, domains: command.NonNil(domains),
		text: orgText{
			street: strings.TrimSpace(in.Street), postalCode: strings.TrimSpace(in.PostalCode), city: strings.TrimSpace(in.City),
			region: strings.TrimSpace(in.Region), industry: strings.TrimSpace(in.Industry),
		},
	}, nil
}

// Validate refuses a blank name and fields that break their rules.
func (in CreateOrganisationInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	_, err := in.fields()
	return err
}

// OrganisationCreated is the answer of organisation.create.
type OrganisationCreated struct {
	Organisation
	Created bool `json:"created" doc:"false: an organisation with one of these domains existed; this is it, unchanged"`
}

// CreateOrganisation adds an organisation, or gives back the one that has one of the domains
// (docs/SPEC.md R-3.3.3).
var CreateOrganisation = command.Define(command.Info{
	Name: "organisation.create", Permission: command.PermData,
	Summary:     "Create an organisation",
	Description: "Creates an organisation. One that already has one of the domains is answered instead, unchanged, with created false; one that is deleted is 409 organisation_deleted.",
}, createOrganisation)

func createOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateOrganisationInput) (OrganisationCreated, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	return newOrganisation(ctx, tx, actor, &in, customfield.ModeCreate)
}

// newOrganisation is organisation.create with the custom values checked in mode, as newPerson's.
func newOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in *CreateOrganisationInput, mode customfield.Mode) (OrganisationCreated, []command.EntityRef, error) {
	f, err := in.fields()
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	// The dedupe comes first, as for people (R-3.3.3, assumed 2026-12-14).
	err = lockKeys(ctx, tx, actor, "domain", f.domains)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	holder, err := domainHolder(ctx, tx, actor, f.domains, uuid.Nil)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	if holder != nil {
		if holder.DeletedAt != nil {
			return OrganisationCreated{}, nil, ErrOrganisationDeleted.WithDetail("the organisation " + holder.ID.String() + " has this domain and is deleted; restore it")
		}
		o, lerr := loadOrganisation(ctx, tx.Q, actor, holder)
		if lerr != nil {
			return OrganisationCreated{}, nil, lerr
		}
		return OrganisationCreated{Organisation: o}, []command.EntityRef{{Type: "organisation", ID: o.ID}}, nil
	}
	owner, err := OwnerOf(ctx, tx, actor, in.OwnerID, nil, true)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	vals, err := CustomValues(ctx, tx, actor, customfield.EntityOrganisation, nil, in.Custom, mode)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	custom, _, err := MergeCustom(Custom{}, vals)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return OrganisationCreated{}, nil, fmt.Errorf("organisation id: %w", err)
	}
	kind, by := Creator(actor)
	r, err := tx.Q.CreateOrganisation(ctx, db.CreateOrganisationParams{
		WorkspaceID: actor.Workspace, ID: id, Name: f.name, Street: f.text.street, PostalCode: f.text.postalCode, City: f.text.city,
		Region: f.text.region, Country: f.country, Size: f.size, Industry: f.text.industry, Custom: custom, OwnerID: owner,
		CreatedByKind: kind, CreatedByID: by,
	})
	if store.ForeignKeyViolation(err, "") {
		return OrganisationCreated{}, nil, ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return OrganisationCreated{}, nil, fmt.Errorf("create the organisation: %w", err)
	}
	err = writeDomains(ctx, tx, actor, id, f.domains)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	o, err := loadOrganisation(ctx, tx.Q, actor, &r)
	if err != nil {
		return OrganisationCreated{}, nil, err
	}
	return OrganisationCreated{Organisation: o, Created: true}, []command.EntityRef{{Type: "organisation", ID: id}}, nil
}

// UpdateOrganisationInput is the input of organisation.update: the fields given change; "" clears a
// text field.
type UpdateOrganisationInput struct {
	OrganisationID uuid.UUID  `json:"organisationId"`
	Name           *string    `json:"name,omitempty" minLength:"1" maxLength:"200" doc:"Surrounding spaces are dropped"`
	Domains        []string   `json:"domains,omitempty" maxItems:"20" doc:"Every domain, the main one first ([] removes them all); a domain another organisation has is 409 organisation_domain_taken"`
	Street         *string    `json:"street,omitempty" maxLength:"200" doc:"\"\" clears it"`
	PostalCode     *string    `json:"postalCode,omitempty" maxLength:"20" doc:"\"\" clears it"`
	City           *string    `json:"city,omitempty" maxLength:"200" doc:"\"\" clears it"`
	Region         *string    `json:"region,omitempty" maxLength:"200" doc:"\"\" clears it"`
	Country        *string    `json:"country,omitempty" maxLength:"2" doc:"ISO 3166-1 alpha-2 code, in any case; \"\" clears it"`
	Size           *string    `json:"size,omitempty" enum:",1-10,11-50,51-200,201-500,501-1000,1001-5000,5001+" doc:"Employees; \"\" clears it"`
	Industry       *string    `json:"industry,omitempty" maxLength:"100" doc:"\"\" clears it"`
	OwnerID        *uuid.UUID `json:"ownerId,omitempty" doc:"A member of the workspace (a user id); the nil id 00000000-0000-0000-0000-000000000000 removes the owner"`
	Custom         Custom     `json:"custom,omitempty" doc:"The custom values that change, by key; null clears one"`
}

func (in UpdateOrganisationInput) text() []*string { //nolint:gocritic // hugeParam: the input is passed by value throughout
	return []*string{in.Street, in.PostalCode, in.City, in.Region, in.Industry}
}

// Validate refuses a blank name and fields that break their rules.
func (in UpdateOrganisationInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if err := checkOrgFields(in.Name, in.Country, in.Size, in.text()); err != nil {
		return err
	}
	_, err := normaliseDomainList(in.Domains)
	return err
}

// UpdatedOrganisation is the answer of the commands that change an organisation: the organisation and
// what changed.
type UpdatedOrganisation struct {
	Organisation
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateOrganisation changes an organisation's fields (If-Match: the organisation's version).
var UpdateOrganisation = command.Define(command.Info{
	Name: "organisation.update", Permission: command.PermData,
	Summary: "Change an organisation's name, domains, address, country, size, industry, owner or custom values",
}, updateOrganisation)

func updateOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateOrganisationInput) (UpdatedOrganisation, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	o, changes, err := changeOrganisation(ctx, tx, actor, &in)
	if err != nil {
		return UpdatedOrganisation{}, nil, err
	}
	return updatedOrganisation(ctx, tx, actor, &o, changes)
}

// changeOrganisation applies organisation.update's input: it locks the organisation (not deleted),
// writes its row when a field changed and touches it (a new version) when only its domains changed.
// It answers the organisation as stored and the changes; nothing is read back.
func changeOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, in *UpdateOrganisationInput) (db.Organisation, []command.Change, error) {
	domains, err := normaliseDomainList(in.Domains)
	if err != nil {
		return db.Organisation{}, nil, err
	}
	o, err := lockOrganisation(ctx, tx, actor, in.OrganisationID)
	if err != nil {
		return db.Organisation{}, nil, err
	}
	if o.DeletedAt != nil {
		return db.Organisation{}, nil, ErrOrganisationDeleted
	}
	next := db.UpdateOrganisationParams{
		WorkspaceID: actor.Workspace, ID: o.ID, Name: o.Name, Street: o.Street, PostalCode: o.PostalCode, City: o.City, Region: o.Region,
		Country: o.Country, Size: o.Size, Industry: o.Industry, OwnerID: o.OwnerID, Custom: o.Custom,
	}
	changes := []command.Change{}
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
		changes = command.AddChange(changes, "name", o.Name, next.Name)
	}
	targets := []*string{&next.Street, &next.PostalCode, &next.City, &next.Region, &next.Industry}
	for i, t := range in.text() {
		if t != nil {
			before := *targets[i]
			*targets[i] = strings.TrimSpace(*t)
			changes = command.AddChange(changes, textLimits[i].field, before, *targets[i])
		}
	}
	if in.Country != nil {
		next.Country, _ = NormaliseCountry(*in.Country) // checked by Validate
		changes = command.AddChange(changes, "country", o.Country, next.Country)
	}
	if in.Size != nil {
		next.Size = *in.Size
		changes = command.AddChange(changes, "size", o.Size, next.Size)
	}
	if in.OwnerID != nil {
		if next.OwnerID, err = OwnerOf(ctx, tx, actor, in.OwnerID, nil, false); err != nil {
			return db.Organisation{}, nil, err
		}
		changes = ownerChange(changes, o.OwnerID, next.OwnerID)
	}
	if next.Custom, changes, err = UpdateCustom(ctx, tx, actor, customfield.EntityOrganisation, nil, o.ID, o.Custom, in.Custom, changes); err != nil {
		return db.Organisation{}, nil, err
	}
	fieldsChanged := len(changes) > 0
	if changes, err = replaceDomains(ctx, tx, actor, o.ID, domains, changes); err != nil {
		return db.Organisation{}, nil, err
	}
	switch {
	case fieldsChanged:
		o, err = tx.Q.UpdateOrganisation(ctx, next)
	case len(changes) > 0:
		o, err = tx.Q.TouchOrganisation(ctx, db.TouchOrganisationParams{WorkspaceID: actor.Workspace, ID: o.ID})
	}
	if store.ForeignKeyViolation(err, "") {
		return db.Organisation{}, nil, ErrOwnerNotMember // the owner left the workspace meanwhile
	}
	if err != nil {
		return db.Organisation{}, nil, fmt.Errorf("update the organisation: %w", err)
	}
	return o, changes, nil
}

// replaceDomains gives the organisation exactly the domains (nil: leaves them), appending the change.
func replaceDomains(ctx context.Context, tx command.Tx, actor *command.Actor, org uuid.UUID, domains []string, changes []command.Change) ([]command.Change, error) {
	if domains == nil {
		return changes, nil
	}
	rows, err := tx.Q.ListOrganisationDomains(ctx, db.ListOrganisationDomainsParams{WorkspaceID: actor.Workspace, OrganisationIds: []uuid.UUID{org}})
	if err != nil {
		return nil, fmt.Errorf("read the domains: %w", err)
	}
	old := make([]string, len(rows))
	for i := range rows {
		old[i] = rows[i].Domain
	}
	if slices.Equal(old, domains) {
		return changes, nil
	}
	err = lockKeys(ctx, tx, actor, "domain", domains)
	if err != nil {
		return nil, err
	}
	holder, err := domainHolder(ctx, tx, actor, domains, org)
	if err != nil {
		return nil, err
	}
	if holder != nil {
		return nil, ErrOrganisationDomainTaken.WithDetail("the organisation " + holder.ID.String() + " has one of these domains; merge the two instead")
	}
	if err = tx.Q.DeleteOrganisationDomains(ctx, db.DeleteOrganisationDomainsParams{WorkspaceID: actor.Workspace, OrganisationID: org}); err != nil {
		return nil, fmt.Errorf("remove the domains: %w", err)
	}
	err = writeDomains(ctx, tx, actor, org, domains)
	if err != nil {
		return nil, err
	}
	return listChange(changes, "domains", old, domains), nil
}

// OrganisationInput names an organisation: the input of organisation.delete and organisation.restore.
type OrganisationInput struct {
	OrganisationID uuid.UUID `json:"organisationId"`
}

// DeleteOrganisation deletes an organisation softly: it leaves the lists, its page says so, and it can
// be restored; its people, relationships, deals and history stay. Deleting a deleted organisation
// changes nothing.
var DeleteOrganisation = command.Define(command.Info{
	Name: "organisation.delete", Permission: command.PermData,
	Summary: "Delete an organisation (it can be restored)",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in OrganisationInput) (UpdatedOrganisation, []command.EntityRef, error) {
	return setOrganisationDeleted(ctx, tx, actor, in.OrganisationID, true)
})

// RestoreOrganisation restores a deleted organisation. Restoring one that is not deleted changes
// nothing.
var RestoreOrganisation = command.Define(command.Info{
	Name: "organisation.restore", Permission: command.PermData,
	Summary: "Restore a deleted organisation",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in OrganisationInput) (UpdatedOrganisation, []command.EntityRef, error) {
	return setOrganisationDeleted(ctx, tx, actor, in.OrganisationID, false)
})

func setOrganisationDeleted(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, deleted bool) (UpdatedOrganisation, []command.EntityRef, error) {
	o, err := lockOrganisation(ctx, tx, actor, id)
	if err != nil {
		return UpdatedOrganisation{}, nil, err
	}
	if (o.DeletedAt != nil) == deleted {
		return updatedOrganisation(ctx, tx, actor, &o, []command.Change{})
	}
	if o.MergedInto != nil {
		return UpdatedOrganisation{}, nil, ErrOrganisationMerged.WithDetail("the organisation was merged into " + o.MergedInto.String() + "; it cannot be restored")
	}
	before := o.DeletedAt
	if o, err = tx.Q.SetOrganisationDeleted(ctx, db.SetOrganisationDeletedParams{WorkspaceID: actor.Workspace, ID: id, Deleted: deleted}); err != nil {
		return UpdatedOrganisation{}, nil, fmt.Errorf("delete or restore the organisation: %w", err)
	}
	return updatedOrganisation(ctx, tx, actor, &o, DeletedChange(before, o.DeletedAt))
}

// updatedOrganisation is a changed organisation as the command answers it, with the event's reference.
func updatedOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, o *db.Organisation, changes []command.Change) (UpdatedOrganisation, []command.EntityRef, error) {
	out, err := loadOrganisation(ctx, tx.Q, actor, o)
	if err != nil {
		return UpdatedOrganisation{}, nil, err
	}
	return UpdatedOrganisation{Organisation: out, Changes: changes}, []command.EntityRef{{Type: "organisation", ID: o.ID}}, nil
}

// lockOrganisation locks an organisation for a command that changes it, at the version the caller read.
func lockOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.Organisation, error) {
	o, err := tx.Q.LockOrganisation(ctx, db.LockOrganisationParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Organisation{}, ErrOrganisationNotFound
	}
	if err != nil {
		return db.Organisation{}, fmt.Errorf("lock the organisation: %w", err)
	}
	if err = tx.CheckExpectedVersion(o.Version); err != nil {
		return db.Organisation{}, fmt.Errorf("organisation %s: %w", id, err)
	}
	return o, nil
}

// shareOrganisation share-locks an organisation that is not deleted, for a command that links a
// record to it.
func shareOrganisation(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) error {
	o, err := tx.Q.ShareOrganisation(ctx, db.ShareOrganisationParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrOrganisationNotFound
	case err != nil:
		return fmt.Errorf("read the organisation: %w", err)
	case o.DeletedAt != nil:
		return ErrOrganisationDeleted
	}
	return nil
}

// domainHolder is the organisation other than except that holds one of the domains (the holder of the
// first domain held, in the order given), deleted or not; nil when none does.
func domainHolder(ctx context.Context, tx command.Tx, actor *command.Actor, domains []string, except uuid.UUID) (*db.Organisation, error) {
	if len(domains) == 0 {
		return nil, nil //nolint:nilnil // no domain, no holder
	}
	rows, err := tx.Q.FindOrganisationsByDomains(ctx, db.FindOrganisationsByDomainsParams{WorkspaceID: actor.Workspace, Domains: domains})
	if err != nil {
		return nil, fmt.Errorf("look up the domains: %w", err)
	}
	for _, d := range domains {
		for i := range rows {
			if rows[i].Domain != d || rows[i].ID == except {
				continue
			}
			o, err := tx.Q.GetOrganisation(ctx, db.GetOrganisationParams{WorkspaceID: actor.Workspace, ID: rows[i].ID})
			if err != nil {
				return nil, fmt.Errorf("read the organisation with the domain: %w", err)
			}
			return &o, nil
		}
	}
	return nil, nil //nolint:nilnil // nobody holds them
}

func writeDomains(ctx context.Context, tx command.Tx, actor *command.Actor, org uuid.UUID, domains []string) error {
	if len(domains) == 0 {
		return nil
	}
	err := tx.Q.InsertOrganisationDomains(ctx, db.InsertOrganisationDomainsParams{WorkspaceID: actor.Workspace, OrganisationID: org, Domains: domains})
	if err != nil {
		return fmt.Errorf("write the domains: %w", err)
	}
	return nil
}
