package prospect

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// AddMembersInput is the input of prospect_list.add_members. It names the list's business line and
// channel as the caller read them, so the outreach rules can decide on whom it reaches, on which
// channel, before the list is read (docs/SPEC.md §3.14).
type AddMembersInput struct {
	ListID          uuid.UUID                 `json:"listId"`
	BusinessLineID  uuid.UUID                 `json:"businessLineId" doc:"The list's business line (422 prospect_list_other_line if it is another)"`
	Channel         command.Channel           `json:"channel" enum:"email,phone,linkedin,sms" doc:"The list's channel, which its members are reached on (409 prospect_list_channel_mismatch if the list has another)"`
	PersonIDs       []uuid.UUID               `json:"personIds,omitempty" maxItems:"500" doc:"People who are not deleted: 1 to 500 people and organisations together, none named twice"`
	OrganisationIDs []uuid.UUID               `json:"organisationIds,omitempty" maxItems:"500" doc:"Organisations that are not deleted: 1 to 500 people and organisations together, none named twice"`
	Override        *command.OutreachOverride `json:"outreachOverride,omitempty" doc:"People only: your written reason to add them although the outreach rules deny it, recorded in the event. An agent's override lifts nothing: agents are always refused what the outreach rules deny (docs/SPEC.md §3.14)"`
}

// BusinessLines is the list's line.
func (in AddMembersInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLineID} } //nolint:gocritic // hugeParam: the command layer finds this method on the input value

// VersionOf is NoVersion: adding members checks no version.
func (AddMembersInput) VersionOf() string { return command.NoVersion }

// OutreachTargets are each person and organisation added, on the list's channel, for its line.
//
//nolint:gocritic // hugeParam: the command layer finds this method on the input value
func (in AddMembersInput) OutreachTargets() []command.OutreachTarget {
	out := make([]command.OutreachTarget, 0, len(in.PersonIDs)+len(in.OrganisationIDs))
	for _, id := range in.PersonIDs {
		out = append(out, command.OutreachTarget{BusinessLine: in.BusinessLineID, Person: &id, Channel: in.Channel})
	}
	for _, id := range in.OrganisationIDs {
		out = append(out, command.OutreachTarget{BusinessLine: in.BusinessLineID, Organisation: &id, Channel: in.Channel})
	}
	return out
}

// OutreachOverride is the person's override, if they gave one.
//
//nolint:gocritic // hugeParam: the command layer finds this method on the input value
func (in AddMembersInput) OutreachOverride() *command.OutreachOverride { return in.Override }

// Validate refuses no one or more than MaxBatch to add, an id named twice or the nil id, and a
// channel that is none.
//
//nolint:gocritic // hugeParam: the command layer finds this method on the input value
func (in AddMembersInput) Validate() error {
	if err := checkChannel(in.Channel); err != nil {
		return err
	}
	if in.BusinessLineID == uuid.Nil {
		return command.Invalid(command.CodeInvalidInput, "businessLineId: the list's business line")
	}
	n := len(in.PersonIDs) + len(in.OrganisationIDs)
	if n == 0 || n > MaxBatch {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("personIds and organisationIds: 1 to %d together", MaxBatch))
	}
	return checkIDs(map[string][]uuid.UUID{"personIds": in.PersonIDs, "organisationIds": in.OrganisationIDs})
}

// checkIDs refuses a list of ids that names one twice or holds the nil id.
func checkIDs(lists map[string][]uuid.UUID) error {
	for what, ids := range lists {
		if slices.Contains(ids, uuid.Nil) {
			return command.Invalid(command.CodeInvalidInput, what+" holds the nil id")
		}
		if err := command.CheckIDList(what, ids); err != nil {
			return fmt.Errorf("check %s: %w", what, err)
		}
	}
	return nil
}

// AddedProspectListMembers is the answer of prospect_list.add_members.
type AddedProspectListMembers struct {
	Added          []ProspectListMember `json:"added" nullable:"false" doc:"The members added, to be contacted"`
	AlreadyMembers int                  `json:"alreadyMembers" doc:"How many of those named were on the list already (left as they are)"`
}

// AddMembers adds people and organisations to a list, to be contacted; those on it already stay as
// they are (docs/SPEC.md R-3.11.2). An outreach command: it reaches each of them on the list's channel.
var AddMembers = command.Define(command.Info{
	Name: "prospect_list.add_members", Permission: command.PermData,
	Summary:     "Add people and organisations to a prospect list",
	Description: "Up to 500 at once, each to be contacted on the list's channel. Those on the list already are left as they are. An outreach command (docs/SPEC.md §3.14).",
}, addMembers)

func addMembers(ctx context.Context, tx command.Tx, actor *command.Actor, in AddMembersInput) (AddedProspectListMembers, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	l, err := lockList(ctx, tx, actor, in.ListID, true)
	if err != nil {
		return AddedProspectListMembers{}, nil, err
	}
	if l.BusinessLineID != in.BusinessLineID {
		return AddedProspectListMembers{}, nil, ErrOtherLine
	}
	if l.Channel != string(in.Channel) {
		return AddedProspectListMembers{}, nil, ErrChannelChanged.WithDetail("the prospect list is worked on " + l.Channel + ", not " + string(in.Channel))
	}
	if perr := livePeople(ctx, tx, actor, in.PersonIDs); perr != nil {
		return AddedProspectListMembers{}, nil, perr
	}
	if oerr := liveOrganisations(ctx, tx, actor, in.OrganisationIDs); oerr != nil {
		return AddedProspectListMembers{}, nil, oerr
	}
	kind, by := contact.Creator(actor)
	var added []db.ProspectListMember
	if len(in.PersonIDs) > 0 {
		rows, ierr := tx.Q.InsertProspectListPeople(ctx, db.InsertProspectListPeopleParams{
			WorkspaceID: actor.Workspace, ListID: l.ID, Ids: newIDs(len(in.PersonIDs)), PersonIds: in.PersonIDs, AddedByKind: kind, AddedByID: by,
		})
		if ierr != nil {
			return AddedProspectListMembers{}, nil, fmt.Errorf("add the people: %w", ierr)
		}
		added = append(added, rows...)
	}
	if len(in.OrganisationIDs) > 0 {
		rows, ierr := tx.Q.InsertProspectListOrganisations(ctx, db.InsertProspectListOrganisationsParams{
			WorkspaceID: actor.Workspace, ListID: l.ID, Ids: newIDs(len(in.OrganisationIDs)), OrganisationIds: in.OrganisationIDs,
			AddedByKind: kind, AddedByID: by,
		})
		if ierr != nil {
			return AddedProspectListMembers{}, nil, fmt.Errorf("add the organisations: %w", ierr)
		}
		added = append(added, rows...)
	}
	out := AddedProspectListMembers{Added: membersFrom(added), AlreadyMembers: len(in.PersonIDs) + len(in.OrganisationIDs) - len(added)}
	return out, append([]command.EntityRef{listRef(&l)}, memberRefs(added)...), nil
}

// newIDs are n new UUIDv7 ids.
func newIDs(n int) []uuid.UUID {
	out := make([]uuid.UUID, n)
	for i := range out {
		out[i] = uuid.Must(uuid.NewV7())
	}
	return out
}

// livePeople share-locks the people, refusing the first that does not exist (person_not_found) or is
// deleted (person_deleted).
func livePeople(ctx context.Context, tx command.Tx, actor *command.Actor, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Q.SharePeopleByID(ctx, db.SharePeopleByIDParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return fmt.Errorf("read the people: %w", err)
	}
	deleted := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		deleted[r.ID] = r.DeletedAt != nil
	}
	return firstNotLive(ids, deleted, "person", contact.ErrPersonNotFound, contact.ErrPersonDeleted)
}

// liveOrganisations is livePeople for organisations.
func liveOrganisations(ctx context.Context, tx command.Tx, actor *command.Actor, ids []uuid.UUID) error {
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Q.ShareOrganisationsByID(ctx, db.ShareOrganisationsByIDParams{WorkspaceID: actor.Workspace, Ids: ids})
	if err != nil {
		return fmt.Errorf("read the organisations: %w", err)
	}
	deleted := make(map[uuid.UUID]bool, len(rows))
	for _, r := range rows {
		deleted[r.ID] = r.DeletedAt != nil
	}
	return firstNotLive(ids, deleted, "organisation", contact.ErrOrganisationNotFound, contact.ErrOrganisationDeleted)
}

// firstNotLive refuses the first of ids that deleted does not hold (notFound) or holds as deleted.
func firstNotLive(ids []uuid.UUID, deleted map[uuid.UUID]bool, what string, notFound, isDeleted *command.Error) error {
	for _, id := range ids {
		d, found := deleted[id]
		switch {
		case !found:
			return notFound.WithDetail("no " + what + " " + id.String() + " in this workspace")
		case d:
			return isDeleted.WithDetail("the " + what + " " + id.String() + " is deleted")
		}
	}
	return nil
}

// ProspectListMemberIDsInput names members of a list.
type ProspectListMemberIDsInput struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	ListID    uuid.UUID   `json:"listId"`
	MemberIDs []uuid.UUID `json:"memberIds" minItems:"1" maxItems:"500" nullable:"false" doc:"Members of the list (their ids, not the people's)"`
}

// VersionOf is NoVersion: changing members checks no version.
func (ProspectListMemberIDsInput) VersionOf() string { return command.NoVersion }

// Validate refuses no members or more than MaxBatch, and an id named twice.
func (in ProspectListMemberIDsInput) Validate() error {
	if len(in.MemberIDs) == 0 || len(in.MemberIDs) > MaxBatch {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("memberIds: 1 to %d", MaxBatch))
	}
	return checkIDs(map[string][]uuid.UUID{"memberIds": in.MemberIDs})
}

// RemovedProspectListMembers is the answer of prospect_list.remove_members: the members removed, as they were.
type RemovedProspectListMembers struct {
	Removed []ProspectListMember `json:"removed" nullable:"false"`
}

// RemoveMembers takes members off a list (docs/SPEC.md R-3.11.3); the event keeps who they were.
var RemoveMembers = command.Define(command.Info{
	Name: "prospect_list.remove_members", Permission: command.PermData,
	Summary:     "Remove members from a prospect list",
	Description: "Up to 500 at once. Every member named must be on the list (404 prospect_list_member_not_found otherwise).",
}, removeMembers)

func removeMembers(ctx context.Context, tx command.Tx, actor *command.Actor, in ProspectListMemberIDsInput) (RemovedProspectListMembers, []command.EntityRef, error) {
	l, rows, err := lockMembers(ctx, tx, actor, in)
	if err != nil {
		return RemovedProspectListMembers{}, nil, err
	}
	if err = tx.Q.DeleteProspectListMembers(ctx, db.DeleteProspectListMembersParams{WorkspaceID: actor.Workspace, ListID: l.ID, Ids: in.MemberIDs}); err != nil {
		return RemovedProspectListMembers{}, nil, fmt.Errorf("remove the members: %w", err)
	}
	return RemovedProspectListMembers{Removed: membersFrom(rows)}, append([]command.EntityRef{listRef(&l)}, memberRefs(rows)...), nil
}

// lockMembers locks a list in use and the members named, refusing a member that is not on it.
func lockMembers(ctx context.Context, tx command.Tx, actor *command.Actor, in ProspectListMemberIDsInput) (db.ProspectList, []db.ProspectListMember, error) {
	l, err := lockList(ctx, tx, actor, in.ListID, true)
	if err != nil {
		return db.ProspectList{}, nil, err
	}
	rows, err := tx.Q.LockProspectListMembers(ctx, db.LockProspectListMembersParams{WorkspaceID: actor.Workspace, ListID: l.ID, Ids: in.MemberIDs})
	if err != nil {
		return db.ProspectList{}, nil, fmt.Errorf("lock the members: %w", err)
	}
	if len(rows) != len(in.MemberIDs) {
		for _, id := range in.MemberIDs {
			if !slices.ContainsFunc(rows, func(m db.ProspectListMember) bool { return m.ID == id }) {
				return db.ProspectList{}, nil, ErrMemberNotFound.WithDetail("no member " + id.String() + " on the prospect list")
			}
		}
	}
	return l, rows, nil
}

// SetMemberStatusInput is the input of prospect_list.set_member_status.
type SetMemberStatusInput struct {
	ProspectListMemberIDsInput
	Status         Status `json:"status" enum:"to_contact,contacted,replied,converted,excluded"`
	ExcludedReason string `json:"excludedReason,omitempty" maxLength:"500" doc:"Why they are excluded: required with excluded, refused with any other status"`
}

// Validate refuses the members as ProspectListMemberIDsInput does, a status that is none, and a reason missing for
// excluded or given for another status.
func (in SetMemberStatusInput) Validate() error {
	if err := in.ProspectListMemberIDsInput.Validate(); err != nil {
		return err
	}
	if !in.Status.Valid() {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("status: one of %v", Statuses))
	}
	switch {
	case in.Status == StatusExcluded && strings.TrimSpace(in.ExcludedReason) == "":
		return ErrReasonRequired
	case in.Status != StatusExcluded && in.ExcludedReason != "":
		return ErrReasonUnwanted
	case in.Status == StatusExcluded:
		if err := command.CheckLine("the reason", in.ExcludedReason, MaxExcludedReason); err != nil {
			return fmt.Errorf("check the reason: %w", err)
		}
	}
	return nil
}

// ProspectListMemberStatusChanged is the answer of prospect_list.set_member_status: the members whose status (or
// reason) changed; those that had it already are left as they are.
type ProspectListMemberStatusChanged struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	Changed   []ProspectListMember `json:"changed" nullable:"false"`
	Unchanged int                  `json:"unchanged" doc:"How many of those named had this status (and reason) already"`
}

// SetMemberStatus sets the status of members of a list (docs/SPEC.md R-3.11.3): any status from any,
// by hand; excluded with a reason.
var SetMemberStatus = command.Define(command.Info{
	Name: "prospect_list.set_member_status", Permission: command.PermData,
	Summary:     "Set the status of members of a prospect list",
	Description: "Up to 500 at once: to_contact, contacted, replied, converted, or excluded with a reason.",
}, setMemberStatus)

func setMemberStatus(ctx context.Context, tx command.Tx, actor *command.Actor, in SetMemberStatusInput) (ProspectListMemberStatusChanged, []command.EntityRef, error) {
	l, _, err := lockMembers(ctx, tx, actor, in.ProspectListMemberIDsInput)
	if err != nil {
		return ProspectListMemberStatusChanged{}, nil, err
	}
	var reason *string
	if in.Status == StatusExcluded {
		r := strings.TrimSpace(in.ExcludedReason)
		reason = &r
	}
	rows, err := tx.Q.SetProspectListMemberStatus(ctx, db.SetProspectListMemberStatusParams{
		WorkspaceID: actor.Workspace, ListID: l.ID, Ids: in.MemberIDs, Status: string(in.Status), ExcludedReason: reason,
	})
	if err != nil {
		return ProspectListMemberStatusChanged{}, nil, fmt.Errorf("set the members' status: %w", err)
	}
	out := ProspectListMemberStatusChanged{Changed: membersFrom(rows), Unchanged: len(in.MemberIDs) - len(rows)}
	return out, append([]command.EntityRef{listRef(&l)}, memberRefs(rows)...), nil
}

func timeOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return *t
}
