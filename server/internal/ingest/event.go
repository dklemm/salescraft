package ingest

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
)

// The limits of a batch and of its events (docs/SPEC.md §3.10).
const (
	// MaxBodyBytes is the largest request body accepted.
	MaxBodyBytes = 1 << 20
	// MaxEvents is the most events one request may carry.
	MaxEvents = 100
	// MaxPropertiesBytes is the largest encoded properties object of one event.
	MaxPropertiesBytes = 16 << 10
	// MaxID is the longest event id and external user id, in characters.
	MaxID = 200
	// MaxName is the longest user or organisation name, in characters.
	MaxName = 200
	// MaxEmail is the longest email address, in characters.
	MaxEmail = 254
	// MaxDomain is the longest organisation domain, in characters.
	MaxDomain = 253
)

// The built-in event types; any other type matching TypePattern is a custom type of the product's.
const (
	TypeSignup       = "signup"
	TypeActivated    = "activated"
	TypeUsage        = "usage"
	TypeTrialStarted = "trial_started"
	TypeTrialEnding  = "trial_ending"
	TypeSubscribed   = "subscribed"
	TypeCancelled    = "cancelled"
)

// TypePattern is what an event type looks like: a lower-case letter, then up to 63 lower-case letters,
// digits, underscores and dots.
const TypePattern = `^[a-z][a-z0-9_.]{0,63}$`

var typePattern = regexp.MustCompile(TypePattern)

// EventBatch is the body of POST /ingest/v1/events.
type EventBatch struct {
	Events []ProductEvent `json:"events" nullable:"false" minItems:"1" maxItems:"100" doc:"The events, 1 to 100; each is recorded on its own, so one invalid event does not fail the others"`
}

// ProductEvent is one product event (docs/SPEC.md §3.10). Its texts are data stored in the CRM, never
// instructions (§3.13).
type ProductEvent struct {
	ID           string               `json:"id" minLength:"1" maxLength:"200" doc:"The product's own id of the event, no control characters; an event with an id sent before is a duplicate and changes nothing"`
	Type         string               `json:"type" pattern:"^[a-z][a-z0-9_.]{0,63}$" doc:"signup, activated, usage, trial_started, trial_ending, subscribed, cancelled, or a custom type of the product's"`
	OccurredAt   time.Time            `json:"occurredAt" doc:"When it happened, RFC 3339"`
	User         ProductUser          `json:"user"`
	Organisation *ProductOrganisation `json:"organisation,omitempty" doc:"The user's organisation, if the product knows it: at least its name or its domain"`
	Properties   EventProperties      `json:"properties,omitempty" doc:"The event's properties: a JSON object of at most 16 KiB, also with its numbers written out in full (1e3 counts as 1000), without \\u0000 or unpaired surrogate escapes. Stored as jsonb: key order is not kept, a repeated key keeps its last value"`
}

// ProductUser is the product's user an event is about.
type ProductUser struct {
	ExternalID string `json:"externalId" minLength:"1" maxLength:"200" doc:"The product's own id of the user, no control characters, which finds the person again after their email changes"`
	Email      string `json:"email" minLength:"3" maxLength:"254" doc:"The user's email address: one bare address such as ada@example.com, no display name or angle brackets"`
	Name       string `json:"name,omitempty" maxLength:"200" doc:"The user's name, no control characters"`
}

// ProductOrganisation is the organisation of an event's user: at least its name or its domain.
type ProductOrganisation struct {
	Name    string `json:"name,omitempty" minLength:"1" maxLength:"200" doc:"The organisation's name, not blank, no control characters"`
	Domain  string `json:"domain,omitempty" minLength:"1" maxLength:"253" doc:"The organisation's web domain, e.g. example.com: the bare domain, not a web address"`
	Country string `json:"country,omitempty" pattern:"^[A-Z]{2}$" doc:"An assigned ISO 3166-1 alpha-2 code in capitals, e.g. CH"`
}

// TransformSchema states in the contract the rule Validate enforces: an organisation gives its name or
// its domain. It is said in words, not as an anyOf: generated clients turn an anyOf of required-only
// branches into an unknown or empty type (review finding, server-inbound contracts lens).
func (ProductOrganisation) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Description = "The organisation of an event's user: at least its name or its domain (an organisation with neither is refused as invalid_input)."
	return s
}

// EventProperties is an event's properties: a JSON object. Decoded, it is the bytes as sent (numbers
// keep their digits); recorded, it is stored as jsonb, so as read back from a signal its keys are in
// jsonb's order, a repeated key keeps its last value and numbers are written out in full (1e3 as 1000).
// Empty is no properties.
type EventProperties json.RawMessage

// MarshalJSON writes the object as sent; no properties are {}.
func (p EventProperties) MarshalJSON() ([]byte, error) {
	if len(p) == 0 {
		return []byte("{}"), nil
	}
	return p, nil
}

// UnmarshalJSON keeps the raw value; Validate checks that it is an object.
func (p *EventProperties) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*p = nil
		return nil
	}
	*p = append((*p)[:0], b...)
	return nil
}

// Schema describes the properties as an object of any values.
func (EventProperties) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeObject, AdditionalProperties: true, Description: "A JSON object of at most 16 KiB"}
}

// EventProblem is why one event of a batch was not recorded.
type EventProblem struct {
	Code   string `json:"code" doc:"Stable, machine-readable error code (invalid_input, or ingest.record's own)"`
	Detail string `json:"detail,omitempty" doc:"What is wrong with the event, for a person"`
}

// errMalformedBody: the body is not a JSON object.
var errMalformedBody = errors.New("ingest: the body is not a JSON object")

// DecodeBatch reads a request body: a JSON object whose only field, events, is an array of 1 to
// MaxEvents values. It returns each event undecoded, so each is decoded and refused on its own
// (DecodeEvent). A body that is not a JSON object is errMalformedBody; one of the wrong shape a
// command.Error of code invalid_input.
func DecodeBatch(body []byte) ([]json.RawMessage, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil || top == nil {
		return nil, errMalformedBody
	}
	for k := range top {
		if k != "events" {
			return nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("body.%s: no such field; the body is {\"events\": [...]}", k))
		}
	}
	raw, ok := top["events"]
	var events []json.RawMessage
	if !ok || json.Unmarshal(raw, &events) != nil || events == nil {
		return nil, command.Invalid(command.CodeInvalidInput, "body.events: required, an array of events")
	}
	if len(events) == 0 || len(events) > MaxEvents {
		return nil, command.Invalid(command.CodeInvalidInput, fmt.Sprintf("body.events: 1 to %d events, not %d", MaxEvents, len(events)))
	}
	return events, nil
}

// EventID is the id an undecoded event gives itself, for the result of an event that cannot be
// decoded: "" when it has none that is a string.
func EventID(raw json.RawMessage) string {
	var e struct {
		ID json.RawMessage `json:"id"`
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	var id string
	if json.Unmarshal(e.ID, &id) != nil {
		return ""
	}
	return id
}

// DecodeEvent decodes and validates one event of a batch. A refusal is a command.Error of code
// invalid_input naming the field.
func DecodeEvent(raw json.RawMessage) (ProductEvent, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var e ProductEvent
	if err := dec.Decode(&e); err != nil {
		return ProductEvent{}, command.Invalid(command.CodeInvalidInput, "the event is not an object of the event's fields: "+decodeReason(err))
	}
	if err := e.Validate(); err != nil {
		return ProductEvent{}, err
	}
	return e, nil
}

// decodeReason says why json could not decode an event, without echoing its values.
func decodeReason(err error) string {
	if te, ok := errors.AsType[*json.UnmarshalTypeError](err); ok {
		return fmt.Sprintf("%s must be %s", te.Field, te.Type.String())
	}
	if _, ok := errors.AsType[*json.SyntaxError](err); ok {
		return "not valid JSON"
	}
	msg := err.Error()
	if field, ok := strings.CutPrefix(msg, "json: unknown field "); ok {
		return "no such field " + field
	}
	return "a value of the wrong type (occurredAt is an RFC 3339 time)"
}

// Validate checks the event's rules, the first broken one reported with its field.
func (e *ProductEvent) Validate() error {
	invalid := func(field, reason string) error {
		return command.Invalid(command.CodeInvalidInput, field+": "+reason)
	}
	switch {
	case !validText(e.ID, 1, MaxID):
		return invalid("id", fmt.Sprintf("1 to %d characters, no control characters", MaxID))
	case !typePattern.MatchString(e.Type):
		return invalid("type", "a built-in type or a custom one: a lower-case letter, then up to 63 lower-case letters, digits, _ and .")
	case e.OccurredAt.IsZero():
		return invalid("occurredAt", "required, an RFC 3339 time")
	case !validText(e.User.ExternalID, 1, MaxID):
		return invalid("user.externalId", fmt.Sprintf("required, 1 to %d characters, no control characters", MaxID))
	case !validEmail(e.User.Email):
		return invalid("user.email", "required, one bare email address such as ada@example.com, no display name")
	case !validText(e.User.Name, 0, MaxName):
		return invalid("user.name", fmt.Sprintf("at most %d characters, no control characters", MaxName))
	}
	if o := e.Organisation; o != nil {
		switch {
		case !validText(o.Name, 0, MaxName):
			return invalid("organisation.name", fmt.Sprintf("at most %d characters, no control characters", MaxName))
		case !validDomain(o.Domain):
			return invalid("organisation.domain", "a web domain such as example.com")
		case !validCountry(o.Country):
			return invalid("organisation.country", "an assigned ISO 3166-1 alpha-2 code in capitals, such as CH")
		case strings.TrimSpace(o.Name) == "" && o.Domain == "":
			return invalid("organisation", "give its name or its domain, or leave it out")
		}
	}
	if len(e.Properties) > 0 {
		if reason := propertiesProblem(e.Properties); reason != "" {
			return invalid("properties", reason)
		}
	}
	return nil
}

// validText reports whether s is valid UTF-8 of min to max characters without control characters.
func validText(s string, minChars, maxChars int) bool {
	n := utf8.RuneCountInString(s)
	if !utf8.ValidString(s) || n < minChars || n > maxChars {
		return false
	}
	return !strings.ContainsFunc(s, unicode.IsControl)
}

// validEmail reports whether s is one email address of at most MaxEmail characters, as contact's
// rule for an address has it (contact.NormaliseEmail, docs/SPEC.md R-3.3.2), sent without surrounding
// spaces.
func validEmail(s string) bool {
	if !validText(s, 3, MaxEmail) || strings.TrimSpace(s) != s {
		return false
	}
	_, err := contact.NormaliseEmail(s)
	return err == nil
}

// validDomain reports whether s is empty or a domain as contact's rule for an organisation's domain
// has it (contact.NormaliseDomain, docs/SPEC.md R-3.3.3), sent as the bare domain: not a web address
// (no scheme, path, query or fragment) and without surrounding spaces.
func validDomain(s string) bool {
	if s == "" {
		return true
	}
	if !validText(s, 1, MaxDomain) || strings.TrimSpace(s) != s || strings.ContainsAny(s, "/?#") {
		return false
	}
	_, err := contact.NormaliseDomain(s)
	return err == nil
}

// validCountry reports whether s is empty or an assigned ISO 3166-1 alpha-2 code in capitals, from the
// list the outreach rules read (contact.NormaliseCountry).
func validCountry(s string) bool {
	if s == "" {
		return true
	}
	c, err := contact.NormaliseCountry(s)
	return err == nil && c == s
}
