package csvimport

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
)

// The codes of a row's errors: why a cell (or the row) cannot be imported. They name no value.
const (
	CodeInvalidEmail        = "invalid_email"
	CodeInvalidDomain       = "invalid_domain"
	CodeInvalidCountry      = "invalid_country"
	CodeInvalidPhone        = "invalid_phone"
	CodeInvalidText         = "invalid_text" // a control character in a one-line text
	CodeTooLong             = "too_long"
	CodeInvalidScore        = "invalid_score"
	CodeInvalidStatus       = "invalid_status"
	CodeInvalidContactBasis = "invalid_contact_basis"
	CodeInvalidTags         = "invalid_tags"
	CodeMissingIdentity     = "missing_identity"
	CodeCustomFieldInvalid  = "custom_field_invalid"
	CodeCustomFieldRequired = "custom_field_required"
	CodePersonDeleted       = "person_deleted"
	CodeOrganisationDeleted = "organisation_deleted"
	maxName                 = 200 // a person's or organisation's name, a title or a lead's title, in characters
	maxNamePart             = 100 // a first or last name, in characters
	tagSeparators           = ",;|"
	scoreMin, scoreMax      = 0, 100
	maxCustomText           = customfield.MaxLongText
)

// lineCode is why a one-line text cell (a name, a title) is refused, "" when it is not: longer than
// maxLen characters, or holding a control character. Blank cells are not refused (they are absent).
func lineCode(s string, maxLen int) string {
	switch {
	case utf8.RuneCountInString(s) > maxLen:
		return CodeTooLong
	case command.HasControl(s):
		return CodeInvalidText
	}
	return ""
}

// phoneCode is why a phone number cell is refused: as person.create refuses a number (1 to 50
// characters with a digit, no control character).
func phoneCode(s string) string {
	if utf8.RuneCountInString(s) > contact.MaxPhone || !strings.ContainsAny(s, "0123456789") || command.HasControl(s) {
		return CodeInvalidPhone
	}
	return ""
}

// readScore reads a lead's score: an integer from 0 to 100.
func readScore(s string) (int, bool) {
	n, err := strconv.Atoi(s)
	return n, err == nil && n >= scoreMin && n <= scoreMax
}

// enumKey is a cell as a code compares: lower-case, spaces and hyphens as underscores ("Do not
// contact" is do_not_contact).
func enumKey(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ' ' || r == '-' || r == '_' }), "_")
}

// readStatus reads a relationship status.
func readStatus(s string) (contact.Status, bool) {
	st := contact.Status(enumKey(s))
	return st, st.Valid()
}

// readBasis reads a contact basis.
func readBasis(s string) (contact.Basis, bool) {
	b := contact.Basis(enumKey(s))
	return b, b.Valid()
}

// splitList splits a cell of several values (tags, the options of a multi_select) at commas,
// semicolons and bars, dropping blanks.
func splitList(s string) []string {
	var out []string
	for _, v := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(tagSeparators, r) }) {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// customValue is the JSON value a cell gives a custom field, as the field's API takes it, or false
// when the cell is not one of its values: text, long text, url, number and date as strings (a number
// with a point, a date as YYYY-MM-DD), a boolean from true, false, yes, no, 1 or 0, a select's options
// by key or label (whatever its case; several separated by commas, semicolons or bars). The value is
// then checked by customfield.Normalise, as every write's are.
func customValue(d *customfield.Def, cell string) (json.RawMessage, bool) {
	var v any
	switch d.Type {
	case customfield.TypeBoolean:
		switch strings.ToLower(cell) {
		case "true", "yes", "1":
			v = true
		case "false", "no", "0":
			v = false
		default:
			return nil, false
		}
	case customfield.TypeSingleSelect:
		key, ok := optionKey(d, cell)
		if !ok {
			return nil, false
		}
		v = key
	case customfield.TypeMultiSelect:
		keys := []string{}
		for _, part := range splitList(cell) {
			key, ok := optionKey(d, part)
			if !ok {
				return nil, false
			}
			keys = append(keys, key)
		}
		v = keys
	default:
		if utf8.RuneCountInString(cell) > maxCustomText {
			return nil, false
		}
		v = cell
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	if _, reason := customfield.Normalise(d, raw); reason != "" {
		return nil, false
	}
	return raw, true
}

// optionKey is the key of the option the cell names, by key or by label, whatever its case.
func optionKey(d *customfield.Def, cell string) (string, bool) {
	for _, o := range d.Options {
		if o.Key == cell {
			return o.Key, true
		}
	}
	for _, o := range d.Options {
		if strings.EqualFold(strings.TrimSpace(o.Label), cell) || strings.EqualFold(o.Key, cell) {
			return o.Key, true
		}
	}
	return "", false
}
