package command

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Channel is how an outreach command reaches someone (docs/SPEC.md §3.14).
type Channel string

// The channels of docs/SPEC.md §3.14.
const (
	ChannelEmail    Channel = "email"
	ChannelPhone    Channel = "phone"
	ChannelLinkedIn Channel = "linkedin"
	ChannelSMS      Channel = "sms"
)

// Channels are every channel. Adapters that list them (an enum in the API contract) are tested
// against this list.
var Channels = []Channel{ChannelEmail, ChannelPhone, ChannelLinkedIn, ChannelSMS}

// Valid reports whether c is one of the channels of docs/SPEC.md §3.14.
func (c Channel) Valid() bool { return slices.Contains(Channels, c) }

// OutreachTarget is whom an outreach command reaches, on which channel, for which business line: what
// the outreach rules (docs/SPEC.md §3.14) decide on. Exactly one of Person and Organisation is set.
type OutreachTarget struct {
	BusinessLine uuid.UUID
	Person       *uuid.UUID
	Organisation *uuid.UUID
	Channel      Channel
}

// errInvalidTarget is a bug in the input's OutreachTargets, never a client error: the input's Validate
// refuses what would make a target incomplete.
var errInvalidTarget = errors.New("command: invalid outreach target")

func (t OutreachTarget) validate() error {
	switch {
	case t.BusinessLine == uuid.Nil:
		return fmt.Errorf("%w: no business line", errInvalidTarget)
	case (t.Person == nil) == (t.Organisation == nil):
		return fmt.Errorf("%w: want exactly one of a person and an organisation", errInvalidTarget)
	case t.Person != nil && *t.Person == uuid.Nil, t.Organisation != nil && *t.Organisation == uuid.Nil:
		return fmt.Errorf("%w: a nil id", errInvalidTarget)
	case !t.Channel.Valid():
		return fmt.Errorf("%w: unknown channel %q", errInvalidTarget, t.Channel)
	}
	return nil
}

// OutreachScoped is implemented by the input of every outreach command (docs/SPEC.md §3.14): it says
// whom the command reaches and on which channel. The outreach-rule check reads it (it joins the chain
// with the agents proposal); until then the layer only checks the targets are complete.
type OutreachScoped interface {
	OutreachTargets() []OutreachTarget
}

// OutreachCommands are the outreach commands of docs/SPEC.md §3.11 and §3.14 that exist or are planned:
// a registry refuses one of them whose input does not implement OutreachScoped, so the hook cannot be
// forgotten. A command not named here may implement OutreachScoped too.
var OutreachCommands = []string{"touch.log", "prospect_list.add_members"}

// ErrOutreachUnscoped is returned by NewRegistry for an outreach command whose input does not
// implement OutreachScoped.
var ErrOutreachUnscoped = errors.New("command: outreach command without outreach targets")

// checkOutreach refuses a command named in OutreachCommands whose input does not implement
// OutreachScoped.
func checkOutreach(c Command) error {
	name := c.Info().Name
	if slices.Contains(OutreachCommands, name) && !c.InputType().Implements(reflect.TypeFor[OutreachScoped]()) {
		return fmt.Errorf("%w: %s", ErrOutreachUnscoped, name)
	}
	return nil
}

// OutreachOverrideMaxLength is the most characters an override's reason has.
const OutreachOverrideMaxLength = 1000

// OutreachOverride is a person's written reason to run an outreach command the outreach rules deny
// (docs/SPEC.md §3.14), for people only: agents are always refused what the rules deny, whatever their
// override. Outreach inputs hold it as an optional field (a pointer); the event records
// it with the input's arguments. Until the outreach-rule check exists it changes nothing.
type OutreachOverride struct {
	// No minLength or maxLength: the schema check would answer invalid_input before Validate gives the
	// codes docs/SPEC.md §3.14 promises.
	Reason string `json:"reason" doc:"Why the command should run although the outreach rules deny it (people only: an agent's override lifts nothing, docs/SPEC.md §3.14). Not blank (422 outreach_override_reason_required), at most 1000 characters (422 outreach_override_reason_too_long)"`
}

// Validate refuses a reason that is blank or longer than OutreachOverrideMaxLength characters.
func (o OutreachOverride) Validate() error {
	switch {
	case strings.TrimSpace(o.Reason) == "":
		return Invalid("outreach_override_reason_required", "an outreach override needs a written reason")
	case utf8.RuneCountInString(o.Reason) > OutreachOverrideMaxLength:
		return Invalid("outreach_override_reason_too_long",
			fmt.Sprintf("an outreach override's reason has at most %d characters", OutreachOverrideMaxLength))
	}
	return nil
}

// OutreachOverridden is implemented by inputs that hold an OutreachOverride: the layer validates the
// override, when there is one, before the input's own rules.
type OutreachOverridden interface {
	OutreachOverride() *OutreachOverride
}

// checkOutreachInput validates an input's override and outreach targets: a bad override is the
// client's to fix (an *Error), an incomplete target a bug in the input.
func checkOutreachInput(in any) error {
	if o, ok := in.(OutreachOverridden); ok {
		if ov := o.OutreachOverride(); ov != nil {
			if err := ov.Validate(); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkOutreachTargets refuses an outreach input whose targets are incomplete: a bug in the input.
func checkOutreachTargets(in any) error {
	scoped, ok := in.(OutreachScoped)
	if !ok {
		return nil
	}
	for _, t := range scoped.OutreachTargets() {
		if err := t.validate(); err != nil {
			return err
		}
	}
	return nil
}
