package contact

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// A merge (docs/SPEC.md R-3.3.8) folds one person into another, or one organisation into another, in
// one transaction: every reference to the record merged away (emails or domains, phones, organisation
// links, deal places or deals, activities, notes, relationships, leads, places on prospect lists,
// person_ref and org_ref custom values) moves to the survivor, and the merged record is deleted with
// mergedInto naming the survivor. Where both had a relationship in use with a line, the survivor's
// stays, with the tags of both, and becomes do_not_contact when either was
// (docs/assumptions/crm-core.md#a5). Where both are on a prospect list, the survivor's place stays,
// excluded when either was.

// The expected outcomes of a merge.
var (
	ErrPersonMerged       = &command.Error{Kind: command.KindConflict, Code: "person_merged", Detail: "the person was merged into another; they cannot be restored"}
	ErrOrganisationMerged = &command.Error{Kind: command.KindConflict, Code: "organisation_merged", Detail: "the organisation was merged into another; it cannot be restored"}

	errMergeSelf = command.Invalid(command.CodeInvalidInput, "survivorId and mergedId name the same record")
)

// customField is a field name taken from the merged record: custom.<key>.
var customField = regexp.MustCompile(`^custom\.[a-z][a-z0-9_]{0,62}$`)

// The fields a merge may take from the merged record instead of the survivor's.
var (
	personMergeFields       = []string{"name", "title", "country", "ownerId"}
	organisationMergeFields = []string{"name", "address", "country", "size", "industry", "ownerId"}
)

// maxMergeFields bounds the fields a merge names.
const maxMergeFields = 100

// checkMergeInput refuses a merge of a record with itself and fields a merge does not take.
func checkMergeInput(survivor, merged uuid.UUID, fields, allowed []string) error {
	if survivor == merged {
		return errMergeSelf
	}
	if len(fields) > maxMergeFields {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("fields names at most %d fields", maxMergeFields))
	}
	for _, f := range fields {
		if !slices.Contains(allowed, f) && !customField.MatchString(f) {
			return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("fields: %q is none of %s or custom.<key>", clip(f), strings.Join(allowed, ", ")))
		}
	}
	return nil
}

// RecordRef names a record whose reference custom values a merge rewrote.
type RecordRef struct {
	Type string    `json:"type" enum:"person,organisation,relationship,deal"`
	ID   uuid.UUID `json:"id"`
}

// MergeMoved are the records a merge gave to the survivor, both kinds of merge.
type MergeMoved struct {
	Deals                 []uuid.UUID `json:"deals" nullable:"false" doc:"The deals the merged record was on (a person) or of (an organisation), now the survivor's"`
	Activities            []uuid.UUID `json:"activities" nullable:"false" doc:"The activities linked to the merged record, now linked to the survivor"`
	Notes                 []uuid.UUID `json:"notes" nullable:"false" doc:"The notes linked to the merged record, now linked to the survivor"`
	Relationships         []uuid.UUID `json:"relationships" nullable:"false" doc:"The merged record's relationships that now belong to the survivor (deleted ones too), apart from those in combinedRelationships"`
	CombinedRelationships []uuid.UUID `json:"combinedRelationships" nullable:"false" doc:"The merged record's relationships in use with a line the survivor also had one in use with: combined into the survivor's and deleted; never also in relationships"`
	References            []RecordRef `json:"references" nullable:"false" doc:"The records whose person_ref or org_ref custom values named the merged record and now name the survivor"`
	Leads                 []uuid.UUID `json:"leads" nullable:"false" doc:"The merged record's leads (deleted ones too), now the survivor's"`
	ListMembers           []uuid.UUID `json:"listMembers" nullable:"false" doc:"The merged record's places on prospect lists (member ids), now the survivor's"`
	CombinedListMembers   []uuid.UUID `json:"combinedListMembers" nullable:"false" doc:"The merged record's places on prospect lists the survivor is on too: removed, the survivor's place staying (excluded, with the merged one's reason, when only the merged one's was); never also in listMembers"`
}

func newMergeMoved() MergeMoved {
	return MergeMoved{
		Deals: []uuid.UUID{}, Activities: []uuid.UUID{}, Notes: []uuid.UUID{}, Relationships: []uuid.UUID{},
		CombinedRelationships: []uuid.UUID{}, References: []RecordRef{}, Leads: []uuid.UUID{}, ListMembers: []uuid.UUID{},
		CombinedListMembers: []uuid.UUID{},
	}
}

// subject is the person or the organisation a merge folds, for the steps both kinds share.
type subject struct {
	person          bool
	survivor, merge uuid.UUID
}

// relationshipOwner is the subject column a relationship of id has: its person or its organisation.
func (s subject) relationshipOwner(id uuid.UUID) (person, org *uuid.UUID) {
	if s.person {
		return &id, nil
	}
	return nil, &id
}

// checkMergeLines refuses a merge that changes a record of a business line the actor may not work in
// (R-2.6): the merged record's relationships, deals, activities and notes of a deal, and the line
// records whose reference values name it.
func checkMergeLines(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, holders []db.CustomRefHoldersRow) error {
	var (
		lines []uuid.UUID
		err   error
	)
	m := s.merge
	if s.person {
		lines, err = tx.Q.MergeLinesOfPerson(ctx, db.MergeLinesOfPersonParams{WorkspaceID: actor.Workspace, PersonID: &m})
	} else {
		lines, err = tx.Q.MergeLinesOfOrganisation(ctx, db.MergeLinesOfOrganisationParams{WorkspaceID: actor.Workspace, OrganisationID: &m})
	}
	if err != nil {
		return fmt.Errorf("read the lines the merge changes: %w", err)
	}
	for i := range holders {
		if holders[i].BusinessLineID != nil {
			lines = append(lines, *holders[i].BusinessLineID)
		}
	}
	for _, l := range lines {
		if !actor.CanAccessLine(l) {
			return command.ErrLineForbidden.WithDetail("the merge changes records of a business line you have no access to; ask someone with access to all of the record's lines")
		}
	}
	return nil
}

// refKeys are the keys of the reference fields of a type (person_ref or org_ref), by entity type.
type refKeys map[customfield.EntityType][]string

func readRefKeys(ctx context.Context, tx command.Tx, actor *command.Actor, typ customfield.Type) (refKeys, error) {
	rows, err := tx.Q.RefFieldKeys(ctx, db.RefFieldKeysParams{WorkspaceID: actor.Workspace, Type: string(typ)})
	if err != nil {
		return nil, fmt.Errorf("read the reference fields: %w", err)
	}
	keys := refKeys{}
	for _, r := range rows {
		e := customfield.EntityType(r.EntityType)
		keys[e] = append(keys[e], r.Key)
	}
	return keys, nil
}

// refHolders are the records (but the survivor and the merged one) whose reference values name the
// merged record; none, without a query, when the workspace has no reference fields of the type.
func refHolders(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, keys refKeys) ([]db.CustomRefHoldersRow, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	rows, err := tx.Q.CustomRefHolders(ctx, db.CustomRefHoldersParams{
		WorkspaceID: actor.Workspace, ExceptIds: []uuid.UUID{s.survivor, s.merge}, Ref: s.merge,
		PersonKeys:       command.NonNil(keys[customfield.EntityPerson]),
		OrganisationKeys: command.NonNil(keys[customfield.EntityOrganisation]),
		RelationshipKeys: command.NonNil(keys[customfield.EntityRelationship]),
		DealKeys:         command.NonNil(keys[customfield.EntityDeal]),
	})
	if err != nil {
		return nil, fmt.Errorf("find the references to the merged record: %w", err)
	}
	return rows, nil
}

// rewriteRefs makes the holders' reference values name the survivor, a new version each.
func rewriteRefs(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, keys refKeys, holders []db.CustomRefHoldersRow) ([]RecordRef, error) {
	byType := map[string][]uuid.UUID{}
	out := make([]RecordRef, len(holders))
	for i, h := range holders {
		byType[h.EntityType] = append(byType[h.EntityType], h.ID)
		out[i] = RecordRef{Type: h.EntityType, ID: h.ID}
	}
	for typ, ids := range byType {
		k := keys[customfield.EntityType(typ)]
		var err error
		switch customfield.EntityType(typ) {
		case customfield.EntityPerson:
			err = tx.Q.RewritePeopleRefs(ctx, db.RewritePeopleRefsParams{WorkspaceID: actor.Workspace, Ids: ids, Keys: k, FromID: s.merge, ToID: s.survivor})
		case customfield.EntityOrganisation:
			err = tx.Q.RewriteOrganisationRefs(ctx, db.RewriteOrganisationRefsParams{WorkspaceID: actor.Workspace, Ids: ids, Keys: k, FromID: s.merge, ToID: s.survivor})
		case customfield.EntityRelationship:
			err = tx.Q.RewriteRelationshipRefs(ctx, db.RewriteRelationshipRefsParams{WorkspaceID: actor.Workspace, Ids: ids, Keys: k, FromID: s.merge, ToID: s.survivor})
		case customfield.EntityDeal:
			err = tx.Q.RewriteDealRefs(ctx, db.RewriteDealRefsParams{WorkspaceID: actor.Workspace, Ids: ids, Keys: k, FromID: s.merge, ToID: s.survivor})
		default:
			err = fmt.Errorf("no references of entity type %q", typ)
		}
		if err != nil {
			return nil, fmt.Errorf("rewrite the references of the %s records: %w", typ, err)
		}
	}
	return out, nil
}

// rewriteOwnRefs makes the reference values of the keys in custom that name from name to instead.
func rewriteOwnRefs(custom Custom, keys []string, from, to uuid.UUID) Custom {
	want, _ := json.Marshal(from.String())
	with, _ := json.Marshal(to.String())
	for _, k := range keys {
		if v, ok := custom[k]; ok && jsonEqual(v, want) {
			custom[k] = with
		}
	}
	return custom
}

// mergedCustom is the survivor's custom values with the merged record's for the keys the survivor has
// none of, and the merged record's (or none) for the keys fields names (custom.<key>).
func mergedCustom(survivor, merged Custom, fields []string) Custom {
	out := make(Custom, len(survivor)+len(merged))
	for k, v := range survivor {
		out[k] = v
	}
	for k, v := range merged {
		if _, ok := out[k]; !ok {
			out[k] = v
		}
	}
	for _, f := range fields {
		k, ok := strings.CutPrefix(f, "custom.")
		if !ok {
			continue
		}
		if v, has := merged[k]; has {
			out[k] = v
		} else {
			delete(out, k)
		}
	}
	return out
}

// customChanges are the changes (custom.<key>) from one record's custom values to another's.
func customChanges(changes []command.Change, before, after Custom) []command.Change {
	keys := make([]string, 0, len(before)+len(after))
	for k := range before {
		keys = append(keys, k)
	}
	for k := range after {
		if _, ok := before[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		b, hadB := before[k]
		a, hasA := after[k]
		if hadB && hasA && jsonEqual(b, a) {
			continue
		}
		var from, to any
		if hadB {
			from = b
		}
		if hasA {
			to = a
		}
		changes = append(changes, command.Change{Field: "custom." + k, From: from, To: to})
	}
	return changes
}

// takes reports whether the merge takes the field from the merged record: it is named, or the
// survivor has no value (blank) and the merged record has one.
func takes(fields []string, field string, survivorBlank, mergedBlank bool) bool {
	return slices.Contains(fields, field) || (survivorBlank && !mergedBlank)
}

// moveRelationships gives the merged record's relationships to the survivor. Where both had one with a
// line, the survivor's stays: its status, contact basis and owner, the tags of both (the survivor's
// first, at most MaxTags), the merged one's custom values for the keys it has none of, and
// do_not_contact when either was; the merged one is deleted (docs/assumptions/crm-core.md#a5).
func moveRelationships(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, moved *MergeMoved) error {
	survivorRels, err := subjectRelationships(ctx, tx, actor, s, s.survivor)
	if err != nil {
		return err
	}
	mergedRels, err := subjectRelationships(ctx, tx, actor, s, s.merge)
	if err != nil {
		return err
	}
	live := map[uuid.UUID]*db.Relationship{}
	for i := range survivorRels {
		if survivorRels[i].DeletedAt == nil {
			live[survivorRels[i].BusinessLineID] = &survivorRels[i]
		}
	}
	person, org := s.relationshipOwner(s.survivor)
	for i := range mergedRels {
		m := &mergedRels[i]
		keep := live[m.BusinessLineID]
		retire := m.DeletedAt == nil && keep != nil
		if retire {
			err = combineRelationship(ctx, tx, actor, keep, m)
			if err != nil {
				return err
			}
		}
		_, err = tx.Q.MoveRelationship(ctx, db.MoveRelationshipParams{
			WorkspaceID: actor.Workspace, ID: m.ID, PersonID: person, OrganisationID: org, Retire: retire,
		})
		if err != nil {
			return fmt.Errorf("move the relationship %s: %w", m.ID, err)
		}
		if retire {
			moved.CombinedRelationships = append(moved.CombinedRelationships, m.ID)
		} else {
			moved.Relationships = append(moved.Relationships, m.ID)
		}
	}
	return nil
}

// combineRelationship gives the survivor's relationship the merged one's tags, its custom values for
// keys it has none of, and do_not_contact when the merged one is.
func combineRelationship(ctx context.Context, tx command.Tx, actor *command.Actor, keep, m *db.Relationship) error {
	status := keep.Status
	if m.Status == string(StatusDoNotContact) {
		status = string(StatusDoNotContact)
	}
	keepCustom, err := decodeCustom("relationship", keep.ID, keep.Custom)
	if err != nil {
		return err
	}
	mCustom, err := decodeCustom("relationship", m.ID, m.Custom)
	if err != nil {
		return err
	}
	custom, err := json.Marshal(mergedCustom(keepCustom, mCustom, nil))
	if err != nil {
		return fmt.Errorf("encode the relationship's custom values: %w", err)
	}
	_, err = tx.Q.UpdateRelationship(ctx, db.UpdateRelationshipParams{
		WorkspaceID: actor.Workspace, ID: keep.ID, Status: status, ContactBasis: keep.ContactBasis, OwnerID: keep.OwnerID,
		Tags: UniteTags(keep.Tags, m.Tags), Custom: custom,
	})
	if err != nil {
		return fmt.Errorf("combine the relationships: %w", err)
	}
	return nil
}

// UniteTags are the tags of a then those of b not among them, whatever their case, at most MaxTags.
func UniteTags(a, b []string) []string {
	out := make([]string, 0, len(a)+len(b))
	seen := map[string]bool{}
	for _, t := range slices.Concat(a, b) {
		if k := strings.ToLower(t); !seen[k] && len(out) < MaxTags {
			seen[k] = true
			out = append(out, t)
		}
	}
	return out
}

func subjectRelationships(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, id uuid.UUID) ([]db.Relationship, error) {
	var (
		rows []db.Relationship
		err  error
	)
	if s.person {
		rows, err = tx.Q.PersonRelationships(ctx, db.PersonRelationshipsParams{WorkspaceID: actor.Workspace, PersonID: id})
	} else {
		rows, err = tx.Q.OrganisationRelationships(ctx, db.OrganisationRelationshipsParams{WorkspaceID: actor.Workspace, OrganisationID: id})
	}
	if err != nil {
		return nil, fmt.Errorf("read the relationships: %w", err)
	}
	return rows, nil
}

// moveLinked gives the merged record's activities, notes, leads and places on prospect lists to the
// survivor; the leads in retire are deleted as they move (see moveLeads).
func moveLinked(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, moved *MergeMoved, retire []uuid.UUID) error {
	var err error
	if moved.Leads, err = moveLeads(ctx, tx, actor, s, retire); err != nil {
		return err
	}
	err = moveListMembers(ctx, tx, actor, s, moved)
	if err != nil {
		return err
	}
	moved.Activities, err = tx.Q.MoveActivities(ctx, db.MoveActivitiesParams{WorkspaceID: actor.Workspace, Person: s.person, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return fmt.Errorf("move the activities: %w", err)
	}
	moved.Notes, err = tx.Q.MoveNotes(ctx, db.MoveNotesParams{WorkspaceID: actor.Workspace, Person: s.person, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return fmt.Errorf("move the notes: %w", err)
	}
	moved.Activities, moved.Notes = command.NonNil(moved.Activities), command.NonNil(moved.Notes)
	// The outreach drafts to the merged record are to the survivor, whatever their line (R-3.3.8).
	err = tx.Q.MoveOutreachDrafts(ctx, db.MoveOutreachDraftsParams{WorkspaceID: actor.Workspace, Person: s.person, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return fmt.Errorf("move the outreach drafts: %w", err)
	}
	scope := "organisation"
	if s.person {
		scope = "person"
	}
	return moveInsights(ctx, tx, actor.Workspace, scope, s.merge, s.survivor)
}

// moveInsights makes the agents' insights about the merged record (scope "person", "organisation" or
// "lead") about the survivor, as every other reference to it (R-3.3.8; assumed 2026-12-16, not
// confirmed; docs/assumptions/agents.md). Like a product signal, an insight is moved whatever its
// business lines: its scope is a reference to the record, and the merge changes nothing else of it.
func moveInsights(ctx context.Context, tx command.Tx, ws uuid.UUID, scope string, from, to uuid.UUID) error {
	if err := tx.Q.MoveInsightScopes(ctx, db.MoveInsightScopesParams{WorkspaceID: ws, ScopeType: scope, FromID: from, ToID: to}); err != nil {
		return fmt.Errorf("move the %s's insights: %w", scope, err)
	}
	return nil
}

// moveLeads gives the merged record's leads, deleted ones too, to the survivor; those in retire (a
// merged person's product leads folded into the survivor's) are deleted as well and not answered.
func moveLeads(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, retire []uuid.UUID) ([]uuid.UUID, error) {
	ids, err := tx.Q.MoveLeads(ctx, db.MoveLeadsParams{
		WorkspaceID: actor.Workspace, Person: s.person, FromID: s.merge, ToID: s.survivor, Retire: command.NonNil(retire),
	})
	if err != nil {
		return nil, fmt.Errorf("move the leads: %w", err)
	}
	out := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(retire, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// moveListMembers gives the merged record's places on prospect lists to the survivor, once per list:
// where both are on a list, the survivor's place stays, excluded (with the merged one's reason) when
// only the merged one's was, and the merged one's is removed (assumed 2026-12-16, not confirmed;
// docs/assumptions/inbound.md#a144).
func moveListMembers(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, moved *MergeMoved) error {
	ws := actor.Workspace
	if err := tx.Q.CombineListMembers(ctx, db.CombineListMembersParams{WorkspaceID: ws, Person: s.person, FromID: s.merge, ToID: s.survivor}); err != nil {
		return fmt.Errorf("combine the places on prospect lists: %w", err)
	}
	dropped, err := tx.Q.DropRepeatedListMembers(ctx, db.DropRepeatedListMembersParams{WorkspaceID: ws, Person: s.person, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return fmt.Errorf("drop the repeated places on prospect lists: %w", err)
	}
	kept, err := tx.Q.MoveListMembers(ctx, db.MoveListMembersParams{WorkspaceID: ws, Person: s.person, FromID: s.merge, ToID: s.survivor})
	if err != nil {
		return fmt.Errorf("move the places on prospect lists: %w", err)
	}
	moved.ListMembers, moved.CombinedListMembers = command.NonNil(kept), command.NonNil(dropped)
	return nil
}

// prepareMerge checks the lines a merge changes and rewrites the references to the merged record
// held by other records; it answers the reference keys of the subject's own entity type, for the
// survivor's and the merged record's own values.
func prepareMerge(ctx context.Context, tx command.Tx, actor *command.Actor, s subject, moved *MergeMoved) ([]string, error) {
	typ, own := customfield.TypePersonRef, customfield.EntityPerson
	if !s.person {
		typ, own = customfield.TypeOrgRef, customfield.EntityOrganisation
	}
	keys, err := readRefKeys(ctx, tx, actor, typ)
	if err != nil {
		return nil, err
	}
	holders, err := refHolders(ctx, tx, actor, s, keys)
	if err != nil {
		return nil, err
	}
	err = checkMergeLines(ctx, tx, actor, s, holders)
	if err != nil {
		return nil, err
	}
	if moved.References, err = rewriteRefs(ctx, tx, actor, s, keys, holders); err != nil {
		return nil, err
	}
	return keys[own], nil
}

// notFoundOr is notFound for a record that is not there, else err with what failed.
func notFoundOr(err error, notFound *command.Error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return notFound
	}
	return fmt.Errorf("%s: %w", what, err)
}

// checkMergedVersion refuses a merge when the merged record changed since the caller read it.
func checkMergedVersion(asked *int64, current int64) error {
	if asked != nil && *asked != current {
		return command.ErrConflict.WithDetail("the merged record was changed by someone else; read it again and retry")
	}
	return nil
}

// mergeOrder is the two ids in the order a merge locks them, so two merges of the same records never
// wait on each other in a cycle.
func mergeOrder(a, b uuid.UUID) [2]uuid.UUID {
	if a.String() < b.String() {
		return [2]uuid.UUID{a, b}
	}
	return [2]uuid.UUID{b, a}
}
