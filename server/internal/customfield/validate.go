package customfield

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
)

// The limits of a value, in characters.
const (
	MaxText     = 1000
	MaxLongText = 20000
	MaxURL      = 2048
)

// maxReasonsShown bounds the reasons a refusal's detail lists; the rest are counted.
const maxReasonsShown = 20

// Def is what the validator knows of a field: its definition.
type Def struct {
	ID           uuid.UUID
	EntityType   EntityType
	BusinessLine *uuid.UUID // nil: a field of the whole workspace
	Key          string
	Type         Type
	Options      []Option
	Required     bool
	Archived     bool
}

// Record is the record values are written to: its entity type and, for a record of a business line
// (a relationship, a deal, a lead), its line.
type Record struct {
	EntityType   EntityType
	BusinessLine *uuid.UUID
}

// applies reports whether a field of this definition is one of the record's: of its entity type, and
// of the whole workspace or of the record's line.
func (r Record) applies(d *Def) bool {
	if d.EntityType != r.EntityType {
		return false
	}
	return d.BusinessLine == nil || (r.BusinessLine != nil && *d.BusinessLine == *r.BusinessLine)
}

// Mode says whether values are written to a new record or to one that exists.
type Mode uint8

// The modes.
const (
	// ModeCreate: a new record; every required field needs a value.
	ModeCreate Mode = iota + 1
	// ModeUpdate: the values given replace the record's (null clears one); the others stay.
	ModeUpdate
)

// RefKind is the kind of record a reference field points to.
type RefKind string

// The kinds of record a reference points to.
const (
	RefPerson       RefKind = "person"
	RefOrganisation RefKind = "organisation"
)

// Refs checks the records reference fields point to: Missing returns those of ids that are not a
// live record of the kind in the transaction's workspace (none, or deleted). The contacts feature
// provides it.
type Refs interface {
	Missing(ctx context.Context, kind RefKind, ids []uuid.UUID) ([]uuid.UUID, error)
}

// Values are a record's custom values as the validator normalised them, by key. A nil value clears
// the field (ModeUpdate); the others are a string (text, long_text, number as a decimal string, date,
// single_select, url), a bool, a money.Amount, a []string (multi_select) or a uuid.UUID (person_ref,
// org_ref).
type Values map[string]any

// Reason is why one value was refused.
type Reason struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

// InvalidValuesError is the refusal of a record's custom values: every reason, by key.
type InvalidValuesError struct {
	Reasons []Reason
}

func (e *InvalidValuesError) Error() string {
	var b strings.Builder
	for i, r := range e.Reasons {
		if i == maxReasonsShown {
			fmt.Fprintf(&b, "; and %d more", len(e.Reasons)-i)
			break
		}
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString("custom." + r.Key + ": " + r.Message)
	}
	return b.String()
}

// Command is the refusal as the command's expected outcome: 422 invalid_input with every reason.
func (e *InvalidValuesError) Command() *command.Error {
	return command.Invalid(command.CodeInvalidInput, e.Error())
}

// Validate checks the custom values written to a record against the definitions of the workspace's
// fields (defs: at least those of the record's entity type, archived ones included) and returns them
// normalised. It refuses (*InvalidValuesError, with every reason) a key no field of the record's
// entity type has, a field of another business line, an archived field, a value that is not one of
// its type, and a missing or cleared value of a required field (on create, every required field of
// the record needs one). refs checks the records reference values point to; it may be nil when defs
// hold no reference field.
func Validate(ctx context.Context, defs []Def, rec Record, raw map[string]json.RawMessage, mode Mode, refs Refs) (Values, error) {
	byKey := make(map[string]*Def, len(defs))
	for i := range defs {
		if defs[i].EntityType == rec.EntityType {
			byKey[defs[i].Key] = &defs[i]
		}
	}
	out := make(Values, len(raw))
	var reasons []Reason
	refused := func(key, msg string) { reasons = append(reasons, Reason{Key: shortKey(key), Message: msg}) }
	wanted := map[RefKind][]uuid.UUID{}
	refKeys := map[RefKind]map[uuid.UUID][]string{}
	for key, value := range raw {
		d, ok := byKey[key]
		switch {
		case !ok:
			refused(key, "no such field for a "+string(rec.EntityType))
			continue
		case !rec.applies(d):
			refused(key, "the field belongs to another business line")
			continue
		case d.Archived:
			refused(key, "the field is archived")
			continue
		}
		v, msg := Normalise(d, value)
		if msg != "" {
			refused(key, msg)
			continue
		}
		if v == nil && d.Required {
			refused(key, "the field is required")
			continue
		}
		if v == nil && mode == ModeCreate {
			continue // nothing to clear on a new record
		}
		out[key] = v
		if id, isRef := v.(uuid.UUID); isRef {
			kind := refKind(d.Type)
			wanted[kind] = append(wanted[kind], id)
			if refKeys[kind] == nil {
				refKeys[kind] = map[uuid.UUID][]string{}
			}
			refKeys[kind][id] = append(refKeys[kind][id], key)
		}
	}
	if mode == ModeCreate {
		for i := range defs {
			d := &defs[i]
			if d.Required && !d.Archived && rec.applies(d) {
				if _, given := raw[d.Key]; !given {
					refused(d.Key, "the field is required")
				}
			}
		}
	}
	for _, kind := range []RefKind{RefPerson, RefOrganisation} {
		if len(wanted[kind]) == 0 {
			continue
		}
		if refs == nil {
			return nil, errors.New("customfield: reference values to check, but no Refs to check them with")
		}
		missing, err := refs.Missing(ctx, kind, wanted[kind])
		if err != nil {
			return nil, fmt.Errorf("customfield: check the %s references: %w", kind, err)
		}
		for _, id := range missing {
			for _, key := range refKeys[kind][id] {
				refused(key, "no such "+string(kind)+" (or it was deleted)")
			}
		}
	}
	if len(reasons) > 0 {
		slices.SortFunc(reasons, func(a, b Reason) int {
			return cmp.Or(strings.Compare(a.Key, b.Key), strings.Compare(a.Message, b.Message))
		})
		return nil, &InvalidValuesError{Reasons: reasons}
	}
	return out, nil
}

// shortKey is a key as a reason names it: a key the client sent may be any length, and reasons reach
// the answer.
func shortKey(key string) string {
	const maxKey = 64
	if len(key) <= maxKey {
		return key
	}
	cut := maxKey
	for cut > 0 && !utf8.RuneStart(key[cut]) {
		cut--
	}
	return key[:cut] + "…"
}

// refKind is the kind of record a reference type points to.
func refKind(t Type) RefKind {
	if t == TypeOrgRef {
		return RefOrganisation
	}
	return RefPerson
}

// Normalise reads one value of the field from its JSON and returns it in its normal form (see
// Values), or why it is not a value of the field ("" when it is). JSON null, a blank text and an empty
// multi_select clear the field: the value is nil. It checks the value alone: whether a reference
// points to a live record is Validate's (Refs).
func Normalise(d *Def, raw json.RawMessage) (value any, reason string) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil, ""
	}
	switch d.Type {
	case TypeText:
		return normaliseText(raw, MaxText)
	case TypeLongText:
		return normaliseText(raw, MaxLongText)
	case TypeNumber:
		return normaliseNumber(raw)
	case TypeMoney:
		return normaliseMoney(raw)
	case TypeDate:
		return normaliseDate(raw)
	case TypeBoolean:
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return nil, "a boolean field takes true or false"
		}
		return b, ""
	case TypeSingleSelect:
		return normaliseSingle(d, raw)
	case TypeMultiSelect:
		return normaliseMulti(d, raw)
	case TypeURL:
		return normaliseURL(raw)
	case TypePersonRef, TypeOrgRef:
		return normaliseRef(raw)
	}
	return nil, "the field's type " + strconv.Quote(string(d.Type)) + " takes no values"
}

// jsonString reads a JSON string, and whether raw is one.
func jsonString(raw json.RawMessage) (string, bool) {
	if len(raw) == 0 || raw[0] != '"' {
		return "", false
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return "", false
	}
	return s, true
}

func normaliseText(raw json.RawMessage, maxLen int) (value any, reason string) {
	s, ok := jsonString(raw)
	if !ok {
		return nil, "a text field takes a string"
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ""
	}
	if utf8.RuneCountInString(s) > maxLen {
		return nil, fmt.Sprintf("longer than %d characters", maxLen)
	}
	return s, ""
}

func normaliseNumber(raw json.RawMessage) (value any, reason string) {
	s, ok := jsonString(raw)
	if !ok {
		return nil, `a number field takes a decimal number as a string, such as "12.50"`
	}
	d, err := money.ParseDecimal(s)
	if err != nil {
		return nil, `not a decimal number such as "12.50" (at most 18 digits after the point, about 18 in all)`
	}
	return d.String(), ""
}

// moneyValue is a money value as JSON carries it.
type moneyValue struct {
	AmountMinor json.RawMessage `json:"amountMinor"`
	Currency    *string         `json:"currency"`
}

func normaliseMoney(raw json.RawMessage) (value any, reason string) {
	const want = `a money field takes {"amountMinor": an integer count of the currency's minor units, "currency": an ISO 4217 code}`
	if raw[0] != '{' {
		return nil, want
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var m moneyValue
	if dec.Decode(&m) != nil || len(m.AmountMinor) == 0 || m.Currency == nil {
		return nil, want
	}
	// A JSON integer: strconv refuses fractions, exponents and the quotes of a string.
	minor, err := strconv.ParseInt(string(m.AmountMinor), 10, 64)
	if err != nil {
		return nil, "amountMinor is an integer count of minor units, within ±9223372036854775807"
	}
	code, err := money.ParseCode(*m.Currency)
	if err != nil {
		return nil, "currency is not an ISO 4217 code this server knows"
	}
	return money.Amount{Minor: minor, Currency: code}, ""
}

func normaliseDate(raw json.RawMessage) (value any, reason string) {
	s, ok := jsonString(raw)
	if !ok {
		return nil, "a date field takes a date as a string, YYYY-MM-DD"
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, "not a date in the form YYYY-MM-DD"
	}
	return t.Format(time.DateOnly), ""
}

// checkOption is why key is not an option a value may take ("" when it is one).
func checkOption(d *Def, key string) string {
	i := slices.IndexFunc(d.Options, func(o Option) bool { return o.Key == key })
	switch {
	case i < 0:
		return "no option " + strconv.Quote(shortKey(key))
	case d.Options[i].Archived:
		return "the option " + strconv.Quote(key) + " is archived"
	}
	return ""
}

func normaliseSingle(d *Def, raw json.RawMessage) (value any, reason string) {
	key, ok := jsonString(raw)
	if !ok {
		return nil, "a single_select field takes an option's key as a string"
	}
	if msg := checkOption(d, key); msg != "" {
		return nil, msg
	}
	return key, ""
}

// normaliseMulti reads option keys, each once, in the order of the field's options; none clears the
// field.
func normaliseMulti(d *Def, raw json.RawMessage) (value any, reason string) {
	var keys []string
	if raw[0] != '[' || json.Unmarshal(raw, &keys) != nil {
		return nil, "a multi_select field takes a list of option keys"
	}
	options := make(map[string]Option, len(d.Options))
	for _, o := range d.Options {
		options[o.Key] = o
	}
	chosen := map[string]bool{}
	for _, k := range keys {
		switch o, ok := options[k]; {
		case !ok:
			return nil, "no option " + strconv.Quote(shortKey(k))
		case o.Archived:
			return nil, "the option " + strconv.Quote(k) + " is archived"
		}
		chosen[k] = true
	}
	if len(chosen) == 0 {
		return nil, ""
	}
	out := make([]string, 0, len(chosen))
	for _, o := range d.Options {
		if chosen[o.Key] {
			out = append(out, o.Key)
		}
	}
	return out, ""
}

func normaliseURL(raw json.RawMessage) (value any, reason string) {
	s, ok := jsonString(raw)
	if !ok {
		return nil, "a url field takes a web address as a string"
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, ""
	}
	if utf8.RuneCountInString(s) > MaxURL {
		return nil, fmt.Sprintf("longer than %d characters", MaxURL)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Opaque != "" ||
		strings.ContainsFunc(s, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return nil, "not a web address starting with http:// or https://"
	}
	return s, ""
}

func normaliseRef(raw json.RawMessage) (value any, reason string) {
	s, ok := jsonString(raw)
	if !ok {
		return nil, "a reference field takes a record's id as a string"
	}
	id, err := uuid.Parse(s)
	if err != nil || len(s) != len(uuid.Nil.String()) || id == uuid.Nil {
		return nil, "not a record id"
	}
	return id, ""
}
