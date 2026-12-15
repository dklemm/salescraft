package contact_test

import (
	"reflect"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/contact"
)

// fieldsPattern is the compiled pattern tag of an input type's Fields, which the contract publishes for
// each item.
func fieldsPattern(t *testing.T, typ reflect.Type) *regexp.Regexp {
	t.Helper()
	f, ok := typ.FieldByName("Fields")
	if !ok || f.Tag.Get("pattern") == "" {
		t.Fatalf("%s.Fields has no pattern tag", typ.Name())
	}
	return regexp.MustCompile(f.Tag.Get("pattern"))
}

// Property: the contract's pattern for a merge's fields takes exactly the field names the server takes
// (docs/SPEC.md R-3.3.8), for people and for organisations, so neither can drift from the other.
func TestMergeFieldsPatternIsWhatTheServerTakes(t *testing.T) {
	people := fieldsPattern(t, reflect.TypeFor[contact.MergePeopleInput]())
	orgs := fieldsPattern(t, reflect.TypeFor[contact.MergeOrganisationsInput]())
	a, b := uuid.New(), uuid.New()
	known := []string{
		"name", "title", "country", "ownerId", "address", "size", "industry", "emails", "Name", "custom.", "custom.a",
		"custom.referrer_2", "custom.A", "custom.1a", "custom.a-b", "custom.a.b", " name", "name ", "xname", "custom.a\n",
	}
	rapid.Check(t, func(rt *rapid.T) {
		f := rapid.OneOf(
			rapid.SampledFrom(known),
			rapid.StringMatching(`custom\.[a-z0-9_A-Z.-]{0,66}`),
			rapid.String(),
		).Draw(rt, "field")
		personErr := contact.MergePeopleInput{SurvivorID: a, MergedID: b, Fields: []string{f}}.Validate()
		if people.MatchString(f) != (personErr == nil) {
			rt.Errorf("person field %q: pattern matches %v, server error %v", f, people.MatchString(f), personErr)
		}
		orgErr := contact.MergeOrganisationsInput{SurvivorID: a, MergedID: b, Fields: []string{f}}.Validate()
		if orgs.MatchString(f) != (orgErr == nil) {
			rt.Errorf("organisation field %q: pattern matches %v, server error %v", f, orgs.MatchString(f), orgErr)
		}
	})
}
