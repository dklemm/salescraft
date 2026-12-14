package customfield

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// CreateCustomFieldInput is the input of custom_field.create.
type CreateCustomFieldInput struct {
	EntityType     EntityType `json:"entityType" enum:"person,organisation,relationship,deal,lead"`
	BusinessLineID *uuid.UUID `json:"businessLineId,omitempty" doc:"Only for records of this business line (relationships, deals and leads only); absent: the whole workspace"`
	Key            string     `json:"key" pattern:"^[a-z][a-z0-9_]{0,62}$" doc:"Stable: names the value in every record and in the API; never changes, and is never taken again within the entity type"`
	Label          string     `json:"label" minLength:"1" maxLength:"100" doc:"Unique among the fields in use of the entity type and scope, whatever its case; surrounding spaces are dropped."`
	Type           Type       `json:"type" enum:"text,long_text,number,money,date,boolean,single_select,multi_select,url,person_ref,org_ref" doc:"Never changes"`
	Options        []Option   `json:"options,omitempty" maxItems:"500" doc:"The choices of a select field, in order: at least one, none archived. Other types take none."`
	Required       bool       `json:"required,omitempty" doc:"true: a record is created only with a value, and its value cannot be cleared"`
}

// BusinessLines is the line the field is for, if it is for one.
func (in CreateCustomFieldInput) BusinessLines() []uuid.UUID { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	if in.BusinessLineID == nil {
		return nil
	}
	return []uuid.UUID{*in.BusinessLineID}
}

// Validate refuses a field the schema admits but the rules do not: a line for people or
// organisations, a malformed key, a blank label, options that do not suit the type.
func (in CreateCustomFieldInput) Validate() error { //nolint:gocritic // hugeParam: the command layer finds this method on the input value
	switch {
	case !in.EntityType.Valid():
		return command.Invalid(command.CodeInvalidInput, "entityType is not an entity type with custom fields")
	case !in.Type.Valid():
		return command.Invalid(command.CodeInvalidInput, "type is not a custom field type")
	case in.BusinessLineID != nil && !in.EntityType.LineRecords():
		return command.Invalid(command.CodeInvalidInput, "fields of people and organisations are for the whole workspace: send no businessLineId")
	case !ValidKey(in.Key):
		return command.Invalid(command.CodeInvalidInput, "the key is lower snake case: a letter, then letters, digits and _, at most 63 characters")
	}
	if err := checkLabel("the label", in.Label); err != nil {
		return err
	}
	if !in.Type.Select() {
		if len(in.Options) > 0 {
			return command.Invalid(command.CodeInvalidInput, "only select fields take options")
		}
		return nil
	}
	if slices.ContainsFunc(in.Options, func(o Option) bool { return o.Archived }) {
		return command.Invalid(command.CodeInvalidInput, "a new field's options are all in use: send none archived")
	}
	return checkOptions(in.Options)
}

// CreateCustomField adds a field to an entity type, for the whole workspace or one business line that
// is not archived, after the scope's other fields.
var CreateCustomField = command.Define(command.Info{
	Name: "custom_field.create", Permission: command.PermSettings,
	Summary: "Create a custom field",
}, createCustomField)

func createCustomField(ctx context.Context, tx command.Tx, actor *command.Actor, in CreateCustomFieldInput) (CustomField, []command.EntityRef, error) { //nolint:gocritic // hugeParam: command.Handler takes the input by value
	if in.BusinessLineID != nil {
		if _, err := pipeline.LockLine(ctx, tx, actor, *in.BusinessLineID); err != nil {
			return CustomField{}, nil, fmt.Errorf("business line %s: %w", *in.BusinessLineID, err)
		}
	}
	if err := tx.Q.LockCustomFields(ctx, db.LockCustomFieldsParams{WorkspaceID: actor.Workspace, EntityType: string(in.EntityType)}); err != nil {
		return CustomField{}, nil, fmt.Errorf("lock the custom fields: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return CustomField{}, nil, fmt.Errorf("custom field id: %w", err)
	}
	r, err := tx.Q.CreateCustomField(ctx, db.CreateCustomFieldParams{
		WorkspaceID: actor.Workspace, ID: id, EntityType: string(in.EntityType), BusinessLineID: in.BusinessLineID,
		Key: in.Key, Label: strings.TrimSpace(in.Label), Type: string(in.Type), Options: encodeOptions(in.Options), Required: in.Required,
	})
	switch {
	case store.UniqueViolation(err, "custom_field_defs_key"):
		return CustomField{}, nil, ErrCustomFieldKeyTaken
	case store.UniqueViolation(err, "custom_field_defs_label"):
		return CustomField{}, nil, ErrCustomFieldLabelTaken
	case err != nil:
		return CustomField{}, nil, fmt.Errorf("create the custom field: %w", err)
	}
	f, err := fieldFrom(&r)
	if err != nil {
		return CustomField{}, nil, err
	}
	return f, []command.EntityRef{ref(&f)}, nil
}

// UpdateCustomFieldInput is the input of custom_field.update: the fields given change; the key and
// type never do.
type UpdateCustomFieldInput struct {
	CustomFieldID uuid.UUID `json:"customFieldId"`
	Label         *string   `json:"label,omitempty" minLength:"1" maxLength:"100" doc:"Unique among the fields in use of the entity type and scope, whatever its case; surrounding spaces are dropped."`
	Options       []Option  `json:"options,omitempty" maxItems:"500" doc:"Select fields only (other types take none): 1 to 500 options, at least one in use. A select field's options, all of them, in the new order: every option it has keeps its key and stays in the list (archive one instead of dropping it); new keys add options"`
	Required      *bool     `json:"required,omitempty" doc:"true: a record is created only with a value, and its value cannot be cleared"`
}

// Validate refuses a blank label and options that break the rules of options.
func (in UpdateCustomFieldInput) Validate() error {
	if in.Label != nil {
		if err := checkLabel("the label", *in.Label); err != nil {
			return err
		}
	}
	if in.Options != nil {
		return checkOptions(in.Options)
	}
	return nil
}

// UpdatedCustomField is the answer of custom_field.update and custom_field.archive: the field and
// what changed.
type UpdatedCustomField struct {
	CustomField
	Changes []command.Change `json:"changes" nullable:"false"`
}

// UpdateCustomField changes a field's label, options or whether it is required (If-Match: the
// field's version).
var UpdateCustomField = command.Define(command.Info{
	Name: "custom_field.update", Permission: command.PermSettings,
	Summary: "Change a custom field's label, options or whether it is required",
}, updateCustomField)

func updateCustomField(ctx context.Context, tx command.Tx, actor *command.Actor, in UpdateCustomFieldInput) (UpdatedCustomField, []command.EntityRef, error) {
	f, err := lockField(ctx, tx, actor, in.CustomFieldID, false)
	if err != nil {
		return UpdatedCustomField{}, nil, err
	}
	if f.ArchivedAt != nil {
		return UpdatedCustomField{}, nil, ErrCustomFieldArchived
	}
	label, options, required := f.Label, f.Options, f.Required
	changes := []command.Change{}
	if in.Label != nil {
		label = strings.TrimSpace(*in.Label)
		changes = command.AddChange(changes, "label", f.Label, label)
	}
	if in.Required != nil {
		required = *in.Required
		changes = command.AddChange(changes, "required", f.Required, required)
	}
	if in.Options != nil {
		if refusal := checkOptionsUpdate(&f, in.Options); refusal != nil {
			return UpdatedCustomField{}, nil, refusal
		}
		options = normaliseOptions(in.Options)
		if !slices.Equal(f.Options, options) {
			changes = append(changes, command.Change{Field: "options", From: f.Options, To: options})
		}
	}
	if len(changes) == 0 {
		return UpdatedCustomField{CustomField: f, Changes: changes}, []command.EntityRef{ref(&f)}, nil
	}
	r, err := tx.Q.UpdateCustomField(ctx, db.UpdateCustomFieldParams{
		WorkspaceID: actor.Workspace, ID: f.ID, Label: label, Options: encodeOptions(options), Required: required,
	})
	if store.UniqueViolation(err, "custom_field_defs_label") {
		return UpdatedCustomField{}, nil, ErrCustomFieldLabelTaken
	}
	if err != nil {
		return UpdatedCustomField{}, nil, fmt.Errorf("update the custom field: %w", err)
	}
	if f, err = fieldFrom(&r); err != nil {
		return UpdatedCustomField{}, nil, err
	}
	return UpdatedCustomField{CustomField: f, Changes: changes}, []command.EntityRef{ref(&f)}, nil
}

// ArchiveCustomFieldInput is the input of custom_field.archive.
type ArchiveCustomFieldInput struct {
	CustomFieldID uuid.UUID `json:"customFieldId"`
}

// ArchiveCustomField takes a field out of use: records keep its values, which can no longer be
// written, and its key stays taken. Archiving an archived field changes nothing.
var ArchiveCustomField = command.Define(command.Info{
	Name: "custom_field.archive", Permission: command.PermSettings,
	Summary: "Archive a custom field",
}, archiveCustomField)

func archiveCustomField(ctx context.Context, tx command.Tx, actor *command.Actor, in ArchiveCustomFieldInput) (UpdatedCustomField, []command.EntityRef, error) {
	// A reorder lists the scope's fields in use under the entity type's lock; archiving under it too
	// keeps a field from leaving that list between the reorder's check and its update.
	f, err := lockField(ctx, tx, actor, in.CustomFieldID, true)
	if err != nil {
		return UpdatedCustomField{}, nil, err
	}
	if f.ArchivedAt != nil {
		return UpdatedCustomField{CustomField: f, Changes: []command.Change{}}, []command.EntityRef{ref(&f)}, nil
	}
	r, err := tx.Q.ArchiveCustomField(ctx, db.ArchiveCustomFieldParams{WorkspaceID: actor.Workspace, ID: f.ID})
	if err != nil {
		return UpdatedCustomField{}, nil, fmt.Errorf("archive the custom field: %w", err)
	}
	if f, err = fieldFrom(&r); err != nil {
		return UpdatedCustomField{}, nil, err
	}
	changes := []command.Change{{Field: "archivedAt", From: nil, To: f.ArchivedAt}}
	return UpdatedCustomField{CustomField: f, Changes: changes}, []command.EntityRef{ref(&f)}, nil
}

// ReorderCustomFieldsInput is the input of custom_field.reorder.
type ReorderCustomFieldsInput struct {
	EntityType     EntityType  `json:"entityType" enum:"person,organisation,relationship,deal,lead"`
	BusinessLineID *uuid.UUID  `json:"businessLineId,omitempty" doc:"The fields of this business line; absent: the fields of the whole workspace"`
	CustomFieldIDs []uuid.UUID `json:"customFieldIds" minItems:"1" maxItems:"1000" nullable:"false" doc:"Every field in use (not archived) of the entity type and scope, each once, in the new order"`
}

// BusinessLines is the line whose fields are reordered, if it is one line's.
func (in ReorderCustomFieldsInput) BusinessLines() []uuid.UUID {
	if in.BusinessLineID == nil {
		return nil
	}
	return []uuid.UUID{*in.BusinessLineID}
}

// VersionOf is NoVersion: the list has no version; the reorder names every field in use instead.
func (ReorderCustomFieldsInput) VersionOf() string { return command.NoVersion }

// Validate refuses an unknown entity type, a line for people or organisations, and an id named twice.
func (in ReorderCustomFieldsInput) Validate() error {
	switch {
	case !in.EntityType.Valid():
		return command.Invalid(command.CodeInvalidInput, "entityType is not an entity type with custom fields")
	case in.BusinessLineID != nil && !in.EntityType.LineRecords():
		return command.Invalid(command.CodeInvalidInput, "fields of people and organisations are for the whole workspace: send no businessLineId")
	case len(in.CustomFieldIDs) == 0 || len(in.CustomFieldIDs) > MaxReorder:
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("name 1 to %d custom fields", MaxReorder))
	}
	if err := command.CheckIDList("customFieldIds", in.CustomFieldIDs); err != nil {
		return fmt.Errorf("check customFieldIds: %w", err)
	}
	return nil
}

// CustomFieldsOutput is a list of custom fields, in order.
type CustomFieldsOutput struct {
	CustomFields []CustomField `json:"customFields" nullable:"false"`
}

// ReorderCustomFields puts the fields in use of one entity type and scope in a new order; archived
// ones follow them.
var ReorderCustomFields = command.Define(command.Info{
	Name: "custom_field.reorder", Permission: command.PermSettings,
	Summary: "Reorder the custom fields of an entity type, for the workspace or one business line",
}, reorderCustomFields)

func reorderCustomFields(ctx context.Context, tx command.Tx, actor *command.Actor, in ReorderCustomFieldsInput) (CustomFieldsOutput, []command.EntityRef, error) {
	// The line, then the entity type's lock, then (in the update) the fields: lockField's order.
	if in.BusinessLineID != nil {
		if _, err := pipeline.LockLine(ctx, tx, actor, *in.BusinessLineID); err != nil {
			return CustomFieldsOutput{}, nil, fmt.Errorf("business line %s: %w", *in.BusinessLineID, err)
		}
	}
	if err := tx.Q.LockCustomFields(ctx, db.LockCustomFieldsParams{WorkspaceID: actor.Workspace, EntityType: string(in.EntityType)}); err != nil {
		return CustomFieldsOutput{}, nil, fmt.Errorf("lock the custom fields: %w", err)
	}
	scope := db.ListCustomFieldsInScopeParams{WorkspaceID: actor.Workspace, EntityType: string(in.EntityType), BusinessLineID: in.BusinessLineID}
	active, err := tx.Q.ListCustomFieldsInScope(ctx, scope)
	if err != nil {
		return CustomFieldsOutput{}, nil, fmt.Errorf("read the custom fields: %w", err)
	}
	ids := make([]uuid.UUID, len(active))
	for i := range active {
		ids[i] = active[i].ID
	}
	if !command.SameIDs(ids, in.CustomFieldIDs) {
		return CustomFieldsOutput{}, nil, command.Invalid(command.CodeInvalidInput, "customFieldIds must name every field in use of the entity type and scope, and only those")
	}
	err = tx.Q.ReorderCustomFields(ctx, db.ReorderCustomFieldsParams{
		WorkspaceID: actor.Workspace, EntityType: string(in.EntityType), BusinessLineID: in.BusinessLineID, Ids: in.CustomFieldIDs,
	})
	if err != nil {
		return CustomFieldsOutput{}, nil, fmt.Errorf("reorder the custom fields: %w", err)
	}
	rows, err := tx.Q.ListCustomFieldsInScope(ctx, scope)
	if err != nil {
		return CustomFieldsOutput{}, nil, fmt.Errorf("read the custom fields: %w", err)
	}
	out := CustomFieldsOutput{CustomFields: make([]CustomField, len(rows))}
	refs := make([]command.EntityRef, len(rows))
	for i := range rows {
		if out.CustomFields[i], err = fieldFrom(&rows[i]); err != nil {
			return CustomFieldsOutput{}, nil, err
		}
		refs[i] = ref(&out.CustomFields[i])
	}
	return out, refs, nil
}

// lockField locks a field the actor may see, at the version the caller read, for a command that
// changes it; with scope, it also takes LockCustomFields for the field's entity type. A field of an
// archived line is refused, as the line's catalogue is (docs/SPEC.md R-3.2.1).
//
// Every custom field command locks in one order: the business line, then LockCustomFields, then the
// field rows (custom_field.reorder's update row-locks every field of its scope). Locking the field
// before its line or the entity type's lock would deadlock against a reorder. The field is read
// unlocked first to learn its line and entity type, which never change.
func lockField(ctx context.Context, tx command.Tx, actor *command.Actor, id uuid.UUID, scope bool) (CustomField, error) {
	r, err := tx.Q.GetCustomField(ctx, db.GetCustomFieldParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return CustomField{}, ErrCustomFieldNotFound
	}
	if err != nil {
		return CustomField{}, fmt.Errorf("read the custom field: %w", err)
	}
	if r.BusinessLineID != nil {
		if !actor.CanAccessLine(*r.BusinessLineID) {
			return CustomField{}, ErrCustomFieldNotFound
		}
		if _, err = pipeline.LockLine(ctx, tx, actor, *r.BusinessLineID); err != nil {
			return CustomField{}, fmt.Errorf("business line %s: %w", *r.BusinessLineID, err)
		}
	}
	if scope {
		if err = tx.Q.LockCustomFields(ctx, db.LockCustomFieldsParams{WorkspaceID: actor.Workspace, EntityType: r.EntityType}); err != nil {
			return CustomField{}, fmt.Errorf("lock the custom fields: %w", err)
		}
	}
	r, err = tx.Q.LockCustomField(ctx, db.LockCustomFieldParams{WorkspaceID: actor.Workspace, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return CustomField{}, ErrCustomFieldNotFound
	}
	if err != nil {
		return CustomField{}, fmt.Errorf("lock the custom field: %w", err)
	}
	if err = tx.CheckExpectedVersion(r.Version); err != nil {
		return CustomField{}, fmt.Errorf("custom field %s: %w", id, err)
	}
	return fieldFrom(&r)
}

// checkLabel refuses a label that is blank or longer than MaxLabel characters.
func checkLabel(what, label string) error {
	if err := command.CheckName(what, label, MaxLabel); err != nil {
		return fmt.Errorf("check %s: %w", what, err)
	}
	return nil
}

// checkOptions refuses options that break their rules: none, too many, a malformed or repeated key,
// a blank or repeated label (whatever its case), or none in use.
func checkOptions(options []Option) error {
	if len(options) == 0 || len(options) > MaxOptions {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("a select field has 1 to %d options", MaxOptions))
	}
	keys, labels := map[string]bool{}, map[string]bool{}
	inUse := false
	for _, o := range options {
		if !ValidKey(o.Key) {
			return command.Invalid(command.CodeInvalidInput, "an option's key is lower snake case: a letter, then letters, digits and _, at most 63 characters")
		}
		if err := checkLabel("the label of option "+o.Key, o.Label); err != nil {
			return err
		}
		label := strings.ToLower(strings.TrimSpace(o.Label))
		if keys[o.Key] || labels[label] {
			return command.Invalid(command.CodeInvalidInput, "the option "+o.Key+" repeats another option's key or label")
		}
		keys[o.Key], labels[label] = true, true
		inUse = inUse || !o.Archived
	}
	if !inUse {
		return command.Invalid(command.CodeInvalidInput, "a select field keeps at least one option in use")
	}
	return nil
}

// checkOptionsUpdate refuses new options for a field that is not a select field, and options that
// drop one of the field's: records may hold its key.
func checkOptionsUpdate(f *CustomField, options []Option) error {
	if !f.Type.Select() {
		return command.Invalid(command.CodeInvalidInput, "only select fields take options")
	}
	for _, o := range f.Options {
		if !slices.ContainsFunc(options, func(n Option) bool { return n.Key == o.Key }) {
			return command.Invalid(command.CodeInvalidInput, "the option "+o.Key+" cannot be dropped: archive it instead")
		}
	}
	return nil
}

// normaliseOptions are the options with their labels trimmed.
func normaliseOptions(options []Option) []Option {
	out := make([]Option, len(options))
	for i, o := range options {
		out[i] = Option{Key: o.Key, Label: strings.TrimSpace(o.Label), Archived: o.Archived}
	}
	return out
}

// encodeOptions is the options as the database keeps them: a JSON list (never null).
func encodeOptions(options []Option) []byte {
	b, _ := json.Marshal(normaliseOptions(options)) // strings and bools: encoding cannot fail
	return b
}
