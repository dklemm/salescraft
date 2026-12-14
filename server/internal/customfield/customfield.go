// Package customfield is the custom fields of the CRM core (docs/SPEC.md §3.8): the typed fields a
// workspace adds to people, organisations, relationships, deals and leads, for the whole workspace or
// one business line. It holds their definitions' commands (the settings permission: owners and
// admins), the query that lists them, and the validator that every write of a record's custom values
// goes through (Validate): the one authority on what a value of each of the eleven types is.
//
// A field's key and type never change. Archived fields stay, with their values in the records, and
// cannot be changed or written to; their keys are never taken again.
package customfield

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// EntityType is the kind of record a field belongs to.
type EntityType string

// The entity types.
const (
	EntityPerson       EntityType = "person"
	EntityOrganisation EntityType = "organisation"
	EntityRelationship EntityType = "relationship"
	EntityDeal         EntityType = "deal"
	EntityLead         EntityType = "lead"
)

// EntityTypes are every entity type.
var EntityTypes = []EntityType{EntityPerson, EntityOrganisation, EntityRelationship, EntityDeal, EntityLead}

// Valid reports whether e is one of EntityTypes.
func (e EntityType) Valid() bool { return slices.Contains(EntityTypes, e) }

// LineRecords reports whether records of e belong to a business line, and so may have fields of one
// line: relationships, deals and leads. People and organisations are workspace-wide, and so are their
// fields (docs/assumptions/crm-core.md#a4).
func (e EntityType) LineRecords() bool {
	return e == EntityRelationship || e == EntityDeal || e == EntityLead
}

// Type is a field's type: what its values are.
type Type string

// The types (docs/SPEC.md §3.8).
const (
	TypeText         Type = "text"
	TypeLongText     Type = "long_text"
	TypeNumber       Type = "number"
	TypeMoney        Type = "money"
	TypeDate         Type = "date"
	TypeBoolean      Type = "boolean"
	TypeSingleSelect Type = "single_select"
	TypeMultiSelect  Type = "multi_select"
	TypeURL          Type = "url"
	TypePersonRef    Type = "person_ref"
	TypeOrgRef       Type = "org_ref"
)

// Types are every type.
var Types = []Type{
	TypeText, TypeLongText, TypeNumber, TypeMoney, TypeDate, TypeBoolean,
	TypeSingleSelect, TypeMultiSelect, TypeURL, TypePersonRef, TypeOrgRef,
}

// Valid reports whether t is one of Types.
func (t Type) Valid() bool { return slices.Contains(Types, t) }

// Select reports whether the values of t are keys of the field's options.
func (t Type) Select() bool { return t == TypeSingleSelect || t == TypeMultiSelect }

// The limits of a definition.
const (
	// MaxLabel is the longest label of a field or option, in characters.
	MaxLabel = 100
	// MaxOptions is the most options a select field has, archived ones included.
	MaxOptions = 500
	// MaxReorder is the most fields a reorder names.
	MaxReorder = 1000
)

// keyPattern is a field's or option's key: lower snake case, starting with a letter, at most 63
// characters.
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// ValidKey reports whether s is a key of a field or option.
func ValidKey(s string) bool { return keyPattern.MatchString(s) }

// The expected outcomes of this package's commands (docs/SPEC.md §5.3).
var (
	ErrCustomFieldNotFound   = command.NotFound("custom_field_not_found", "no such custom field in this workspace")
	ErrCustomFieldKeyTaken   = &command.Error{Kind: command.KindConflict, Code: "custom_field_key_taken", Detail: "another field of this entity type has this key, perhaps an archived one"}
	ErrCustomFieldLabelTaken = &command.Error{Kind: command.KindConflict, Code: "custom_field_label_taken", Detail: "another field of this entity type and scope has this label"}
	ErrCustomFieldArchived   = &command.Error{Kind: command.KindConflict, Code: "custom_field_archived", Detail: "the custom field is archived"}
)

// Option is one choice of a select field. Its key is what records hold, and never changes; an
// archived option stays in the records that hold it and is no longer offered.
type Option struct {
	Key      string `json:"key" pattern:"^[a-z][a-z0-9_]{0,62}$" doc:"Stable: records hold it; never changes"`
	Label    string `json:"label" minLength:"1" maxLength:"100" doc:"Unique among the field's options, whatever its case; surrounding spaces are dropped."`
	Archived bool   `json:"archived,omitempty" doc:"true: no longer offered; records that hold it keep it"`
}

// CustomField is a field's definition as the API shows it.
type CustomField struct {
	ID             uuid.UUID  `json:"id"`
	EntityType     EntityType `json:"entityType" enum:"person,organisation,relationship,deal,lead"`
	BusinessLineID *uuid.UUID `json:"businessLineId,omitempty" doc:"The business line the field is for; absent for a field of the whole workspace"`
	Key            string     `json:"key" doc:"Stable: names the value in every record and in the API"`
	Label          string     `json:"label"`
	Type           Type       `json:"type" enum:"text,long_text,number,money,date,boolean,single_select,multi_select,url,person_ref,org_ref"`
	Options        []Option   `json:"options" nullable:"false" doc:"The choices of a select field, in order; empty for the other types"`
	Required       bool       `json:"required" doc:"true: a record is created only with a value, and its value cannot be cleared"`
	Position       int        `json:"position" minimum:"1" doc:"1 for the first field of its entity type and scope (the workspace, or its line)"`
	Version        int64      `json:"version"`
	CreatedAt      time.Time  `json:"createdAt"`
	ArchivedAt     *time.Time `json:"archivedAt,omitempty" doc:"When the field was archived; absent while it is in use"`
}

// Def is a field's definition as the validator needs it.
func (f *CustomField) Def() Def {
	return Def{
		ID: f.ID, EntityType: f.EntityType, BusinessLine: f.BusinessLineID, Key: f.Key, Type: f.Type,
		Options: f.Options, Required: f.Required, Archived: f.ArchivedAt != nil,
	}
}

// fieldFrom is the row as the API shows it. The options were written by this package, so a row whose
// options do not read back is a broken invariant.
func fieldFrom(r *db.CustomFieldDef) (CustomField, error) {
	opts := []Option{}
	if err := json.Unmarshal(r.Options, &opts); err != nil {
		return CustomField{}, fmt.Errorf("custom field %s: read its options: %w", r.ID, err)
	}
	return CustomField{
		ID: r.ID, EntityType: EntityType(r.EntityType), BusinessLineID: r.BusinessLineID, Key: r.Key, Label: r.Label,
		Type: Type(r.Type), Options: opts, Required: r.Required, Position: int(r.Position), Version: r.Version,
		CreatedAt: r.CreatedAt, ArchivedAt: r.ArchivedAt,
	}, nil
}

// ref is the event's reference to the field: in its line, when it is a field of one line.
func ref(f *CustomField) command.EntityRef {
	if f.BusinessLineID != nil {
		return command.InLine("custom_field", f.ID, *f.BusinessLineID)
	}
	return command.EntityRef{Type: "custom_field", ID: f.ID}
}

// Commands are this package's commands.
func Commands() []command.Command {
	return []command.Command{CreateCustomField, UpdateCustomField, ArchiveCustomField, ReorderCustomFields}
}
