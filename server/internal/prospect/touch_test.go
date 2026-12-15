package prospect_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/activity"
	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/pipeline"
	"github.com/chaordic-io/crm/server/internal/prospect"
	"github.com/chaordic-io/crm/server/internal/store/db"
	"github.com/chaordic-io/crm/server/internal/workspace"
)

// touch.log (docs/SPEC.md R-3.11.4): on each channel it records a done activity of the channel's type
// (email, call, linkedin, sms), outbound, due and done when it happened, linked to the person or the
// organisation, assigned to the person who logged it, its subject the summary's first line; the
// first touch on LinkedIn or by SMS registers the workspace's type. The event names the activity in
// the touch's line and the person or organisation.
func TestLogTouch(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	acme := e.newOrganisation(t, c.owner, "Acme")
	at := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)

	for _, ch := range command.Channels {
		res, err := e.run(c.member, "touch.log", prospect.LogTouchInput{
			BusinessLineID: c.line, Channel: ch, PersonID: &anna, OccurredAt: &at, Summary: "\n  Intro\tsent \nFollow up next week",
		})
		if err != nil {
			t.Fatalf("%s: %v", ch, err)
		}
		touch, _ := res.Output.(prospect.LoggedTouch)
		if touch.Type != prospect.TouchType(ch) || touch.Direction != "outbound" || touch.Channel != ch || !touch.OccurredAt.Equal(at) ||
			touch.Subject != "Intro sent" || touch.Summary != "\n  Intro\tsent \nFollow up next week" || touch.Member != nil || len(touch.Changes) != 0 {
			t.Errorf("%s: %+v", ch, touch)
		}
		if !hasEntities(res.Entities, "activity", "person") || res.Entities[0].BusinessLine == nil || *res.Entities[0].BusinessLine != c.line {
			t.Errorf("%s: entities %+v", ch, res.Entities)
		}
		var direction string
		var dueAt, doneAt time.Time
		var assignee uuid.UUID
		e.query(t, c.ws, "SELECT direction, due_at, done_at, assignee_id FROM activities WHERE id = $1", []any{touch.ActivityID}, &direction, &dueAt, &doneAt, &assignee)
		if direction != "outbound" || !dueAt.Equal(at) || !doneAt.Equal(at) || assignee != c.member.ID {
			t.Errorf("%s: activity row %s %v %v %v", ch, direction, dueAt, doneAt, assignee)
		}
	}
	if want := map[command.Channel]string{command.ChannelEmail: "email", command.ChannelPhone: "call", command.ChannelLinkedIn: "linkedin", command.ChannelSMS: "sms"}; len(want) != len(command.Channels) {
		t.Fatal("a channel without a type")
	} else {
		for ch, typ := range want {
			if prospect.TouchType(ch) != typ {
				t.Errorf("TouchType(%s) = %s, want %s", ch, prospect.TouchType(ch), typ)
			}
		}
	}
	types, err := e.activities.ActivityTypes(context.Background(), c.owner, true)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, ty := range types {
		if !ty.BuiltIn {
			labels[ty.Key] = ty.Label
		}
	}
	if len(labels) != 2 || labels["linkedin"] != "LinkedIn" || labels["sms"] != "SMS" {
		t.Errorf("registered types %v", labels)
	}
	// The touches are done activities of the person, seen by everyone who sees the person.
	done, err := e.activities.Activities(context.Background(), c.owner, time.UTC, &activity.Filter{Person: anna, Due: deal.DueDone}, nil, 10)
	if err != nil || len(done) != 4 {
		t.Errorf("the person's done activities: %d %v", len(done), err)
	}

	// An organisation; now by default.
	before := time.Now()
	touch := mustRun[prospect.LoggedTouch](t, e, c.owner, "touch.log", prospect.LogTouchInput{
		BusinessLineID: c.other, Channel: command.ChannelPhone, OrganisationID: &acme, Summary: "Called reception",
	})
	if touch.OccurredAt.Before(before.Add(-time.Second)) || touch.OrganisationID == nil || touch.PersonID != nil {
		t.Errorf("a touch now with an organisation: %+v", touch)
	}
	if n := e.eventCount(t, c.ws, "touch.log"); n != 5 {
		t.Errorf("%d touch events, want 5", n)
	}
}

// touch.log's refusals (docs/SPEC.md R-3.11.4): its input's rules, a line the actor may not work in or
// that is archived, an unknown or deleted person, a time in the future; none writes anything.
func TestLogTouchRefusals(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	acme := e.newOrganisation(t, c.owner, "Acme")
	later := time.Now().Add(time.Hour)
	ok := prospect.LogTouchInput{BusinessLineID: c.line, Channel: command.ChannelEmail, PersonID: &anna, Summary: "Hello"}
	with := func(f func(*prospect.LogTouchInput)) prospect.LogTouchInput {
		in := ok
		f(&in)
		return in
	}
	for name, cs := range map[string]struct {
		in   prospect.LogTouchInput
		want *command.Error
	}{
		"both":                    {with(func(in *prospect.LogTouchInput) { in.OrganisationID = &acme }), invalid},
		"neither":                 {with(func(in *prospect.LogTouchInput) { in.PersonID = nil }), invalid},
		"a nil person":            {with(func(in *prospect.LogTouchInput) { in.PersonID = &uuid.Nil }), invalid},
		"a nil list":              {with(func(in *prospect.LogTouchInput) { in.ListID = &uuid.Nil }), invalid},
		"a fax":                   {with(func(in *prospect.LogTouchInput) { in.Channel = "fax" }), invalid},
		"a blank summary":         {with(func(in *prospect.LogTouchInput) { in.Summary = " \n\t" }), invalid},
		"a long summary":          {with(func(in *prospect.LogTouchInput) { in.Summary = strings.Repeat("s", 2001) }), invalid},
		"a NUL":                   {with(func(in *prospect.LogTouchInput) { in.Summary = "a\x00b" }), invalid},
		"the future":              {with(func(in *prospect.LogTouchInput) { in.OccurredAt = &later }), invalid},
		"another line":            {with(func(in *prospect.LogTouchInput) { in.BusinessLineID = c.other }), command.ErrLineForbidden},
		"no line":                 {with(func(in *prospect.LogTouchInput) { in.BusinessLineID = uuid.Nil }), command.ErrLineForbidden}, // access is checked before the input
		"an unknown person":       {with(func(in *prospect.LogTouchInput) { in.PersonID = ref(uuid.Must(uuid.NewV7())) }), contact.ErrPersonNotFound},
		"an unknown organisation": {with(func(in *prospect.LogTouchInput) { in.PersonID, in.OrganisationID = nil, ref(uuid.Must(uuid.NewV7())) }), contact.ErrOrganisationNotFound},
		"a long override": {with(func(in *prospect.LogTouchInput) {
			in.Override = &command.OutreachOverride{Reason: strings.Repeat("r", 1001)}
		}), command.Invalid("outreach_override_reason_too_long", "")},
	} {
		if _, err := e.run(c.member, "touch.log", cs.in); !errors.Is(err, cs.want) {
			t.Errorf("%s: %v, want %s", name, err, cs.want.Code)
		}
	}
	mustRun[contact.UpdatedPerson](t, e, c.owner, "person.delete", contact.PersonInput{PersonID: anna})
	_, err := e.run(c.member, "touch.log", ok)
	wantError(t, err, contact.ErrPersonDeleted)
	bert := e.newPerson(t, c.owner, "Bert")
	mustRun[workspace.UpdatedBusinessLine](t, e, c.owner, "business_line.archive", workspace.BusinessLineInput{BusinessLineID: c.other})
	_, err = e.run(c.owner, "touch.log", with(func(in *prospect.LogTouchInput) { in.BusinessLineID, in.PersonID = c.other, &bert }))
	wantError(t, err, pipeline.ErrBusinessLineArchived)
	if n := e.eventCount(t, c.ws, "touch.log"); n != 0 {
		t.Errorf("%d touch events, want none", n)
	}
	var acts int
	e.query(t, c.ws, "SELECT count(*) FROM activities", nil, &acts)
	if acts != 0 {
		t.Errorf("%d activities, want none", acts)
	}
}

// With a list (docs/SPEC.md R-3.11.4; docs/assumptions/inbound.md#a14): a member to be contacted
// becomes contacted, with the change answered and in the event; a member of another status keeps it;
// the person must be on the list (prospect_list_member_not_found), the list of the touch's line
// (prospect_list_other_line), in use (prospect_list_archived) and visible (prospect_list_not_found).
func TestLogTouchMovesTheListMember(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	l := e.newList(t, c.member, c.line, "Prospects", command.ChannelLinkedIn)
	anna, bert, carl := e.newPerson(t, c.owner, "Anna"), e.newPerson(t, c.owner, "Bert"), e.newPerson(t, c.owner, "Carl")
	added := e.add(t, c.member, &l, anna, bert)
	mustRun[prospect.ProspectListMemberStatusChanged](t, e, c.member, "prospect_list.set_member_status", prospect.SetMemberStatusInput{
		ProspectListMemberIDsInput: prospect.ProspectListMemberIDsInput{ListID: l.ID, MemberIDs: []uuid.UUID{added.Added[1].ID}}, Status: prospect.StatusReplied,
	})
	in := func(person, list uuid.UUID) prospect.LogTouchInput {
		return prospect.LogTouchInput{BusinessLineID: c.line, Channel: command.ChannelLinkedIn, PersonID: &person, Summary: "Connection request", ListID: &list}
	}

	res, err := e.run(c.member, "touch.log", in(anna, l.ID))
	if err != nil {
		t.Fatal(err)
	}
	touch, _ := res.Output.(prospect.LoggedTouch)
	if touch.Member == nil || touch.Member.Status != prospect.StatusContacted || touch.Member.Version != 2 ||
		len(touch.Changes) != 1 || touch.Changes[0] != (command.Change{Field: "status", From: "to_contact", To: "contacted"}) {
		t.Errorf("first touch %+v", touch)
	}
	if !hasEntities(res.Entities, "activity", "person", "prospect_list", "activity_type") {
		t.Errorf("entities %+v", res.Entities)
	}
	second := mustRun[prospect.LoggedTouch](t, e, c.member, "touch.log", in(anna, l.ID))
	if second.Member.Status != prospect.StatusContacted || len(second.Changes) != 0 || second.Member.Version != 2 {
		t.Errorf("second touch %+v", second)
	}
	replied := mustRun[prospect.LoggedTouch](t, e, c.member, "touch.log", in(bert, l.ID))
	if replied.Member.Status != prospect.StatusReplied || len(replied.Changes) != 0 {
		t.Errorf("a touch of a member who replied %+v", replied)
	}

	_, err = e.run(c.member, "touch.log", in(carl, l.ID))
	wantError(t, err, prospect.ErrMemberNotFound)
	otherLine := e.newList(t, c.owner, c.other, "Other", command.ChannelLinkedIn)
	_, err = e.run(c.member, "touch.log", in(anna, otherLine.ID))
	wantError(t, err, prospect.ErrListNotFound)
	_, err = e.run(c.owner, "touch.log", in(anna, otherLine.ID))
	wantError(t, err, prospect.ErrOtherLine)
	mustRun[prospect.UpdatedProspectList](t, e, c.member, "prospect_list.archive", prospect.ProspectListTarget{ListID: l.ID})
	_, err = e.run(c.member, "touch.log", in(anna, l.ID))
	wantError(t, err, prospect.ErrListArchived)
}

// The registered types (docs/SPEC.md R-3.11.4): a type the workspace has with the key is taken as it
// is, archived or not; when its label is taken by another type, the registered one is labelled with
// its key too.
func TestLogTouchRegisteredTypes(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	own := mustRun[activity.ActivityType](t, e, c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "sms", Label: "Text message"})
	mustRun[activity.UpdatedActivityType](t, e, c.owner, "activity_type.archive", activity.ActivityTypeTarget{ActivityTypeID: *own.ID})
	mustRun[activity.ActivityType](t, e, c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "li_message", Label: "linkedin"})
	for _, ch := range []command.Channel{command.ChannelSMS, command.ChannelLinkedIn, command.ChannelLinkedIn} {
		touch := mustRun[prospect.LoggedTouch](t, e, c.member, "touch.log", prospect.LogTouchInput{BusinessLineID: c.line, Channel: ch, PersonID: &anna, Summary: "Hi"})
		if touch.Type != string(ch) {
			t.Errorf("%s: type %s", ch, touch.Type)
		}
	}
	types, err := e.activities.ActivityTypes(context.Background(), c.owner, true)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]string{}
	for _, ty := range types {
		labels[ty.Key] = ty.Label
	}
	if labels["sms"] != "Text message" || labels["linkedin"] != "LinkedIn (linkedin)" || len(labels) != 5+3 {
		t.Errorf("types %v", labels)
	}
}

// When both labels a registered type may take are labels of types in use, the touch is refused with
// activity_type_label_taken and nothing is written; once an admin archives one of the clashing types,
// the touch registers the type under the freed label (docs/SPEC.md R-3.11.4; assumed 2026-12-15, not
// confirmed: docs/assumptions/inbound.md#a36).
func TestLogTouchRefusedWhenBothLabelsAreTaken(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	blocking := mustRun[activity.ActivityType](t, e, c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "text_message", Label: "SMS"})
	mustRun[activity.ActivityType](t, e, c.owner, "activity_type.create", activity.CreateActivityTypeInput{Key: "texting", Label: "sms (SMS)"})
	_, err := e.run(c.member, "touch.log", prospect.LogTouchInput{BusinessLineID: c.line, Channel: command.ChannelSMS, PersonID: &anna, Summary: "Hi"})
	wantError(t, err, activity.ErrActivityTypeLabelTaken)
	var types, activities int
	e.query(t, c.ws, "SELECT (SELECT count(*) FROM activity_types WHERE key = 'sms'), (SELECT count(*) FROM activities)", nil, &types, &activities)
	if types != 0 || activities != 0 || e.eventCount(t, c.ws, "touch.log") != 0 {
		t.Errorf("a refused touch wrote %d sms types, %d activities", types, activities)
	}
	// Once an admin archives the type with the label SMS, the touch registers sms under that label.
	mustRun[activity.UpdatedActivityType](t, e, c.owner, "activity_type.archive", activity.ActivityTypeTarget{ActivityTypeID: *blocking.ID})
	touch := mustRun[prospect.LoggedTouch](t, e, c.member, "touch.log", prospect.LogTouchInput{BusinessLineID: c.line, Channel: command.ChannelSMS, PersonID: &anna, Summary: "Hi"})
	if touch.Type != "sms" {
		t.Errorf("type %s", touch.Type)
	}
	var label string
	e.query(t, c.ws, "SELECT label FROM activity_types WHERE key = 'sms'", nil, &label)
	if label != "SMS" {
		t.Errorf("the registered sms type is labelled %q, want the freed label SMS", label)
	}
}

// A first touch on a channel whose type another transaction registers meanwhile takes that type: its
// registration waits on the other one, finds the key taken once it commits, and reads the type back
// (docs/SPEC.md R-3.11.4).
func TestLogTouchAfterAConcurrentRegistration(t *testing.T) {
	e := newEnv(t)
	c := e.newCast(t)
	anna := e.newPerson(t, c.owner, "Anna")
	ctx := context.Background()
	done := make(chan error, 1)
	var touch prospect.LoggedTouch
	err := e.store.WithTenant(ctx, c.ws, func(q *db.Queries, _ pgx.Tx) error {
		if _, ierr := q.InsertActivityTypeIfNew(ctx, db.InsertActivityTypeIfNewParams{
			WorkspaceID: c.ws, ID: uuid.Must(uuid.NewV7()), Key: "linkedin", Label: "LinkedIn",
		}); ierr != nil {
			return ierr
		}
		go func() {
			res, rerr := e.layer.Run(ctx, c.member, "touch.log",
				prospect.LogTouchInput{BusinessLineID: c.line, Channel: command.ChannelLinkedIn, PersonID: &anna, Summary: "Hi"}, command.Options{})
			if rerr == nil {
				touch, _ = res.Output.(prospect.LoggedTouch)
			}
			done <- rerr
		}()
		e.waitForLockWait(ctx, t, c.ws, done)
		return nil
	})
	if err != nil {
		t.Fatalf("register the type: %v", err)
	}
	if err = <-done; err != nil {
		t.Fatalf("touch.log: %v", err)
	}
	var types int
	var label string
	e.query(t, c.ws, "SELECT count(*), min(label) FROM activity_types WHERE key = 'linkedin'", nil, &types, &label)
	if touch.Type != "linkedin" || types != 1 || label != "LinkedIn" {
		t.Errorf("touch type %s; %d linkedin types labelled %s, want 1 LinkedIn", touch.Type, types, label)
	}
}

// waitForLockWait returns once a session of the test's database waits for a lock, or fails the test
// when the command running in the background ends (or 10 seconds pass) first.
func (e env) waitForLockWait(ctx context.Context, t *testing.T, ws uuid.UUID, done chan error) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-done:
			t.Fatalf("the command ended before it waited for a lock: %v", err)
		default:
		}
		var waiting int
		err := e.store.WithTenant(ctx, ws, func(_ *db.Queries, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		})
		if err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			return
		}
	}
	t.Fatal("the command never waited for a lock")
}

// SubjectOf is the summary's first line that is not blank, with no control characters and no
// surrounding spaces, at most 200 characters, and a prefix of that line; a summary that is not blank
// always has one.
func TestSubjectOf(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		summary := rapid.OneOf(
			rapid.StringN(0, 600, -1),
			rapid.StringMatching(`[\x00-\x1f \x{a0}a]{0,20}`),
			rapid.Custom(func(t *rapid.T) string {
				parts := rapid.SliceOfN(rapid.SampledFrom([]string{"\n", "\r\n", "\t", " ", "ä", "€", "a", "😀", "x y"}), 0, 400).Draw(t, "parts")
				return strings.Join(parts, "")
			}),
		).Draw(t, "summary")
		s := prospect.SubjectOf(summary)
		if strings.TrimSpace(strings.Map(spaceControls, summary)) == "" { // blank, its control characters as spaces
			if s != "" {
				t.Fatalf("SubjectOf(%q) = %q, want none", summary, s)
			}
			return
		}
		if s == "" {
			t.Fatalf("SubjectOf(%q) is empty", summary)
		}
		if utf8.RuneCountInString(s) > activity.MaxSubject || strings.TrimSpace(s) != s || strings.ContainsFunc(s, unicode.IsControl) {
			t.Fatalf("SubjectOf(%q) = %q", summary, s)
		}
		var first string
		for line := range strings.Lines(summary) {
			if strings.TrimSpace(strings.Map(spaceControls, line)) != "" {
				first = line
				break
			}
		}
		clean := strings.Map(spaceControls, first)
		if !strings.Contains(clean, s) {
			t.Fatalf("SubjectOf(%q) = %q is not part of its first line %q", summary, s, first)
		}
	})
}

func spaceControls(r rune) rune {
	if unicode.IsControl(r) {
		return ' '
	}
	return r
}

// AfterTouch (docs/assumptions/inbound.md#a14): a member to be contacted becomes contacted; every other
// status stays.
func TestAfterTouch(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.SampledFrom(prospect.Statuses).Draw(t, "status")
		got := prospect.AfterTouch(s)
		if s == prospect.StatusToContact && got != prospect.StatusContacted || s != prospect.StatusToContact && got != s {
			t.Fatalf("AfterTouch(%s) = %s", s, got)
		}
	})
	for _, s := range prospect.Statuses {
		if !s.Valid() {
			t.Errorf("%s is not valid", s)
		}
	}
	if prospect.Status("bounced").Valid() {
		t.Error("bounced is valid")
	}
}

// touch.log's targets are the one person or organisation, on its channel, for its line.
func TestLogTouchOutreachTargets(t *testing.T) {
	line, anna := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	in := prospect.LogTouchInput{BusinessLineID: line, Channel: command.ChannelSMS, PersonID: &anna, Summary: "Hi"}
	got := in.OutreachTargets()
	if len(got) != 1 || got[0].BusinessLine != line || got[0].Person == nil || *got[0].Person != anna || got[0].Organisation != nil || got[0].Channel != command.ChannelSMS {
		t.Errorf("targets %+v", got)
	}
}
