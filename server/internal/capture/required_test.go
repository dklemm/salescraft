package capture_test

import (
	"encoding/json"
	"testing"

	"github.com/chaordic-io/crm/server/internal/capture"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
)

// docs/SPEC.md R-3.9.3 (docs/assumptions/inbound.md#a146): a capture form cannot fill the workspace's
// required person and organisation fields, so capture.submit creates the person and the organisation
// without them; they stay required of people and agents (person.create still refuses one without
// them). Before this, every such submission was refused as invalid_input.
func TestSubmitCreatesPeopleWithoutRequiredFields(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	_, actor := e.newToken(t, &c, c.line, false)
	for _, entity := range []customfield.EntityType{customfield.EntityPerson, customfield.EntityOrganisation} {
		mustRun[customfield.CustomField](t, e, c.owner, "custom_field.create", customfield.CreateCustomFieldInput{
			EntityType: entity, Key: "tier", Label: "Tier", Type: customfield.TypeText, Required: true,
		})
	}
	out := mustRun[capture.Captured](t, e, actor, capture.SubmitCommand, capture.SubmitCaptureInput{
		BusinessLineID: c.line,
		Person:         &capture.SubmitPerson{Email: "ann@example.com", FirstName: "Ann"},
		Organisation:   &capture.SubmitOrganisation{Name: "Example AG", Domain: "example.com"},
	})
	if out.PersonID == nil || out.OrganisationID == nil {
		t.Fatalf("captured %+v", out)
	}
	for table, id := range map[string]any{"people": *out.PersonID, "organisations": *out.OrganisationID} {
		var custom json.RawMessage
		e.query(t, c.ws, "SELECT custom FROM "+table+" WHERE id = $1", []any{id}, &custom)
		if string(custom) != "{}" {
			t.Errorf("%s: custom values %s, want none", table, custom)
		}
	}
	_, err := e.run(c.owner, "person.create", contact.CreatePersonInput{Name: "Bob"})
	wantError(t, err, command.Invalid(command.CodeInvalidInput, ""))
}
