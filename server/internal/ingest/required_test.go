package ingest_test

import (
	"encoding/json"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/customfield"
	"github.com/chaordic-io/crm/server/internal/ingest"
	"github.com/chaordic-io/crm/server/internal/lead"
)

// docs/SPEC.md R-3.10.6 (docs/assumptions/inbound.md#a146): a product event cannot fill the
// workspace's required person and organisation fields, so ingest creates the person and the
// organisation without them; they stay required of people and agents (person.create still refuses
// one without them). Before this, every such event was refused as invalid_input.
func TestRecordCreatesPeopleWithoutRequiredFields(t *testing.T) {
	cmds := append(contact.Commands(), lead.Commands()...)
	cmds = append(cmds, customfield.Commands()...)
	e := newEnvWith(t, append(cmds, ingest.Record))
	tn := e.newTenant(t)
	k := e.newKey(t, tn)
	for _, entity := range []customfield.EntityType{customfield.EntityPerson, customfield.EntityOrganisation} {
		mustRun[customfield.CustomField](t, e, tn.owner, "custom_field.create", customfield.CreateCustomFieldInput{
			EntityType: entity, Key: "tier", Label: "Tier", Type: customfield.TypeText, Required: true,
		})
	}

	ev := productEvent("e1", "signup", "u_1", "ada@example.com")
	ev.Organisation = &ingest.ProductOrganisation{Name: "Example AG", Domain: "example.com"}
	out := e.mustRecord(t, tn, k.ID, &ev)
	var custom json.RawMessage
	e.scan(t, tn.ws, "SELECT custom FROM people WHERE id = $1", []any{out.PersonID}, &custom)
	if string(custom) != "{}" {
		t.Errorf("the person's custom values %s, want none", custom)
	}
	if n := e.count(t, tn.ws, "SELECT count(*) FROM organisations WHERE custom = '{}'"); n != 1 {
		t.Errorf("%d organisations without custom values, want the event's", n)
	}

	_, err := e.run(tn.owner, "person.create", contact.CreatePersonInput{Name: "Bob"})
	wantCode(t, err, command.CodeInvalidInput)
	_, err = e.run(tn.owner, "organisation.create", contact.CreateOrganisationInput{Name: "Other AG"})
	wantCode(t, err, command.CodeInvalidInput)
}
