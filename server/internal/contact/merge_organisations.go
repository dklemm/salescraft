package contact

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MergeOrganisationsInput is the input of organisation.merge.
type MergeOrganisationsInput struct {
	SurvivorID    uuid.UUID `json:"survivorId" doc:"The organisation that stays"`
	MergedID      uuid.UUID `json:"mergedId" doc:"The organisation merged into the survivor: deleted afterwards, with mergedInto naming the survivor"`
	MergedVersion *int64    `json:"mergedVersion,omitempty" minimum:"1" doc:"The merged organisation's version you read; 409 version_conflict when it changed since"`
	Fields        []string  `json:"fields,omitempty" maxItems:"100" pattern:"^(name|address|country|size|industry|ownerId|custom[.][a-z][a-z0-9_]{0,62})$" doc:"The fields whose value is taken from the merged organisation: name, address (street, postal code, city and region together), country, size, industry, ownerId or custom.<key>. The others keep the survivor's value, or take the merged organisation's where the survivor has none"`
}

// VersionOf names the survivor: If-Match carries its version (mergedVersion the merged one's).
func (MergeOrganisationsInput) VersionOf() string { return "surviving organisation" }

// Validate refuses a merge of an organisation with itself and fields a merge does not take.
func (in MergeOrganisationsInput) Validate() error {
	return checkMergeInput(in.SurvivorID, in.MergedID, in.Fields, organisationMergeFields)
}

// OrganisationMoved is what an organisation merge gave the survivor.
type OrganisationMoved struct {
	Domains []string    `json:"domains" nullable:"false" doc:"The merged organisation's domains, now the survivor's (after its own)"`
	People  []uuid.UUID `json:"people" nullable:"false" doc:"The people who worked for the merged organisation and not for the survivor, now linked to the survivor"`
	MergeMoved
}

// MergedOrganisations is the answer of organisation.merge: the survivor as it is now, what changed on
// it, the merged organisation and what moved.
type MergedOrganisations struct {
	UpdatedOrganisation
	MergedID uuid.UUID         `json:"mergedId" doc:"The organisation merged away (deleted, mergedInto naming the survivor)"`
	Moved    OrganisationMoved `json:"moved"`
}

// EventResult is the answer without the survivor's relationships (the event records no business line).
//
//nolint:gocritic // hugeParam: a value receiver, so the output value the layer holds implements EventResult.
func (o MergedOrganisations) EventResult() any {
	o.Organisation = o.withoutLines()
	return o
}

// MergeOrganisations merges one organisation into another (docs/SPEC.md R-3.3.8).
var MergeOrganisations = command.Define(command.Info{
	Name: "organisation.merge", Permission: command.PermData,
	Summary: "Merge one organisation into another",
	Description: "Moves everything of the merged organisation (domains, people's links, deals, activities, notes, relationships, leads, " +
		"places on prospect lists, org_ref custom values naming it) to the survivor and deletes the merged organisation, with mergedInto naming the survivor. " +
		"Where both had a relationship in use with a line, the survivor's stays, with the tags of both, and becomes do_not_contact when either was. " +
		"Where both are on a prospect list, the survivor's place stays, excluded when either was. " +
		"A merge that changes a record of a business line you may not work in is 403 business_line_forbidden.",
}, mergeOrganisations)

func mergeOrganisations(ctx context.Context, tx command.Tx, actor *command.Actor, in MergeOrganisationsInput) (MergedOrganisations, []command.EntityRef, error) {
	sv, m, err := lockOrganisationPair(ctx, tx, actor, in)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	s := subject{survivor: sv.ID, merge: m.ID}
	moved := OrganisationMoved{MergeMoved: newMergeMoved()}
	ownKeys, err := prepareMerge(ctx, tx, actor, s, &moved.MergeMoved)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	before, err := loadOrganisation(ctx, tx.Q, actor, &sv)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	next, svCustom, mCustom, err := mergedOrganisationFields(&sv, &m, in.Fields, ownKeys)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	err = moveOrganisationDetails(ctx, tx, actor, s, &moved)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	err = moveRelationships(ctx, tx, actor, s, &moved.MergeMoved)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	err = moveLinked(ctx, tx, actor, s, &moved.MergeMoved, nil)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	if _, err = tx.Q.MarkOrganisationMerged(ctx, db.MarkOrganisationMergedParams{WorkspaceID: actor.Workspace, ID: m.ID, MergedInto: &sv.ID, Custom: mCustom}); err != nil {
		return MergedOrganisations{}, nil, fmt.Errorf("mark the merged organisation: %w", err)
	}
	next.Custom = svCustom
	after, err := tx.Q.UpdateOrganisation(ctx, next)
	if err != nil {
		return MergedOrganisations{}, nil, fmt.Errorf("update the survivor: %w", err)
	}
	out, err := loadOrganisation(ctx, tx.Q, actor, &after)
	if err != nil {
		return MergedOrganisations{}, nil, err
	}
	refs := []command.EntityRef{{Type: "organisation", ID: sv.ID}, {Type: "organisation", ID: m.ID}}
	return MergedOrganisations{
		UpdatedOrganisation: UpdatedOrganisation{Organisation: out, Changes: organisationMergeChanges(&before, &out)},
		MergedID:            m.ID, Moved: moved,
	}, refs, nil
}

// lockOrganisationPair locks the survivor and the merged organisation (in id order) and refuses a merge
// of one that is not found or deleted, or changed since the caller read it.
func lockOrganisationPair(ctx context.Context, tx command.Tx, actor *command.Actor, in MergeOrganisationsInput) (sv, m db.Organisation, err error) {
	locked := map[uuid.UUID]db.Organisation{}
	for _, id := range mergeOrder(in.SurvivorID, in.MergedID) {
		o, lerr := tx.Q.LockOrganisation(ctx, db.LockOrganisationParams{WorkspaceID: actor.Workspace, ID: id})
		if lerr != nil {
			return db.Organisation{}, db.Organisation{}, notFoundOr(lerr, ErrOrganisationNotFound, "lock the organisation")
		}
		locked[id] = o
	}
	sv, m = locked[in.SurvivorID], locked[in.MergedID]
	switch {
	case sv.DeletedAt != nil:
		return db.Organisation{}, db.Organisation{}, ErrOrganisationDeleted.WithDetail("the surviving organisation " + sv.ID.String() + " is deleted; restore it first")
	case m.DeletedAt != nil:
		return db.Organisation{}, db.Organisation{}, ErrOrganisationDeleted.WithDetail("the organisation to merge " + m.ID.String() + " is deleted")
	}
	if err = tx.CheckExpectedVersion(sv.Version); err != nil {
		return db.Organisation{}, db.Organisation{}, fmt.Errorf("organisation %s: %w", sv.ID, err)
	}
	err = checkMergedVersion(in.MergedVersion, m.Version)
	if err != nil {
		return db.Organisation{}, db.Organisation{}, err
	}
	// The domains that move are claimed as on create, so a create running meanwhile finds them with
	// the survivor.
	rows, err := tx.Q.ListOrganisationDomains(ctx, db.ListOrganisationDomainsParams{WorkspaceID: actor.Workspace, OrganisationIds: []uuid.UUID{m.ID}})
	if err != nil {
		return db.Organisation{}, db.Organisation{}, fmt.Errorf("read the domains: %w", err)
	}
	domains := make([]string, len(rows))
	for i := range rows {
		domains[i] = rows[i].Domain
	}
	err = lockKeys(ctx, tx, actor, "domain", domains)
	if err != nil {
		return db.Organisation{}, db.Organisation{}, err
	}
	return sv, m, nil
}

// mergedOrganisationFields are the survivor's fields after the merge, and the survivor's and the
// merged organisation's custom values (with references to the merged one naming the survivor), as
// JSON. The address (street, postal code, city, region) moves as one: the merged one's when named, or
// when the survivor has none.
func mergedOrganisationFields(sv, m *db.Organisation, fields, refKeys []string) (next db.UpdateOrganisationParams, svCustom, mCustom []byte, err error) {
	next = db.UpdateOrganisationParams{
		WorkspaceID: sv.WorkspaceID, ID: sv.ID, Name: sv.Name, Street: sv.Street, PostalCode: sv.PostalCode, City: sv.City,
		Region: sv.Region, Country: sv.Country, Size: sv.Size, Industry: sv.Industry, OwnerID: sv.OwnerID,
	}
	if takes(fields, "name", false, false) {
		next.Name = m.Name
	}
	noAddress := func(o *db.Organisation) bool {
		return o.Street == "" && o.PostalCode == "" && o.City == "" && o.Region == ""
	}
	if takes(fields, "address", noAddress(sv), noAddress(m)) {
		next.Street, next.PostalCode, next.City, next.Region = m.Street, m.PostalCode, m.City, m.Region
	}
	if takes(fields, "country", sv.Country == "", m.Country == "") {
		next.Country = m.Country
	}
	if takes(fields, "size", sv.Size == "", m.Size == "") {
		next.Size = m.Size
	}
	if takes(fields, "industry", sv.Industry == "", m.Industry == "") {
		next.Industry = m.Industry
	}
	if takes(fields, "ownerId", sv.OwnerID == nil, m.OwnerID == nil) {
		next.OwnerID = m.OwnerID
	}
	svVals, err := decodeCustom("organisation", sv.ID, sv.Custom)
	if err != nil {
		return next, nil, nil, err
	}
	mVals, err := decodeCustom("organisation", m.ID, m.Custom)
	if err != nil {
		return next, nil, nil, err
	}
	if svCustom, err = json.Marshal(rewriteOwnRefs(mergedCustom(svVals, mVals, fields), refKeys, m.ID, sv.ID)); err != nil {
		return next, nil, nil, fmt.Errorf("encode the survivor's custom values: %w", err)
	}
	if mCustom, err = json.Marshal(rewriteOwnRefs(mVals, refKeys, m.ID, sv.ID)); err != nil {
		return next, nil, nil, fmt.Errorf("encode the merged organisation's custom values: %w", err)
	}
	return next, svCustom, mCustom, nil
}

// moveOrganisationDetails gives the survivor the merged organisation's domains, the people's links and
// its deals; a person who worked for both keeps their link to the survivor, as their main one when
// the merged organisation was.
func moveOrganisationDetails(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, moved *OrganisationMoved) error {
	ws := actor.Workspace
	var err error
	if moved.Domains, err = tx.Q.MoveOrganisationDomains(ctx, db.MoveOrganisationDomainsParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the domains: %w", err)
	}
	if moved.People, err = tx.Q.MoveOrganisationLinks(ctx, db.MoveOrganisationLinksParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the people's links: %w", err)
	}
	dropped, err := tx.Q.DropOrganisationLinks(ctx, db.DropOrganisationLinksParams{WorkspaceID: ws, OrganisationID: s.merge})
	if err != nil {
		return fmt.Errorf("drop the people's links: %w", err)
	}
	var primary []uuid.UUID
	touched := slices.Clone(moved.People)
	for _, d := range dropped {
		touched = append(touched, d.PersonID)
		if d.IsPrimary {
			primary = append(primary, d.PersonID)
		}
	}
	if len(primary) > 0 {
		if err = tx.Q.MakePrimaryLinks(ctx, db.MakePrimaryLinksParams{WorkspaceID: ws, OrganisationID: s.survivor, PersonIds: primary}); err != nil {
			return fmt.Errorf("keep the people's main organisation: %w", err)
		}
	}
	if len(touched) > 0 {
		if err = tx.Q.TouchPeople(ctx, db.TouchPeopleParams{WorkspaceID: ws, Ids: touched}); err != nil {
			return fmt.Errorf("version the people: %w", err)
		}
	}
	if moved.Deals, err = tx.Q.MoveOrganisationDeals(ctx, db.MoveOrganisationDealsParams{WorkspaceID: ws, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("move the deals: %w", err)
	}
	moved.Domains, moved.People, moved.Deals = command.NonNil(moved.Domains), command.NonNil(moved.People), command.NonNil(moved.Deals)
	return nil
}

// organisationMergeChanges are the survivor's changes, as organisation.update answers them.
func organisationMergeChanges(before, after *Organisation) []command.Change {
	changes := command.AddChange([]command.Change{}, "name", before.Name, after.Name)
	changes = command.AddChange(changes, "street", before.Street, after.Street)
	changes = command.AddChange(changes, "postalCode", before.PostalCode, after.PostalCode)
	changes = command.AddChange(changes, "city", before.City, after.City)
	changes = command.AddChange(changes, "region", before.Region, after.Region)
	changes = command.AddChange(changes, "country", before.Country, after.Country)
	changes = command.AddChange(changes, "size", before.Size, after.Size)
	changes = command.AddChange(changes, "industry", before.Industry, after.Industry)
	changes = ownerChange(changes, before.OwnerID, after.OwnerID)
	changes = customChanges(changes, before.Custom, after.Custom)
	return listChange(changes, "domains", before.Domains, after.Domains)
}
