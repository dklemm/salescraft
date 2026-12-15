package capture

import (
	"reflect"
	"strconv"
	"testing"
)

// The limits Validate checks are the ones the published schema gives (maxLength): one rule, never two
// copies that disagree (docs/SPEC.md R-3.9.3).
func TestValidateLimitsMatchTheSchema(t *testing.T) {
	for _, tt := range []struct {
		typ    reflect.Type
		limits map[string]int
	}{
		{reflect.TypeFor[SubmitPerson](), map[string]int{"Name": maxName, "FirstName": maxNamePart, "LastName": maxNamePart, "Title": maxName, "Phone": maxPhone}},
		{reflect.TypeFor[SubmitOrganisation](), map[string]int{"Name": maxName}},
		{reflect.TypeFor[SubmitAttribution](), map[string]int{
			"UTMSource": maxUTM, "UTMMedium": maxUTM, "UTMCampaign": maxUTM, "UTMTerm": maxUTM, "UTMContent": maxUTM, "PageURL": maxURL, "Referrer": maxURL,
		}},
		{reflect.TypeFor[SubmitConsent](), map[string]int{"Wording": MaxWording, "SourceURL": maxURL}},
	} {
		for name, limit := range tt.limits {
			f, ok := tt.typ.FieldByName(name)
			if !ok {
				t.Fatalf("%s has no field %s", tt.typ.Name(), name)
			}
			if got, err := strconv.Atoi(f.Tag.Get("maxLength")); err != nil || got != limit {
				t.Errorf("%s.%s: maxLength %q, Validate checks %d", tt.typ.Name(), name, f.Tag.Get("maxLength"), limit)
			}
		}
	}
}
