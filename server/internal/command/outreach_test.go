package command_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/command"
)

// The outreach hook (docs/SPEC.md §3.14; docs/proposals/inbound.md §3, step 01): outreach commands'
// inputs say whom they reach and on which channel, and may carry a person's override reason, which the
// event records. No check reads them yet.

// outreachInput is a test outreach command's input: a touch to a person or an organisation.
type outreachInput struct {
	BusinessLine uuid.UUID                 `json:"businessLine"`
	Person       *uuid.UUID                `json:"person,omitempty"`
	Organisation *uuid.UUID                `json:"organisation,omitempty"`
	Channel      command.Channel           `json:"channel"`
	Override     *command.OutreachOverride `json:"outreachOverride,omitempty"`
}

func (in outreachInput) BusinessLines() []uuid.UUID { return []uuid.UUID{in.BusinessLine} }

func (in outreachInput) OutreachTargets() []command.OutreachTarget {
	return []command.OutreachTarget{{BusinessLine: in.BusinessLine, Person: in.Person, Organisation: in.Organisation, Channel: in.Channel}}
}

func (in outreachInput) OutreachOverride() *command.OutreachOverride { return in.Override }

func outreachCommand(name string) *command.Def[outreachInput, emptyOutput] {
	return command.Define(command.Info{Name: name, Permission: command.PermData, Summary: "Log a touch"},
		func(context.Context, command.Tx, *command.Actor, outreachInput) (emptyOutput, []command.EntityRef, error) {
			return emptyOutput{}, nil, nil
		})
}

// unscopedTouch is an outreach command's input that forgot the hook.
type unscopedTouch struct {
	Person uuid.UUID `json:"person"`
}

func TestChannels(t *testing.T) {
	want := []command.Channel{"email", "phone", "linkedin", "sms"}
	if len(command.Channels) != len(want) {
		t.Fatalf("Channels = %v, want %v (docs/SPEC.md §3.14)", command.Channels, want)
	}
	for i, c := range want {
		if command.Channels[i] != c || !c.Valid() {
			t.Errorf("channel %q: listed %q, valid %v", c, command.Channels[i], c.Valid())
		}
	}
	rapid.Check(t, func(t *rapid.T) {
		c := command.Channel(rapid.String().Draw(t, "channel"))
		isOne := c == "email" || c == "phone" || c == "linkedin" || c == "sms"
		if c.Valid() != isOne {
			t.Fatalf("Channel(%q).Valid() = %v, want %v", c, c.Valid(), isOne)
		}
	})
}

// A registry refuses an outreach command (command.OutreachCommands) whose input does not implement
// OutreachScoped, so the hook cannot be forgotten; it accepts each with the hook.
func TestRegistryRefusesOutreachCommandsWithoutTargets(t *testing.T) {
	if len(command.OutreachCommands) == 0 {
		t.Fatal("no outreach commands listed")
	}
	for _, name := range command.OutreachCommands {
		forgot := command.Define(command.Info{Name: name, Permission: command.PermData},
			func(context.Context, command.Tx, *command.Actor, unscopedTouch) (emptyOutput, []command.EntityRef, error) {
				return emptyOutput{}, nil, nil
			})
		if _, err := command.NewRegistry(createNote, forgot); !errors.Is(err, command.ErrOutreachUnscoped) || !strings.Contains(err.Error(), name) {
			t.Errorf("%s without OutreachScoped: %v, want ErrOutreachUnscoped naming it", name, err)
		}
		if _, err := command.NewRegistry(createNote, outreachCommand(name)); err != nil {
			t.Errorf("%s with OutreachScoped: %v", name, err)
		}
	}
	for _, name := range []string{"touch.log", "prospect_list.add_members"} {
		found := false
		for _, n := range command.OutreachCommands {
			found = found || n == name
		}
		if !found {
			t.Errorf("%s is an outreach command (docs/SPEC.md §3.14) and is not listed", name)
		}
	}
	// Other commands may implement it, or not.
	if _, err := command.NewRegistry(createNote, outreachCommand("test.outreach")); err != nil {
		t.Errorf("a command not listed implementing OutreachScoped: %v", err)
	}
}

// OutreachOverride.Validate accepts exactly a reason that is not blank and has at most 1000 characters
// (not bytes).
func TestOutreachOverrideValidate(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		reason := rapid.OneOf(
			rapid.StringN(0, 1100, -1),
			rapid.StringMatching(`[ \t\n]{0,5}`),
			rapid.Custom(func(t *rapid.T) string {
				return strings.Repeat(rapid.SampledFrom([]string{"a", "ä", "€", "😀"}).Draw(t, "rune"), rapid.IntRange(995, 1005).Draw(t, "n"))
			}),
		).Draw(t, "reason")
		err := command.OutreachOverride{Reason: reason}.Validate()
		want := strings.TrimSpace(reason) != "" && utf8.RuneCountInString(reason) <= command.OutreachOverrideMaxLength
		if (err == nil) != want {
			t.Fatalf("Validate(%d runes, blank %v) = %v, want ok %v", utf8.RuneCountInString(reason), strings.TrimSpace(reason) == "", err, want)
		}
		if err != nil {
			if _, expected := errors.AsType[*command.Error](err); !expected {
				t.Fatalf("%v is not an expected outcome", err)
			}
		}
	})
}

// Through the layer: an outreach command runs with or without an override; the override's reason is
// recorded in the event's arguments; a bad reason is refused before anything is written; an incomplete
// target is a bug in the input, never an expected outcome.
func TestOutreachCommandThroughTheLayer(t *testing.T) {
	e := newEnv(t)
	layer := command.NewLayer(e.store, command.MustRegistry(outreachCommand("touch.log")))
	ws := e.newWorkspace(t)
	line, person, org := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	member := user(ws, command.RoleMember)
	run := func(in outreachInput) error {
		_, err := layer.Run(t.Context(), member, "touch.log", in, command.Options{})
		return err
	}

	if err := run(outreachInput{BusinessLine: line, Person: &person, Channel: command.ChannelEmail}); err != nil {
		t.Fatalf("without override: %v", err)
	}
	reason := "They asked us to call back · Rückruf erbeten"
	if err := run(outreachInput{BusinessLine: line, Organisation: &org, Channel: command.ChannelPhone, Override: &command.OutreachOverride{Reason: reason}}); err != nil {
		t.Fatalf("with override: %v", err)
	}
	events := e.events(t, ws)
	if len(events) != 2 {
		t.Fatalf("%d events, want 2", len(events))
	}
	if !jsonEqual(t, events[1].Arguments, map[string]any{
		"businessLine": line, "organisation": org, "channel": "phone", "outreachOverride": map[string]string{"reason": reason},
	}) {
		t.Errorf("event arguments %s: want the override's reason recorded", events[1].Arguments)
	}

	wantError(t, run(outreachInput{BusinessLine: line, Person: &person, Channel: command.ChannelEmail, Override: &command.OutreachOverride{Reason: "  "}}),
		command.Invalid("outreach_override_reason_required", ""))
	wantError(t, run(outreachInput{BusinessLine: line, Person: &person, Channel: command.ChannelEmail, Override: &command.OutreachOverride{Reason: strings.Repeat("x", 1001)}}),
		command.Invalid("outreach_override_reason_too_long", ""))

	for name, in := range map[string]outreachInput{
		"no one":          {BusinessLine: line, Channel: command.ChannelEmail},
		"both":            {BusinessLine: line, Person: &person, Organisation: &org, Channel: command.ChannelEmail},
		"unknown channel": {BusinessLine: line, Person: &person, Channel: "pigeon"},
		"no line":         {Person: &person, Channel: command.ChannelEmail},
		"a nil person":    {BusinessLine: line, Person: &uuid.Nil, Channel: command.ChannelSMS},
	} {
		err := run(in)
		if err == nil {
			t.Errorf("%s: ran", name)
		} else if _, expected := errors.AsType[*command.Error](err); expected {
			t.Errorf("%s: %v is an expected outcome, want a bug", name, err)
		}
	}
	if n := e.count(t, ws, "events"); n != 2 {
		t.Errorf("%d events, want the 2 successful runs only", n)
	}
}

// The limit the contract publishes for an override's reason is OutreachOverrideMaxLength, the limit
// Validate applies for every adapter. It is stated in the field's description, not as a maxLength:
// docs/SPEC.md §3.14 says a blank or too long reason answers 422 outreach_override_reason_required /
// outreach_override_reason_too_long, which a schema check would turn into invalid_input over REST
// (review finding api-contract contracts, 2026-12-15), so the tag this test pinned before is gone.
func TestOutreachOverrideMaxLengthTagIsTheConstant(t *testing.T) {
	f, ok := reflect.TypeFor[command.OutreachOverride]().FieldByName("Reason")
	if !ok {
		t.Fatal("no field Reason")
	}
	for _, tag := range []string{"maxLength", "minLength"} {
		if got, set := f.Tag.Lookup(tag); set {
			t.Errorf("Reason has a %s tag %q: the schema would answer invalid_input before Validate's codes", tag, got)
		}
	}
	if doc, want := f.Tag.Get("doc"), "at most "+strconv.Itoa(command.OutreachOverrideMaxLength)+" characters"; !strings.Contains(doc, want) {
		t.Errorf("Reason doc %q does not state %q (OutreachOverrideMaxLength)", doc, want)
	}
}
