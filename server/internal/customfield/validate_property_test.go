package customfield_test

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/money"
)

// validRaw draws a value of the field's type as a client would send it.
func validRaw(t *rapid.T, d *customfield.Def) json.RawMessage {
	var v any
	switch d.Type {
	case customfield.TypeText:
		v = rapid.StringN(1, customfield.MaxText, -1).Draw(t, "text")
	case customfield.TypeLongText:
		v = rapid.StringN(1, 2000, -1).Draw(t, "long text")
	case customfield.TypeNumber:
		dec, err := money.NewDecimal(rapid.Int64().Draw(t, "coef"), rapid.IntRange(0, money.MaxScale).Draw(t, "scale"))
		if err != nil {
			t.Fatal(err)
		}
		v = dec.String()
	case customfield.TypeMoney:
		currencies := money.Currencies()
		v = money.Amount{Minor: rapid.Int64().Draw(t, "minor"), Currency: rapid.SampledFrom(currencies).Draw(t, "currency").Code}
	case customfield.TypeDate:
		day := rapid.IntRange(0, 9998*365).Draw(t, "day")
		v = time.Date(1, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, day).Format(time.DateOnly)
	case customfield.TypeBoolean:
		v = rapid.Bool().Draw(t, "bool")
	case customfield.TypeSingleSelect:
		v = rapid.SampledFrom([]string{"a", "c"}).Draw(t, "option")
	case customfield.TypeMultiSelect:
		v = rapid.SliceOfN(rapid.SampledFrom([]string{"a", "c"}), 1, 5).Draw(t, "options")
	case customfield.TypeURL:
		host := rapid.StringMatching(`[a-z][a-z0-9-]{0,20}\.[a-z]{2,6}`).Draw(t, "host")
		path := rapid.StringMatching(`(/[A-Za-z0-9._~-]{0,12}){0,4}(\?[a-z]=[0-9]{1,4})?`).Draw(t, "path")
		v = rapid.SampledFrom([]string{"http", "https"}).Draw(t, "scheme") + "://" + host + path
	case customfield.TypePersonRef, customfield.TypeOrgRef:
		v = uuid.Must(uuid.NewV7()).String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// jsonKind is the kind of a JSON value: its first byte, with the digits and minus as one.
func jsonKind(raw json.RawMessage) byte {
	switch c := raw[0]; c {
	case '"', '{', '[', 't', 'f', 'n':
		if c == 'f' {
			return 't'
		}
		return c
	default:
		return '0'
	}
}

// Valid values survive a round trip: the normal form of a value reads back as itself (docs/proposals/
// crm-core.md §3.2).
func TestNormaliseRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		typ := rapid.SampledFrom(customfield.Types).Draw(t, "type")
		d := def("f", typ)
		raw := validRaw(t, &d)
		v1, reason := customfield.Normalise(&d, raw)
		if reason != "" {
			t.Fatalf("%s %s refused: %s", typ, raw, reason)
		}
		if v1 == nil {
			return // a blank text clears the field
		}
		again, err := json.Marshal(v1)
		if err != nil {
			t.Fatal(err)
		}
		v2, reason := customfield.Normalise(&d, again)
		if reason != "" {
			t.Fatalf("%s: the normal form %s refused: %s", typ, again, reason)
		}
		b, err := json.Marshal(v2)
		if err != nil || !bytes.Equal(b, again) {
			t.Fatalf("%s: %s normalised to %s, then to %s", typ, raw, again, b)
		}
	})
}

// Any change of a valid value's JSON kind (a string for a number, a list for a text, ...) is refused.
func TestNormaliseRefusesOtherKinds(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		typ := rapid.SampledFrom(customfield.Types).Draw(t, "type")
		d := def("f", typ)
		raw := validRaw(t, &d)
		mutations := []json.RawMessage{
			json.RawMessage(strconv.Itoa(rapid.Int().Draw(t, "number"))),
			json.RawMessage(strconv.FormatBool(rapid.Bool().Draw(t, "bool"))),
			json.RawMessage(strconv.Quote(rapid.String().Draw(t, "string"))),
			json.RawMessage("[" + string(raw) + "]"),
			json.RawMessage(`{"value":` + string(raw) + `}`),
		}
		var others []json.RawMessage
		for _, m := range mutations {
			if jsonKind(m) != jsonKind(raw) {
				others = append(others, m)
			}
		}
		m := rapid.SampledFrom(others).Draw(t, "mutation")
		if v, reason := customfield.Normalise(&d, m); reason == "" {
			t.Fatalf("%s: %s (from %s) accepted as %v", typ, m, raw, v)
		}
	})
}

// Normalise reads any JSON without failing: a value, or a reason, for every type.
func FuzzNormalise(f *testing.F) {
	for _, s := range []string{`"x"`, `12`, `"12.5"`, `{"amountMinor":1,"currency":"EUR"}`, `["a","c"]`, `true`, `null`, `"2026-01-01"`, `"https://a.example"`, `{}`, `[]`} {
		for i := range customfield.Types {
			f.Add(i, s)
		}
	}
	f.Fuzz(func(t *testing.T, typeIndex int, s string) {
		if !json.Valid([]byte(s)) {
			return
		}
		d := def("f", customfield.Types[uint(typeIndex)%uint(len(customfield.Types))])
		v, reason := customfield.Normalise(&d, json.RawMessage(s))
		if reason != "" && v != nil {
			t.Fatalf("%s %s: both a value %v and a reason %s", d.Type, s, v, reason)
		}
		if reason == "" && v != nil {
			if _, err := json.Marshal(v); err != nil {
				t.Fatalf("%s %s: the value %v does not marshal: %v", d.Type, s, v, err)
			}
		}
	})
}
