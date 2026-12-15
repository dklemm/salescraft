package activity

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// MaxTypeLabel is the longest label of an activity type, in characters.
const MaxTypeLabel = 100

var (
	keyPattern  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	iconPattern = regexp.MustCompile(`^([a-z][a-z0-9-]{0,49})?$`)
)

// ActivityType is an activity type: one of the five built in (builtIn, with only its key: the web app
// names it in the reader's language) or one of the workspace's own (docs/SPEC.md R-3.7.1).
type ActivityType struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	Key        string     `json:"key" doc:"What activities name their type by; stable"`
	BuiltIn    bool       `json:"builtIn" doc:"true: call, meeting, email, task or deadline, which every workspace has"`
	ID         *uuid.UUID `json:"id,omitempty" doc:"The workspace's own types only"`
	Label      string     `json:"label,omitempty" doc:"The workspace's own types only"`
	Icon       string     `json:"icon,omitempty" doc:"The name of the icon the web app shows; absent: its default"`
	Version    int64      `json:"version,omitempty"`
	CreatedAt  *time.Time `json:"createdAt,omitempty"`
	ArchivedAt *time.Time `json:"archivedAt,omitempty" doc:"When it was archived; absent while it is in use"`
}

func typeFrom(t *db.ActivityType) ActivityType {
	id, created := t.ID, t.CreatedAt
	return ActivityType{
		Key: t.Key, ID: &id, Label: t.Label, Icon: t.Icon, Version: t.Version, CreatedAt: &created, ArchivedAt: t.ArchivedAt,
	}
}

func typeRefs(t *db.ActivityType) []command.EntityRef {
	return []command.EntityRef{{Type: "activity_type", ID: t.ID}}
}

// CreateActivityTypeInput is the input of activity_type.create.
type CreateActivityTypeInput struct {
	Key   string `json:"key" pattern:"^[a-z][a-z0-9_]{0,62}$" doc:"Lower-case letters, digits and _; unique in the workspace and none of the built-in keys; never changes"`
	Label string `json:"label" minLength:"1" maxLength:"100" doc:"Unique among the types in use, whatever its case; surrounding spaces are dropped"`
	Icon  string `json:"icon,omitempty" pattern:"^([a-z][a-z0-9-]{0,49})?$" doc:"The name of an icon of the web app; absent: its default"`
}

// Validate refuses a key, label or icon that is not one.
func (in CreateActivityTypeInput) Validate() error {
	if !keyPattern.MatchString(in.Key) {
		return command.Invalid(command.CodeInvalidInput, "key: lower-case letters, digits and _, starting with a letter, at most 63")
	}
	if isBuiltIn(in.Key) {
		return ErrActivityTypeKeyTaken.WithDetail("the key " + in.Key + " is a built-in type's")
	}
	return checkTypeFields(&in.Label, &in.Icon)
}

func checkTypeFields(label, icon *string) error {
	if label != nil {
		if err := command.CheckLine("the label", *label, MaxTypeLabel); err != nil {
			return fmt.Errorf("check the label: %w", err)
		}
	}
	if icon != nil && !iconPattern.MatchString(*icon) {
		return command.Invalid(command.CodeInvalidInput, "icon: lower-case letters, digits and -, starting with a letter, at most 50")
	}
	return nil
}

// CreateActivityType adds an activity type of the workspace's own (docs/SPEC.md R-3.7.1).
var CreateActivityType = command.Define(command.Info{
	Name: "activity_type.create", Permission: command.PermSettings,
	Summary: "Add an activity type",
}, createActivityType)

func createActivityType(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateActivityTypeInput) (ActivityType, []command.EntityRef, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return ActivityType{}, nil, fmt.Errorf("activity type id: %w", err)
	}
	t, err := tx.Q.CreateActivityType(ctx, db.CreateActivityTypeParams{
		WorkspaceID: actor.Workspace, ID: id, Key: in.Key, Label: trimmed(in.Label), Icon: in.Icon,
	})
	switch {
	case store.UniqueViolation(err, "activity_types_key"):
		return ActivityType{}, nil, ErrActivityTypeKeyTaken
	case store.UniqueViolation(err, "activity_types_label"):
		return ActivityType{}, nil, ErrActivityTypeLabelTaken
	case err != nil:
		return ActivityType{}, nil, fmt.Errorf("create the activity type: %w", err)
	}
	return typeFrom(&t), typeRefs(&t), nil
}

// UpdateActivityTypeInput is the input of activity_type.update: the fields given change.
type UpdateActivityTypeInput struct {
	ActivityTypeID uuid.UUID `json:"activityTypeId"`
	Label          *string   `json:"label,omitempty" minLength:"1" maxLength:"100" doc:"Unique among the types in use, whatever its case; surrounding spaces are dropped"`
	Icon           *string   `json:"icon,omitempty" pattern:"^([a-z][a-z0-9-]{0,49})?$" doc:"\"\": the web app's default"`
}

// Validate refuses a label or icon that is not one.
func (in UpdateActivityTypeInput) Validate() error { return checkTypeFields(in.Label, in.Icon) }

// UpdatedActivityType is the answer of activity_type.update and activity_type.archive.
type UpdatedActivityType struct {
	ActivityType
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateActivityType relabels an activity type or changes its icon (If-Match: the type's version).
var UpdateActivityType = command.Define(command.Info{
	Name: "activity_type.update", Permission: command.PermSettings,
	Summary: "Change an activity type's label or icon",
}, updateActivityType)

func updateActivityType(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateActivityTypeInput) (UpdatedActivityType, []command.EntityRef, error) {
	t, err := lockType(ctx, tx, actor, in.ActivityTypeID)
	if err != nil {
		return UpdatedActivityType{}, nil, err
	}
	if t.ArchivedAt != nil {
		return UpdatedActivityType{}, nil, ErrActivityTypeArchived
	}
	label, icon := t.Label, t.Icon
	if in.Label != nil {
		label = trimmed(*in.Label)
	}
	if in.Icon != nil {
		icon = *in.Icon
	}
	changes := command.AddChange([]command.Change{}, "label", t.Label, label)
	changes = command.AddChange(changes, "icon", t.Icon, icon)
	if len(changes) > 0 {
		t, err = tx.Q.UpdateActivityType(ctx, db.UpdateActivityTypeParams{WorkspaceID: actor.Workspace, ID: t.ID, Label: label, Icon: icon})
		if store.UniqueViolation(err, "activity_types_label") {
			return UpdatedActivityType{}, nil, ErrActivityTypeLabelTaken
		}
		if err != nil {
			return UpdatedActivityType{}, nil, fmt.Errorf("update the activity type: %w", err)
		}
	}
	return UpdatedActivityType{ActivityType: typeFrom(&t), Changes: changes}, typeRefs(&t), nil
}

// ActivityTypeTarget names the activity type a command changes.
type ActivityTypeTarget struct { //nolint:revive // stutters on purpose: the OpenAPI schema takes the type's name, which must say what it is and not clash with another package's
	ActivityTypeID uuid.UUID `json:"activityTypeId"`
}

// ArchiveActivityType stops offering an activity type; the activities of the type keep it. Archiving
// an archived type changes nothing.
var ArchiveActivityType = command.Define(command.Info{
	Name: "activity_type.archive", Permission: command.PermSettings,
	Summary: "Archive an activity type",
}, archiveActivityType)

func archiveActivityType(ctx context.Context, tx command.Tx, actor *command.Actor, in ActivityTypeTarget) (UpdatedActivityType, []command.EntityRef, error) {
	t, err := lockType(ctx, tx, actor, in.ActivityTypeID)
	if err != nil {
		return UpdatedActivityType{}, nil, err
	}
	changes := []command.Change{}
	if t.ArchivedAt == nil {
		if t, err = tx.Q.ArchiveActivityType(ctx, db.ArchiveActivityTypeParams{WorkspaceID: actor.Workspace, ID: t.ID}); err != nil {
			return UpdatedActivityType{}, nil, fmt.Errorf("archive the activity type: %w", err)
		}
		changes = append(changes, command.Change{Field: "archivedAt", From: nil, To: t.ArchivedAt})
	}
	return UpdatedActivityType{ActivityType: typeFrom(&t), Changes: changes}, typeRefs(&t), nil
}

// lockType locks an activity type of the workspace, at the version the caller read.
func lockType(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID) (db.ActivityType, error) {
	t, err := tx.Q.LockActivityType(ctx, db.LockActivityTypeParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.ActivityType{}, ErrActivityTypeNotFound
	}
	if err != nil {
		return db.ActivityType{}, fmt.Errorf("read the activity type: %w", err)
	}
	if err := tx.CheckExpectedVersion(t.Version); err != nil {
		return db.ActivityType{}, fmt.Errorf("activity type %s: %w", id, err)
	}
	return t, nil
}

// VersionOf is NoVersion: a new type has no version to check.
func (CreateActivityTypeInput) VersionOf() string { return command.NoVersion }
