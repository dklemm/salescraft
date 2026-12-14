package command_test

import (
	"testing"

	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// The roles of docs/SPEC.md §2 are valid, and nothing else is.
func TestRoleValid(t *testing.T) {
	for _, r := range []command.Role{command.RoleOwner, command.RoleAdmin, command.RoleMember} {
		if !r.Valid() {
			t.Errorf("%q is not valid", r)
		}
	}
	rapid.Check(t, func(t *rapid.T) {
		r := command.Role(rapid.String().Draw(t, "role"))
		want := r == command.RoleOwner || r == command.RoleAdmin || r == command.RoleMember
		if r.Valid() != want {
			t.Fatalf("Role(%q).Valid() = %v, want %v", r, r.Valid(), want)
		}
	})
}
