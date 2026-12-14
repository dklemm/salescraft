package contact_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/contact"
)

// enumTags returns the enum tag of every field of the types whose JSON name is name.
func enumTags(name string, types ...reflect.Type) map[string]string {
	tags := map[string]string{}
	for _, typ := range types {
		for f := range typ.Fields() {
			if strings.Split(f.Tag.Get("json"), ",")[0] == name {
				tags[typ.Name()+"."+f.Name] = f.Tag.Get("enum")
			}
		}
	}
	return tags
}

// The size fields offer exactly contact.Sizes; an update also offers "", which clears it.
func TestSizeEnumTagsAreSizes(t *testing.T) {
	sizes := strings.Join(contact.Sizes, ",")
	want := map[string]string{
		"Organisation.Size":            sizes,
		"CreateOrganisationInput.Size": sizes,
		"UpdateOrganisationInput.Size": "," + sizes,
	}
	got := enumTags("size", reflect.TypeFor[contact.Organisation](), reflect.TypeFor[contact.CreateOrganisationInput](),
		reflect.TypeFor[contact.UpdateOrganisationInput]())
	if !reflect.DeepEqual(got, want) {
		t.Errorf("size enums %v, want %v", got, want)
	}
}

// The contact basis fields offer exactly contact.Bases.
func TestBasisEnumTagsAreBases(t *testing.T) {
	names := make([]string, len(contact.Bases))
	for i, b := range contact.Bases {
		names[i] = string(b)
	}
	got := enumTags("contactBasis", reflect.TypeFor[contact.Relationship](), reflect.TypeFor[contact.CreateRelationshipInput](),
		reflect.TypeFor[contact.UpdateRelationshipInput]())
	if len(got) != 3 {
		t.Errorf("%d contactBasis fields, want 3", len(got))
	}
	for field, tag := range got {
		if tag != strings.Join(names, ",") {
			t.Errorf("%s enum %q, want %q", field, tag, strings.Join(names, ","))
		}
	}
}
