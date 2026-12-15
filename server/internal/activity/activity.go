// Package activity is the activities and notes of the CRM core (docs/SPEC.md §3.7): what a team plans
// and does with a deal, a person or an organisation (an activity: a call, a meeting, an email, a task,
// a deadline or a type of the workspace's own, due on a day or at a time, assigned, done or not), and
// what it writes down about them (a note: Markdown, by its author). It holds their commands (the data
// permission: every role, and agents by their policy; activity types the settings permission), Today
// (a person's overdue and due activities and the deals that need them) and a record's timeline (its
// planned activities, then its notes, done activities and events, newest first, with who did each).
//
// An activity or a note linked to a deal belongs to the deal's business line: a reader who may not
// see the line does not see it (R-2.6). One linked only to people and organisations is seen by
// everyone who sees them. Both are deleted softly and restored; a deleted one is not changed.
package activity

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/contact"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// The limits of activities and notes.
const (
	// MaxSubject is the longest subject of an activity, in characters.
	MaxSubject = 200
	// MaxBody is the longest description of an activity, in characters.
	MaxBody = 20000
	// MaxNote is the longest note, in characters.
	MaxNote = 100000
	// MaxDuration is the longest duration of an activity, in minutes (a day).
	MaxDuration = 1440
)

// BuiltInTypes are the activity types every workspace has (docs/SPEC.md §3.7); they are code, not
// rows, and their names are the web app's, in the reader's language.
var BuiltInTypes = []string{"call", "meeting", "email", "task", "deadline"}

// The expected outcomes of this package's commands and queries (docs/SPEC.md §5.3).
var (
	ErrActivityNotFound = command.NotFound("activity_not_found", "no such activity in this workspace")
	ErrActivityDeleted  = &command.Error{Kind: command.KindConflict, Code: "activity_deleted", Detail: "the activity is deleted; restore it first"}

	ErrActivityTypeNotFound   = command.NotFound("activity_type_not_found", "no such activity type in this workspace")
	ErrActivityTypeArchived   = &command.Error{Kind: command.KindConflict, Code: "activity_type_archived", Detail: "the activity type is archived"}
	ErrActivityTypeKeyTaken   = &command.Error{Kind: command.KindConflict, Code: "activity_type_key_taken", Detail: "an activity type has this key (built-in or the workspace's own, archived ones included)"}
	ErrActivityTypeLabelTaken = &command.Error{Kind: command.KindConflict, Code: "activity_type_label_taken", Detail: "an activity type in use has this label"}

	ErrNoteNotFound = command.NotFound("note_not_found", "no such note in this workspace")
	ErrNoteDeleted  = &command.Error{Kind: command.KindConflict, Code: "note_deleted", Detail: "the note is deleted; restore it first"}
	// ErrNotAuthor: only a note's author changes it; its author, an owner or an admin deletes it.
	ErrNotAuthor = command.ErrForbidden.WithDetail("only the note's author may change it (and an owner or admin delete it)")

	errNoLink = command.Invalid(command.CodeInvalidInput, "link it to a deal, a person or an organisation (dealId, personId, organisationId)")
)

// Links are the records an activity or a note is about: at least one of them.
type Links struct {
	DealID         *uuid.UUID `json:"dealId,omitempty" doc:"A deal (not deleted) of a business line you may work in; the activity or note then belongs to its line"`
	PersonID       *uuid.UUID `json:"personId,omitempty" doc:"A person who is not deleted"`
	OrganisationID *uuid.UUID `json:"organisationId,omitempty" doc:"An organisation that is not deleted"`
}

// checkLinked refuses links that name no record.
func (l *Links) checkLinked() error {
	if given(l.DealID) || given(l.PersonID) || given(l.OrganisationID) {
		return nil
	}
	return errNoLink
}

func given(id *uuid.UUID) bool { return id != nil && *id != uuid.Nil }

// resolve checks the records the links name, as the actor may link them, and answers the business
// line of the deal (nil without one). The deal stays locked, its line, the person and the organisation
// share-locked until the transaction ends, so none is deleted or archived meanwhile.
func (l *Links) resolve(ctx context.Context, tx command.Tx, actor *command.Actor) (*uuid.UUID, error) {
	var line *uuid.UUID
	if given(l.DealID) {
		d, err := deal.LockForActivity(ctx, tx, actor, *l.DealID)
		if err != nil {
			return nil, err //nolint:wrapcheck // the deal's refusal, as it is
		}
		line = &d.BusinessLineID
	}
	if given(l.PersonID) {
		if err := deal.LivePerson(ctx, tx, actor, *l.PersonID); err != nil {
			return nil, err //nolint:wrapcheck // the person's refusal, as it is
		}
	}
	if given(l.OrganisationID) {
		if err := deal.LiveOrganisation(ctx, tx, actor, *l.OrganisationID); err != nil {
			return nil, err //nolint:wrapcheck // the organisation's refusal, as it is
		}
	}
	return line, nil
}

// normal is the links with an absent record for each nil id.
func (l Links) normal() Links {
	for _, id := range []**uuid.UUID{&l.DealID, &l.PersonID, &l.OrganisationID} {
		if !given(*id) {
			*id = nil
		}
	}
	return l
}

// refs are an event's references to an activity or a note (in its line, when it has one) and to the
// records it is linked to.
func refs(typ string, id uuid.UUID, line, dealID, person, org *uuid.UUID) []command.EntityRef {
	self := command.EntityRef{Type: typ, ID: id}
	if line != nil {
		self = command.InLine(typ, id, *line)
	}
	out := []command.EntityRef{self}
	if dealID != nil && line != nil {
		out = append(out, command.InLine("deal", *dealID, *line))
	}
	if person != nil {
		out = append(out, command.EntityRef{Type: "person", ID: *person})
	}
	if org != nil {
		out = append(out, command.EntityRef{Type: "organisation", ID: *org})
	}
	return out
}

// visible reports whether the actor may see a record of the line (nil: of no line).
func visible(actor *command.Actor, line *uuid.UUID) bool {
	return line == nil || actor.CanAccessLine(*line)
}

// shareLineOf share-locks the line of an activity or a note being changed, so it is not archived
// meanwhile; a record of an archived line is not changed (R-3.2.1). hidden answers a line the actor
// may not see.
func shareLineOf(ctx context.Context, tx command.Tx, actor *command.Actor, line *uuid.UUID, hidden *command.Error) error {
	if line == nil {
		return nil
	}
	if _, err := contact.ShareLine(ctx, tx, actor, *line, hidden); err != nil {
		return err //nolint:wrapcheck // the line's refusal, as it is
	}
	return nil
}

// checkText refuses a text of several lines (a description, a note) that is longer than maxLen
// characters or holds a control character other than a tab or a line break.
func checkText(what, s string, maxLen int) error {
	if utf8.RuneCountInString(s) > maxLen {
		return command.Invalid(command.CodeInvalidInput, fmt.Sprintf("%s is longer than %d characters", what, maxLen))
	}
	if command.HasNonTextControl(s) || !utf8.ValidString(s) {
		return command.Invalid(command.CodeInvalidInput, what+" holds a control character")
	}
	return nil
}

// checkLine refuses a one-line text (a subject, a label) that is blank, too long or holds a control
// character.
func checkLine(what, s string, maxLen int) error {
	if err := command.CheckName(what, s, maxLen); err != nil {
		return fmt.Errorf("check %s: %w", what, err)
	}
	if command.HasControl(s) {
		return command.Invalid(command.CodeInvalidInput, what+" holds a control character")
	}
	return nil
}

// parseDay reads a YYYY-MM-DD day ("" for none).
func parseDay(s string) (pgtype.Date, error) {
	if s == "" {
		return pgtype.Date{}, nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return pgtype.Date{}, command.Invalid(command.CodeInvalidInput, "dueDate: not a date (YYYY-MM-DD)")
	}
	return pgtype.Date{Time: t, Valid: true}, nil
}

// isBuiltIn reports whether key is a built-in activity type.
func isBuiltIn(key string) bool { return slices.Contains(BuiltInTypes, key) }

// checkType refuses an activity type that is neither built in nor one of the workspace's own in use;
// the type stays share-locked, so it is not archived meanwhile.
func checkType(ctx context.Context, tx command.Tx, actor *command.Actor, key string) error {
	if isBuiltIn(key) {
		return nil
	}
	t, err := tx.Q.ShareActivityTypeByKey(ctx, db.ShareActivityTypeByKeyParams{WorkspaceID: actor.Workspace, Key: key})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return ErrActivityTypeNotFound.WithDetail("no activity type has the key " + key)
	case err != nil:
		return fmt.Errorf("read the activity type: %w", err)
	case t.ArchivedAt != nil:
		return ErrActivityTypeArchived
	}
	return nil
}

// trimmed is s without surrounding spaces.
func trimmed(s string) string { return strings.TrimSpace(s) }

// Commands are this package's commands.
func Commands() []command.Command {
	return []command.Command{
		CreateActivityType, UpdateActivityType, ArchiveActivityType,
		CreateActivity, UpdateActivity, CompleteActivity, ReopenActivity, DeleteActivity, RestoreActivity,
		CreateNote, UpdateNote, PinNote, DeleteNote, RestoreNote,
	}
}
