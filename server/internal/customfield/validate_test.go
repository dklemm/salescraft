package customfield_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/money"
)

// def is a workspace-wide deal field of the type, with options a, b (archived) and c for the select
// types.
func def(key string, typ customfield.Type) customfield.Def {
	d := customfield.Def{ID: uuid.Must(uuid.NewV7()), EntityType: customfield.EntityDeal, Key: key, Type: typ}
	if typ.Select() {
		d.Options = []customfield.Option{{Key: "a", Label: "A"}, {Key: "b", Label: "B", Archived: true}, {Key: "c", Label: "C"}}
	}
	return d
}

// Each type's values, as JSON, and what they normalise to (docs/SPEC.md R-3.8.6): golden cases.
func TestNormaliseGolden(t *testing.T) {
	ref := uuid.Must(uuid.NewV7())
	for _, c := range []struct {
		typ  customfield.Type
		raw  string
		want any
	}{
		{customfield.TypeText, `"  Acme  "`, "Acme"},
		{customfield.TypeText, `"   "`, nil},
		{customfield.TypeText, `"` + strings.Repeat("é", customfield.MaxText) + `"`, strings.Repeat("é", customfield.MaxText)},
		{customfield.TypeLongText, `"line one\nline two"`, "line one\nline two"},
		{customfield.TypeNumber, `"12.50"`, "12.50"},
		{customfield.TypeNumber, `"-0.5"`, "-0.5"},
		{customfield.TypeNumber, `"007"`, "7"},
		{customfield.TypeMoney, `{"amountMinor": 1230, "currency": "EUR"}`, money.Amount{Minor: 1230, Currency: "EUR"}},
		{customfield.TypeMoney, `{"currency": "JPY", "amountMinor": -5}`, money.Amount{Minor: -5, Currency: "JPY"}},
		{customfield.TypeDate, `"2026-02-28"`, "2026-02-28"},
		{customfield.TypeBoolean, `false`, false},
		{customfield.TypeBoolean, `true`, true},
		{customfield.TypeSingleSelect, `"c"`, "c"},
		{customfield.TypeMultiSelect, `["c", "a", "c"]`, []string{"a", "c"}},
		{customfield.TypeMultiSelect, `[]`, nil},
		{customfield.TypeURL, `" https://example.com/a?b=c "`, "https://example.com/a?b=c"},
		{customfield.TypeURL, `"HTTP://example.com"`, "HTTP://example.com"},
		// R-3.8.6: at most 2 048 characters, counted in characters, not bytes.
		{
			customfield.TypeURL, `"https://example.ch/` + strings.Repeat("ü", customfield.MaxURL-len("https://example.ch/")) + `"`,
			"https://example.ch/" + strings.Repeat("ü", customfield.MaxURL-len("https://example.ch/")),
		},
		{customfield.TypeURL, `"https://example.ch:8443/x"`, "https://example.ch:8443/x"},
		{customfield.TypePersonRef, `"` + ref.String() + `"`, ref},
		{customfield.TypeOrgRef, `"` + strings.ToUpper(ref.String()) + `"`, ref},
		{customfield.TypeMoney, `null`, nil},
	} {
		d := def("f", c.typ)
		got, reason := customfield.Normalise(&d, json.RawMessage(c.raw))
		if reason != "" {
			t.Errorf("%s %s: refused: %s", c.typ, c.raw, reason)
			continue
		}
		if g, w := mustJSON(t, got), mustJSON(t, c.want); g != w {
			t.Errorf("%s %s = %s, want %s", c.typ, c.raw, g, w)
		}
	}
}

// Values that are not values of their type are refused, each with a reason.
func TestNormaliseRefuses(t *testing.T) {
	for _, c := range []struct {
		typ customfield.Type
		raw string
	}{
		{customfield.TypeText, `12`},
		{customfield.TypeText, `"` + strings.Repeat("a", customfield.MaxText+1) + `"`},
		{customfield.TypeLongText, `"` + strings.Repeat("a", customfield.MaxLongText+1) + `"`},
		{customfield.TypeNumber, `12.5`},
		{customfield.TypeNumber, `"1e3"`},
		{customfield.TypeNumber, `"1,5"`},
		{customfield.TypeNumber, `""`},
		{customfield.TypeNumber, `"99999999999999999999"`},
		{customfield.TypeMoney, `1230`},
		{customfield.TypeMoney, `{"amountMinor": 12.3, "currency": "EUR"}`},
		{customfield.TypeMoney, `{"amountMinor": "1230", "currency": "EUR"}`},
		{customfield.TypeMoney, `{"amountMinor": 1230, "currency": "eur"}`},
		{customfield.TypeMoney, `{"amountMinor": 1230, "currency": "XXX"}`},
		{customfield.TypeMoney, `{"amountMinor": 1230}`},
		{customfield.TypeMoney, `{"amountMinor": 1230, "currency": "EUR", "rate": 1}`},
		{customfield.TypeMoney, `{"amountMinor": 9223372036854775808, "currency": "EUR"}`},
		{customfield.TypeDate, `"2026-02-30"`},
		{customfield.TypeDate, `"28.02.2026"`},
		{customfield.TypeDate, `"2026-02-28T10:00:00Z"`},
		{customfield.TypeBoolean, `"true"`},
		{customfield.TypeBoolean, `1`},
		{customfield.TypeSingleSelect, `"x"`},
		{customfield.TypeSingleSelect, `"b"`},
		{customfield.TypeSingleSelect, `["a"]`},
		{customfield.TypeMultiSelect, `"a"`},
		{customfield.TypeMultiSelect, `["a", "x"]`},
		{customfield.TypeMultiSelect, `["a", "b"]`},
		{customfield.TypeMultiSelect, `[1]`},
		{customfield.TypeURL, `"ftp://example.com"`},
		{customfield.TypeURL, `"javascript:alert(1)"`},
		{customfield.TypeURL, `"example.com"`},
		{customfield.TypeURL, `"https://"`},
		{customfield.TypeURL, `"https://:443"`},
		{customfield.TypeURL, `"http://:80/x"`},
		{customfield.TypeURL, `"https://example.ch/` + strings.Repeat("ü", customfield.MaxURL-len("https://example.ch/")+1) + `"`},
		{customfield.TypeURL, `"https://exa mple.com"`},
		{customfield.TypeURL, `"https://example.com/` + strings.Repeat("a", customfield.MaxURL) + `"`},
		{customfield.TypePersonRef, `"abc"`},
		{customfield.TypePersonRef, `"00000000-0000-0000-0000-000000000000"`},
		{customfield.TypeOrgRef, `"urn:uuid:` + uuid.NewString() + `"`},
		{customfield.TypeOrgRef, `12`},
	} {
		d := def("f", c.typ)
		if got, reason := customfield.Normalise(&d, json.RawMessage(c.raw)); reason == "" {
			t.Errorf("%s %.60s accepted as %v", c.typ, c.raw, got)
		}
	}
}

// refs is the records reference fields may point to: the live ones.
type refs map[customfield.RefKind][]uuid.UUID

func (r refs) Missing(_ context.Context, kind customfield.RefKind, ids []uuid.UUID) ([]uuid.UUID, error) {
	var out []uuid.UUID
	for _, id := range ids {
		if !slices.Contains(r[kind], id) {
			out = append(out, id)
		}
	}
	return out, nil
}

// raw is values as a request carries them.
func raw(t *testing.T, values map[string]string) map[string]json.RawMessage {
	t.Helper()
	out := make(map[string]json.RawMessage, len(values))
	for k, v := range values {
		if !json.Valid([]byte(v)) {
			t.Fatalf("%s: %s is not JSON", k, v)
		}
		out[k] = json.RawMessage(v)
	}
	return out
}

// reasons are the keys and messages of a refusal, or fails the test when err is not one.
func reasons(t *testing.T, err error) map[string]string {
	t.Helper()
	invalid, ok := errors.AsType[*customfield.InvalidValuesError](err)
	if !ok {
		t.Fatalf("error = %v, want the values refused", err)
	}
	out := map[string]string{}
	for _, r := range invalid.Reasons {
		out[r.Key] = r.Message
	}
	return out
}

// Validate checks a record's values against its fields (docs/SPEC.md R-3.8.6): unknown keys, fields of another entity type
// or line, archived fields and required fields are refused, with every reason at once; the accepted
// values come back normalised.
func TestValidate(t *testing.T) {
	line, other := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	budget := def("budget", customfield.TypeMoney)
	budget.Required = true
	stage := def("tier", customfield.TypeSingleSelect)
	lineOnly := def("contract", customfield.TypeText)
	lineOnly.BusinessLine = &line
	otherLine := def("seats_wanted", customfield.TypeNumber)
	otherLine.BusinessLine = &other
	otherLine.Required = true // required, but not for records of line
	archived := def("legacy", customfield.TypeText)
	archived.Archived = true
	archived.Required = true // archived: no longer required
	personField := def("nickname", customfield.TypeText)
	personField.EntityType = customfield.EntityPerson
	personField.Required = true // another entity type: not required for deals
	champion := def("champion", customfield.TypePersonRef)
	defs := []customfield.Def{budget, stage, lineOnly, otherLine, archived, personField, champion}
	deal := customfield.Record{EntityType: customfield.EntityDeal, BusinessLine: &line}
	ctx := context.Background()
	person := uuid.Must(uuid.NewV7())
	live := refs{customfield.RefPerson: {person}}

	got, err := customfield.Validate(ctx, defs, deal, raw(t, map[string]string{
		"budget": `{"amountMinor": 500000, "currency": "CHF"}`, "tier": `"a"`, "contract": `"  Framework  "`,
		"champion": `"` + person.String() + `"`,
	}), customfield.ModeCreate, live)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"budget":{"amountMinor":500000,"currency":"CHF"},"champion":"` + person.String() + `","contract":"Framework","tier":"a"}`
	if g := mustJSON(t, got); g != want {
		t.Errorf("normalised %s, want %s", g, want)
	}

	// Every reason at once, sorted by key.
	_, err = customfield.Validate(ctx, defs, deal, raw(t, map[string]string{
		"nope": `1`, "seats_wanted": `"3"`, "legacy": `"x"`, "nickname": `"Bo"`, "tier": `"b"`, "contract": `7`,
		"champion": `"` + uuid.NewString() + `"`,
	}), customfield.ModeCreate, live)
	got2 := reasons(t, err)
	for key, part := range map[string]string{
		"nope": "no such field", "seats_wanted": "another business line", "legacy": "archived", "nickname": "no such field",
		"tier": "archived", "contract": "text field takes a string", "budget": "required", "champion": "no such person",
	} {
		if !strings.Contains(got2[key], part) {
			t.Errorf("%s: reason %q, want one with %q", key, got2[key], part)
		}
	}
	if len(got2) != 8 {
		t.Errorf("reasons %v, want 8", got2)
	}
	invalid, _ := errors.AsType[*customfield.InvalidValuesError](err)
	if !slices.IsSortedFunc(invalid.Reasons, func(a, b customfield.Reason) int { return strings.Compare(a.Key, b.Key) }) {
		t.Errorf("reasons not sorted by key: %v", invalid.Reasons)
	}
	if ce := invalid.Command(); !errors.Is(ce, command.Invalid(command.CodeInvalidInput, "")) || !strings.Contains(ce.Detail, "custom.budget: the field is required") {
		t.Errorf("as a command error: %v", ce)
	}

	// On update only the values given count; clearing a required field is refused, clearing another
	// is a nil value.
	got, err = customfield.Validate(ctx, defs, deal, raw(t, map[string]string{"tier": `null`, "contract": `""`}), customfield.ModeUpdate, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := got["tier"]; !ok || v != nil || got["contract"] != nil {
		t.Errorf("cleared values %v", got)
	}
	_, err = customfield.Validate(ctx, defs, deal, raw(t, map[string]string{"budget": `null`}), customfield.ModeUpdate, nil)
	if r := reasons(t, err); !strings.Contains(r["budget"], "required") {
		t.Errorf("clearing a required field: %v", r)
	}

	// On create, a cleared optional field is left out; a record of no line has only workspace-wide fields.
	got, err = customfield.Validate(ctx, defs, customfield.Record{EntityType: customfield.EntityDeal}, raw(t, map[string]string{
		"budget": `{"amountMinor": 1, "currency": "EUR"}`, "tier": `null`,
	}), customfield.ModeCreate, nil)
	if err != nil || len(got) != 1 {
		t.Errorf("create without the line: %v %v", got, err)
	}
	_, err = customfield.Validate(ctx, defs, customfield.Record{EntityType: customfield.EntityDeal}, raw(t, map[string]string{
		"budget": `{"amountMinor": 1, "currency": "EUR"}`, "contract": `"x"`,
	}), customfield.ModeUpdate, nil)
	if r := reasons(t, err); !strings.Contains(r["contract"], "another business line") {
		t.Errorf("a line field on a record of no line: %v", r)
	}

	// A reference to check needs Refs: without one it is the caller's bug, not the client's.
	_, err = customfield.Validate(ctx, defs, deal, raw(t, map[string]string{"champion": `"` + person.String() + `"`}), customfield.ModeUpdate, nil)
	if err == nil || errors.As(err, new(*customfield.InvalidValuesError)) {
		t.Errorf("a reference without Refs: %v", err)
	}
}

// A refusal lists at most 20 reasons in its detail and counts the rest; a key the client sent is
// shortened, so a long one does not fill the answer.
func TestInvalidValuesErrorIsBounded(t *testing.T) {
	values := map[string]string{}
	for i := range 30 {
		values[strings.Repeat("k", 100)+string(rune('a'+i%26))+string(rune('a'+i/26))] = `1`
	}
	_, err := customfield.Validate(context.Background(), nil, customfield.Record{EntityType: customfield.EntityPerson}, raw(t, values), customfield.ModeUpdate, nil)
	invalid, ok := errors.AsType[*customfield.InvalidValuesError](err)
	if !ok || len(invalid.Reasons) != 30 {
		t.Fatalf("error %v", err)
	}
	msg := invalid.Error()
	if !strings.HasSuffix(msg, "; and 10 more") || strings.Contains(msg, strings.Repeat("k", 65)) {
		t.Errorf("detail %q", msg)
	}
}

// A refs lookup that fails is a failure of the server, passed on with context.
func TestValidatePassesOnRefsFailure(t *testing.T) {
	d := def("org", customfield.TypeOrgRef)
	boom := errors.New("connection lost")
	_, err := customfield.Validate(context.Background(), []customfield.Def{d}, customfield.Record{EntityType: customfield.EntityDeal},
		raw(t, map[string]string{"org": `"` + uuid.NewString() + `"`}), customfield.ModeUpdate, failingRefs{boom})
	if !errors.Is(err, boom) {
		t.Errorf("error %v, want it to wrap %v", err, boom)
	}
}

type failingRefs struct{ err error }

func (f failingRefs) Missing(context.Context, customfield.RefKind, []uuid.UUID) ([]uuid.UUID, error) {
	return nil, f.err
}

// mustJSON is v as JSON.
func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
