package prospect

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreateListInput is the input of prospect_list.create.
type CreateListInput struct {
	BusinessLineID uuid.UUID       `json:"businessLineId" doc:"A business line you may work in, not archived"`
	Name           string          `json:"name" minLength:"1" maxLength:"100" doc:"Unique among the line's lists (archived ones included), whatever its case; surrounding spaces are dropped"`
	Description    string          `json:"description,omitempty" maxLength:"2000"`
	Channel        command.Channel `json:"channel" enum:"email,phone,linkedin,sms" doc:"The channel the list is worked on"`
	OwnerID        *uuid.UUID      `json:"ownerId,omitempty" doc:"A member (a user id) with access to the line; absent: you, if you are one"`
}

// BusinessLines is the line the list is created in.
func (in CreateListInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLineID} }

// VersionOf is NoVersion: a new list has no version to check.
func (CreateListInput) VersionOf() string { return command.NoVersion }

// Validate refuses a name, description or channel out of its rules.
func (in CreateListInput) Validate() error {
	if err := command.CheckLine("the name", in.Name, MaxName); err != nil {
		return fmt.Errorf("check the name: %w", err)
	}
	if err := command.CheckText("the description", in.Description, MaxDescription); err != nil {
		return fmt.Errorf("check the description: %w", err)
	}
	return checkChannel(in.Channel)
}

// CreateList adds a prospect list to a business line (docs/SPEC.md R-3.11.1).
var CreateList = command.Define(command.Info{
	Name: "prospect_list.create", Permission: command.PermData,
	Summary:     "Create a prospect list",
	Description: "A named list of people and organisations of one business line, worked on one channel (email, phone, linkedin, sms).",
}, createList)

func createList(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateListInput) (ProspectList, []command.EntityRef, error) {
	if _, err := contact.ShareLine(ctx, tx, actor, in.BusinessLineID, pipeline.ErrBusinessLineNotFound); err != nil {
		return ProspectList{}, nil, err //nolint:wrapcheck // the line's refusal, as it is
	}
	line := in.BusinessLineID
	owner, err := contact.OwnerOf(ctx, tx, actor, in.OwnerID, &line, true)
	if err != nil {
		return ProspectList{}, nil, err //nolint:wrapcheck // a refusal the caller answers as it is
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ProspectList{}, nil, fmt.Errorf("prospect list id: %w", err)
	}
	kind, by := contact.Creator(actor)
	l, err := tx.Q.CreateProspectList(ctx, db.CreateProspectListParams{
		WorkspaceID: actor.Workspace, ID: id, BusinessLineID: line, Name: strings.TrimSpace(in.Name), Description: in.Description,
		Channel: string(in.Channel), OwnerID: owner, CreatedByKind: kind, CreatedByID: by,
	})
	switch {
	case store.UniqueViolation(err, "prospect_lists_name"):
		return ProspectList{}, nil, ErrNameTaken
	case store.ForeignKeyViolation(err, ""):
		return ProspectList{}, nil, contact.ErrOwnerNotMember // the owner left the workspace meanwhile
	case err != nil:
		return ProspectList{}, nil, fmt.Errorf("create the prospect list: %w", err)
	}
	return listFrom(&l), []command.EntityRef{listRef(&l)}, nil
}

// UpdateListInput is the input of prospect_list.update: the fields given change.
type UpdateListInput struct {
	ListID      uuid.UUID        `json:"listId"`
	Name        *string          `json:"name,omitempty" minLength:"1" maxLength:"100" doc:"Unique among the line's lists, whatever its case; surrounding spaces are dropped"`
	Description *string          `json:"description,omitempty" maxLength:"2000"`
	Channel     *command.Channel `json:"channel,omitempty" enum:"email,phone,linkedin,sms"`
	OwnerID     *uuid.UUID       `json:"ownerId,omitempty" doc:"A member (a user id) with access to the line; the nil id 00000000-0000-0000-0000-000000000000 removes the owner"`
}

// Validate refuses a name, description or channel out of its rules.
func (in UpdateListInput) Validate() error {
	if in.Name != nil {
		if err := command.CheckLine("the name", *in.Name, MaxName); err != nil {
			return fmt.Errorf("check the name: %w", err)
		}
	}
	if in.Description != nil {
		if err := command.CheckText("the description", *in.Description, MaxDescription); err != nil {
			return fmt.Errorf("check the description: %w", err)
		}
	}
	if in.Channel != nil {
		return checkChannel(*in.Channel)
	}
	return nil
}

// UpdatedProspectList is the answer of the commands that change a list: the list and what changed.
type UpdatedProspectList struct {
	ProspectList
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateList changes a list's name, description, channel or owner (If-Match: the list's version;
// docs/SPEC.md R-3.11.1).
var UpdateList = command.Define(command.Info{
	Name: "prospect_list.update", Permission: command.PermData,
	Summary: "Change a prospect list's name, description, channel or owner",
}, updateList)

func updateList(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateListInput) (UpdatedProspectList, []command.EntityRef, error) {
	l, err := lockList(ctx, tx, actor, in.ListID, true)
	if err != nil {
		return UpdatedProspectList{}, nil, err
	}
	next := db.UpdateProspectListParams{
		WorkspaceID: actor.Workspace, ID: l.ID, Name: l.Name, Description: l.Description, Channel: l.Channel, OwnerID: l.OwnerID,
	}
	changes := []command.Change{}
	if in.Name != nil {
		next.Name = strings.TrimSpace(*in.Name)
		changes = command.AddChange(changes, "name", l.Name, next.Name)
	}
	if in.Description != nil {
		next.Description = *in.Description
		changes = command.AddChange(changes, "description", l.Description, next.Description)
	}
	if in.Channel != nil {
		next.Channel = string(*in.Channel)
		changes = command.AddChange(changes, "channel", l.Channel, next.Channel)
	}
	if in.OwnerID != nil {
		line := l.BusinessLineID
		if next.OwnerID, err = contact.OwnerOf(ctx, tx, actor, in.OwnerID, &line, false); err != nil {
			return UpdatedProspectList{}, nil, err //nolint:wrapcheck // a refusal the caller answers as it is
		}
		changes = command.AddIDChange(changes, "ownerId", l.OwnerID, next.OwnerID)
	}
	if len(changes) > 0 {
		l, err = tx.Q.UpdateProspectList(ctx, next)
		switch {
		case store.UniqueViolation(err, "prospect_lists_name"):
			return UpdatedProspectList{}, nil, ErrNameTaken
		case store.ForeignKeyViolation(err, ""):
			return UpdatedProspectList{}, nil, contact.ErrOwnerNotMember
		case err != nil:
			return UpdatedProspectList{}, nil, fmt.Errorf("update the prospect list: %w", err)
		}
	}
	return UpdatedProspectList{ProspectList: listFrom(&l), Changes: changes}, []command.EntityRef{listRef(&l)}, nil
}

// ProspectListTarget names the list a command changes.
type ProspectListTarget struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	ListID uuid.UUID `json:"listId"`
}

// ArchiveList stops working a list (If-Match): it keeps its members, takes no new ones and changes no
// more until unarchived. Archiving an archived list changes nothing.
var ArchiveList = command.Define(command.Info{
	Name: "prospect_list.archive", Permission: command.PermData,
	Summary: "Archive a prospect list",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in ProspectListTarget) (UpdatedProspectList, []command.EntityRef, error) {
	return setArchived(ctx, tx, actor, in.ListID, true)
})

// UnarchiveList brings an archived list back (If-Match); a list in use is left as it is.
var UnarchiveList = command.Define(command.Info{
	Name: "prospect_list.unarchive", Permission: command.PermData,
	Summary: "Unarchive a prospect list",
}, func(ctx context.Context, tx command.Tx, actor *command.Actor, in ProspectListTarget) (UpdatedProspectList, []command.EntityRef, error) {
	return setArchived(ctx, tx, actor, in.ListID, false)
})

func setArchived(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, archived bool) (UpdatedProspectList, []command.EntityRef, error) {
	l, err := lockList(ctx, tx, actor, id, false)
	if err != nil {
		return UpdatedProspectList{}, nil, err
	}
	changes := []command.Change{}
	if (l.ArchivedAt != nil) != archived {
		before := l.ArchivedAt
		if l, err = tx.Q.SetProspectListArchived(ctx, db.SetProspectListArchivedParams{WorkspaceID: actor.Workspace, ID: l.ID, Archived: archived}); err != nil {
			return UpdatedProspectList{}, nil, fmt.Errorf("archive or unarchive the prospect list: %w", err)
		}
		changes = append(changes, command.Change{Field: "archivedAt", From: timeOrNil(before), To: timeOrNil(l.ArchivedAt)})
	}
	return UpdatedProspectList{ProspectList: listFrom(&l), Changes: changes}, []command.EntityRef{listRef(&l)}, nil
}

// lockList locks a list the actor may see (prospect_list_not_found otherwise, R-2.6), of a line not
// archived (which stays so until the transaction ends), at the version the caller read; an archived
// list is prospect_list_archived unless live is false.
func lockList(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, live bool) (db.ProspectList, error) {
	g, err := tx.Q.GetProspectList(ctx, db.GetProspectListParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case errors.Is(err, pgx.ErrNoRows) || (err == nil && !actor.CanAccessLine(g.BusinessLineID)):
		return db.ProspectList{}, ErrListNotFound
	case err != nil:
		return db.ProspectList{}, fmt.Errorf("read the prospect list: %w", err)
	}
	if _, err = contact.ShareLine(ctx, tx, actor, g.BusinessLineID, ErrListNotFound); err != nil {
		return db.ProspectList{}, fmt.Errorf("prospect list %s: %w", id, err)
	}
	l, err := tx.Q.LockProspectList(ctx, db.LockProspectListParams{WorkspaceID: actor.Workspace, ID: id})
	switch {
	case err != nil:
		return db.ProspectList{}, fmt.Errorf("lock the prospect list: %w", err)
	case live && l.ArchivedAt != nil:
		return db.ProspectList{}, ErrListArchived
	}
	if err = tx.CheckExpectedVersion(l.Version); err != nil {
		return db.ProspectList{}, fmt.Errorf("prospect list %s: %w", id, err)
	}
	return l, nil
}
