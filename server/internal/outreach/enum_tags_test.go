package outreach_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/outreach"
)

// join is the values as an enum tag lists them.
func join[S ~string](values []S) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return strings.Join(out, ",")
}

// enumTag is the enum tag of the struct field.
func enumTag[T any](field string) string {
	f, ok := reflect.TypeFor[T]().FieldByName(field)
	if !ok {
		panic("no field " + field)
	}
	return f.Tag.Get("enum")
}

// The contract's enums are exactly the Go sets they stand for, so a new channel, basis, status,
// jurisdiction or source reaches the API contract and the generated clients (make gen) or fails here.
func TestEnumTagsAreTheGoSets(t *testing.T) {
	channels, bases, statuses := join(command.Channels), join(contact.Bases), join(contact.Statuses)
	jurisdictions := join(outreach.Jurisdictions)
	for field, tag := range map[string][2]string{ // the tag, then the set
		"Rule.Source":                {enumTag[outreach.Rule]("Source"), join(outreach.RuleSources)},
		"Rule.Jurisdiction":          {enumTag[outreach.Rule]("Jurisdiction"), jurisdictions},
		"Rule.Channels":              {enumTag[outreach.Rule]("Channels"), channels},
		"Rule.Bases":                 {enumTag[outreach.Rule]("Bases"), bases},
		"Rule.Statuses":              {enumTag[outreach.Rule]("Statuses"), statuses},
		"Denial.Jurisdiction":        {enumTag[outreach.Denial]("Jurisdiction"), jurisdictions},
		"Standing.Basis":             {enumTag[outreach.Standing]("Basis"), bases},
		"Standing.Status":            {enumTag[outreach.Standing]("Status"), statuses},
		"Standing.From":              {enumTag[outreach.Standing]("From"), join(outreach.StandingFroms)},
		"ChannelEligibility.Channel": {enumTag[outreach.ChannelEligibility]("Channel"), channels},
		"ChannelEligibility.Outcome": {enumTag[outreach.ChannelEligibility]("Outcome"), join([]outreach.Outcome{outreach.OutcomeAllowed, outreach.OutcomeDenied})},
		"Eligibility.CountrySource":  {enumTag[outreach.Eligibility]("CountrySource"), join(outreach.CountrySources)},
		"AddRuleInput.Channels":      {enumTag[outreach.AddRuleInput]("Channels"), channels},
		"AddRuleInput.Bases":         {enumTag[outreach.AddRuleInput]("Bases"), bases},
		"OutreachDraft.Status":       {enumTag[outreach.OutreachDraft]("Status"), join(outreach.DraftStatuses)},
		"OutreachDraft.Channel":      {enumTag[outreach.OutreachDraft]("Channel"), channels},
		"DraftTarget.Channel":        {enumTag[outreach.DraftTarget]("Channel"), channels},
	} {
		if tag[0] != tag[1] {
			t.Errorf("%s enum %q, want %q", field, tag[0], tag[1])
		}
	}
}

// Each command's description names its own error codes with their statuses, as the commands return
// them, so the API contract publishes them.
func TestCommandsPublishTheirOwnCodes(t *testing.T) {
	decided := []string{"409 " + outreach.ErrDraftSent.Code + " / " + outreach.ErrDraftDiscarded.Code, "404 " + outreach.ErrDraftNotFound.Code}
	want := map[string][]string{
		"outreach.verify_country":   {"409 " + outreach.ErrCountryVerified.Code},
		"outreach.unverify_country": {"404 " + outreach.ErrCountryNotVerified.Code},
		"outreach.add_rule":         {"409 " + outreach.ErrRuleKeyTaken.Code},
		"outreach.remove_rule":      {"404 " + outreach.ErrRuleNotFound.Code},
		"outreach_draft.create":     {"403 " + command.CodeOutreachDenied},
		"outreach_draft.discard":    decided,
		"outreach_draft.mark_sent":  append([]string{"409 " + outreach.ErrDraftMismatch.Code, "403 " + command.ErrForbidden.Code}, decided...),
	}
	permission := map[string]command.Permission{}
	for _, c := range outreach.Commands() {
		permission[c.Info().Name] = command.PermOutreachRules
	}
	for _, c := range outreach.DraftCommands() {
		permission[c.Info().Name] = command.PermData
	}
	for _, c := range append(outreach.Commands(), outreach.DraftCommands()...) {
		info := c.Info()
		codes, ok := want[info.Name]
		if !ok {
			t.Errorf("%s: no codes to check", info.Name)
		}
		if info.Permission != permission[info.Name] {
			t.Errorf("%s needs %s, want %s", info.Name, info.Permission, permission[info.Name])
		}
		for _, code := range codes {
			if !strings.Contains(info.Description, code) {
				t.Errorf("%s: the description does not name %s: %q", info.Name, code, info.Description)
			}
		}
	}
}
