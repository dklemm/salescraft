package workspace_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// The enum tags that publish the roles in the API contract list exactly command.Roles.
func TestRoleEnumsListTheRoles(t *testing.T) {
	want := make([]string, len(command.Roles))
	for i, r := range command.Roles {
		want[i] = string(r)
	}
	for _, typ := range []reflect.Type{reflect.TypeFor[workspace.Membership](), reflect.TypeFor[workspace.ChangeRoleInput](), reflect.TypeFor[workspace.ChangeInput]()} {
		f, ok := typ.FieldByName("Role")
		if !ok {
			t.Fatalf("%s has no Role field", typ)
		}
		if got := strings.Split(f.Tag.Get("enum"), ","); !slices.Equal(got, want) {
			t.Errorf("%s.Role enum = %v, want %v", typ, got, want)
		}
	}
}
