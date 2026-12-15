package ingest_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/ingest"
)

const validEvent = `{"id":"evt_1","type":"signup","occurredAt":"2026-12-15T10:00:00Z",` +
	`"user":{"externalId":"u_1","email":"ada@example.com","name":"Ada"},` +
	`"organisation":{"name":"Example","domain":"example.com","country":"CH"},"properties":{"plan":"pro","seats":3}}`

// withField is validEvent with one top-level field replaced (or added).
func withField(t *testing.T, field string, value any) json.RawMessage {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(validEvent), &m); err != nil {
		t.Fatal(err)
	}
	if value == nil {
		delete(m, field)
	} else {
		m[field] = value
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDecodeBatch(t *testing.T) {
	events, err := ingest.DecodeBatch([]byte(`{"events":[` + validEvent + `,{"id":3}]}`))
	if err != nil || len(events) != 2 {
		t.Fatalf("DecodeBatch = %d events, %v", len(events), err)
	}
	many := "[" + strings.TrimSuffix(strings.Repeat(validEvent+",", ingest.MaxEvents+1), ",") + "]"
	for name, body := range map[string]string{
		"no events field":     `{}`,
		"events not an array": `{"events":{}}`,
		"events null":         `{"events":null}`,
		"no events":           `{"events":[]}`,
		"too many events":     `{"events":` + many + `}`,
		"another field":       `{"events":[` + validEvent + `],"batch":1}`,
	} {
		_, err := ingest.DecodeBatch([]byte(body))
		var e *command.Error
		if !errors.As(err, &e) || e.Code != command.CodeInvalidInput {
			t.Errorf("%s: %v, want invalid_input", name, err)
		}
	}
	for _, body := range []string{``, `[]`, `"events"`, `{"events":[`, `null`} {
		if _, err := ingest.DecodeBatch([]byte(body)); err == nil || errors.As(err, new(*command.Error)) {
			t.Errorf("%q: %v, want a malformed body", body, err)
		}
	}
}

func TestDecodeEvent(t *testing.T) {
	e, err := ingest.DecodeEvent([]byte(validEvent))
	if err != nil {
		t.Fatalf("DecodeEvent: %v", err)
	}
	if e.ID != "evt_1" || e.Type != ingest.TypeSignup || e.User.Email != "ada@example.com" || e.Organisation.Country != "CH" {
		t.Errorf("decoded %+v", e)
	}
	// What jsonb stores is accepted: a pair of surrogate escapes, escaped quotes and backslashes before
	// a "u", and exponents that written out in full fit in 16 KiB.
	for _, props := range []string{`{"a":"\ud83d\ude00"}`, `{"a":"\\u0000"}`, `{"a\"":"\"\\"}`, `{"a":[1e1000,1e-1000,1.5E+3]}`, `{"a":"\u0001"}`} {
		if _, pErr := ingest.DecodeEvent(withField(t, "properties", json.RawMessage(props))); pErr != nil {
			t.Errorf("properties %s: %v", props, pErr)
		}
	}
	// Properties are kept as sent: numbers keep their digits.
	big, err := ingest.DecodeEvent(withField(t, "properties", json.RawMessage(`{"n":12345678901234567890}`)))
	if err != nil || !strings.Contains(string(big.Properties), "12345678901234567890") {
		t.Errorf("properties %s, %v", big.Properties, err)
	}
	if out, mErr := json.Marshal(ingest.ProductEvent{}.Properties); mErr != nil || string(out) != "{}" {
		t.Errorf("no properties encode as %s (%v), want {}", out, mErr)
	}
	for name, org := range map[string]map[string]any{
		"an assigned country":         {"name": "X", "country": "CH"},
		"a domain in capitals":        {"domain": "Example.COM"},
		"a www. domain":               {"domain": "www.example.com"},
		"an internationalised domain": {"domain": "bücher.example"},
	} {
		if _, oErr := ingest.DecodeEvent(withField(t, "organisation", org)); oErr != nil {
			t.Errorf("%s: %v", name, oErr)
		}
	}
	if _, uErr := ingest.DecodeEvent(withField(t, "user", map[string]any{"externalId": "u_1", "email": "Ada@Example.com"})); uErr != nil {
		t.Errorf("an address in capitals: %v", uErr)
	}
	custom, err := ingest.DecodeEvent(withField(t, "type", "feature.used_v2"))
	if err != nil || custom.Type != "feature.used_v2" {
		t.Errorf("a custom type: %v", err)
	}
	user := func(fields map[string]any) map[string]any {
		u := map[string]any{"externalId": "u_1", "email": "ada@example.com"}
		for k, v := range fields {
			if v == nil {
				delete(u, k)
			} else {
				u[k] = v
			}
		}
		return u
	}
	for name, tt := range map[string]struct {
		raw   json.RawMessage
		field string
	}{
		"no id":                               {withField(t, "id", nil), "id"},
		"empty id":                            {withField(t, "id", ""), "id"},
		"long id":                             {withField(t, "id", strings.Repeat("a", 201)), "id"},
		"id with a newline":                   {withField(t, "id", "a\nb"), "id"},
		"id a number":                         {withField(t, "id", 7), "id"},
		"type upper case":                     {withField(t, "type", "Signup"), "type"},
		"type too long":                       {withField(t, "type", "a"+strings.Repeat("b", 64)), "type"},
		"no type":                             {withField(t, "type", nil), "type"},
		"no occurredAt":                       {withField(t, "occurredAt", nil), "occurredAt"},
		"occurredAt not a time":               {withField(t, "occurredAt", "yesterday"), "occurredAt"},
		"no user":                             {withField(t, "user", nil), "user.externalId"},
		"no external id":                      {withField(t, "user", user(map[string]any{"externalId": nil})), "user.externalId"},
		"no email":                            {withField(t, "user", user(map[string]any{"email": nil})), "user.email"},
		"email with a name":                   {withField(t, "user", user(map[string]any{"email": "Ada <ada@example.com>"})), "user.email"},
		"two emails":                          {withField(t, "user", user(map[string]any{"email": "a@example.com, b@example.com"})), "user.email"},
		"name too long":                       {withField(t, "user", user(map[string]any{"name": strings.Repeat("n", 201)})), "user.name"},
		"unknown user field":                  {withField(t, "user", user(map[string]any{"phone": "1"})), "phone"},
		"organisation empty":                  {withField(t, "organisation", map[string]any{}), "organisation"},
		"organisation country":                {withField(t, "organisation", map[string]any{"name": "X", "country": "che"}), "organisation.country"},
		"organisation domain":                 {withField(t, "organisation", map[string]any{"domain": "https://x.com/"}), "organisation.domain"},
		"organisation domain with a query":    {withField(t, "organisation", map[string]any{"domain": "example.com?ref=x"}), "organisation.domain"},
		"organisation domain with a fragment": {withField(t, "organisation", map[string]any{"domain": "example.com#top"}), "organisation.domain"},
		// The address, domain and country rules are contact's (docs/SPEC.md R-3.3.2, R-3.3.3, R-3.10.4).
		"email without a dot":        {withField(t, "user", user(map[string]any{"email": "ada@localhost"})), "user.email"},
		"email with spaces around":   {withField(t, "user", user(map[string]any{"email": " ada@example.com"})), "user.email"},
		"domain of one label":        {withField(t, "organisation", map[string]any{"domain": "localhost"}), "organisation.domain"},
		"domain an IP address":       {withField(t, "organisation", map[string]any{"domain": "1.2.3.4"}), "organisation.domain"},
		"domain with an empty label": {withField(t, "organisation", map[string]any{"domain": "a..b"}), "organisation.domain"},
		"domain with outer hyphens":  {withField(t, "organisation", map[string]any{"domain": "-x-"}), "organisation.domain"},
		"domain with a port":         {withField(t, "organisation", map[string]any{"domain": "example.com:8080"}), "organisation.domain"},
		"country not assigned":       {withField(t, "organisation", map[string]any{"name": "X", "country": "ZZ"}), "organisation.country"},
		"country a region":           {withField(t, "organisation", map[string]any{"name": "X", "country": "EU"}), "organisation.country"},
		"country in lower case":      {withField(t, "organisation", map[string]any{"name": "X", "country": "ch"}), "organisation.country"},
		"properties not object":      {withField(t, "properties", []int{1}), "properties"},
		"properties too large":       {withField(t, "properties", map[string]string{"x": strings.Repeat("a", 16<<10)}), "properties"},
		"unknown field":              {withField(t, "source", "web"), "source"},
		"not an object":              {json.RawMessage(`"event"`), "not an object"},
		"properties a string":        {withField(t, "properties", "plan=pro"), "properties"},
		// What jsonb cannot store (review finding server-store#1): \u0000, an unpaired surrogate, and
		// numbers that written out in full exceed 16 KiB.
		"properties with a \\u0000 value":     {withField(t, "properties", json.RawMessage(`{"a":"x\u0000"}`)), "properties"},
		"properties with a \\u0000 key":       {withField(t, "properties", json.RawMessage(`{"\u0000":1}`)), "properties"},
		"properties with a lone surrogate":    {withField(t, "properties", json.RawMessage(`{"a":"\ud800"}`)), "properties"},
		"properties with a lone low half":     {withField(t, "properties", json.RawMessage(`{"a":"\udc00x"}`)), "properties"},
		"properties with huge exponents":      {withField(t, "properties", json.RawMessage(`{"a":[`+strings.TrimSuffix(strings.Repeat("1e1000,", 17), ",")+`]}`)), "properties"},
		"properties with a tiny exponent":     {withField(t, "properties", json.RawMessage(`{"a":1e-16500}`)), "properties"},
		"properties with an endless exponent": {withField(t, "properties", json.RawMessage(`{"a":1e99999999999999999999}`)), "properties"},
		"organisation not a map":              {withField(t, "organisation", "Example"), "organisation"},
	} {
		_, err := ingest.DecodeEvent(tt.raw)
		var e *command.Error
		if !errors.As(err, &e) || e.Code != command.CodeInvalidInput || !strings.Contains(e.Detail, tt.field) {
			t.Errorf("%s: %v, want invalid_input naming %s", name, err, tt.field)
		}
	}
}

func TestEventID(t *testing.T) {
	for raw, want := range map[string]string{
		`{"id":"e1","type":1}`: "e1",
		`{"id":7}`:             "",
		`[]`:                   "",
		`{}`:                   "",
	} {
		if got := ingest.EventID(json.RawMessage(raw)); got != want {
			t.Errorf("EventID(%s) = %q, want %q", raw, got, want)
		}
	}
}

// The body decoder never panics; what it accepts is 1 to MaxEvents events, each of which decodes or
// is refused as invalid_input, and an accepted event survives encoding and decoding again unchanged.
func FuzzDecodeBatch(f *testing.F) {
	f.Add([]byte(`{"events":[` + validEvent + `]}`))
	f.Add([]byte(`{"events":[{"id":"x","type":"usage","occurredAt":"2026-01-01T00:00:00+01:00","user":{"externalId":"1","email":"a@b.co"},"properties":null}]}`))
	f.Add([]byte(`{"events":[1,"a",null,{}]}`))
	f.Add([]byte(`{"events":[{"organisation":{"name":"\u0000"}}]}`))
	f.Fuzz(func(t *testing.T, body []byte) {
		events, err := ingest.DecodeBatch(body)
		if err != nil {
			return
		}
		if len(events) == 0 || len(events) > ingest.MaxEvents {
			t.Fatalf("accepted %d events", len(events))
		}
		for _, raw := range events {
			_ = ingest.EventID(raw)
			e, err := ingest.DecodeEvent(raw)
			if err != nil {
				var ce *command.Error
				if !errors.As(err, &ce) || ce.Code != command.CodeInvalidInput {
					t.Fatalf("refused with %v", err)
				}
				continue
			}
			again, err := json.Marshal(e)
			if err != nil {
				t.Fatalf("encode an accepted event: %v", err)
			}
			back, err := ingest.DecodeEvent(again)
			if err != nil {
				t.Fatalf("an accepted event %s refused once encoded again: %v", again, err)
			}
			if fmt.Sprint(back.ID, back.Type, back.User, back.OccurredAt.Equal(e.OccurredAt)) != fmt.Sprint(e.ID, e.Type, e.User, true) {
				t.Fatalf("round trip changed the event: %+v -> %+v", e, back)
			}
		}
	})
}
