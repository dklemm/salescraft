package command

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// HasControl reports whether s holds a control character (a line break, a tab, a NUL, ...): none
// belongs in a one-line text such as a name, a title or a tag.
func HasControl(s string) bool { return strings.ContainsFunc(s, unicode.IsControl) }

// HasNonTextControl reports whether s holds a control character other than a tab or a line break:
// none belongs in a text of several lines such as a comment (and Postgres refuses a NUL in text).
func HasNonTextControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\t' && r != '\n' && r != '\r' })
}

// CheckName refuses a name (or label) that is blank or longer than maxLen characters once its
// surrounding spaces are dropped; what names it in the refusal ("the name").
func CheckName(what, name string, maxLen int) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return Invalid(CodeInvalidInput, what+" is blank")
	}
	if utf8.RuneCountInString(name) > maxLen {
		return Invalid(CodeInvalidInput, fmt.Sprintf("%s is longer than %d characters", what, maxLen))
	}
	return nil
}

// CheckLine refuses a one-line text (a name, a subject, a label, a reason) that is blank or longer
// than maxLen characters once its surrounding spaces are dropped, holds a control character or is not
// UTF-8; what names it in the refusal ("the subject").
func CheckLine(what, s string, maxLen int) error {
	if err := CheckName(what, s, maxLen); err != nil {
		return err
	}
	if HasControl(s) || !utf8.ValidString(s) {
		return Invalid(CodeInvalidInput, what+" holds a control character")
	}
	return nil
}

// CheckText refuses a text of several lines (a description, a note, a summary) that is longer than
// maxLen characters, holds a control character other than a tab or a line break or is not UTF-8;
// what names it in the refusal ("the body").
func CheckText(what, s string, maxLen int) error {
	if utf8.RuneCountInString(s) > maxLen {
		return Invalid(CodeInvalidInput, fmt.Sprintf("%s is longer than %d characters", what, maxLen))
	}
	if HasNonTextControl(s) || !utf8.ValidString(s) {
		return Invalid(CodeInvalidInput, what+" holds a control character")
	}
	return nil
}

// CheckIDList refuses a list that names an id twice; what names the list in the refusal
// ("stageIds").
func CheckIDList(what string, ids []uuid.UUID) error {
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return Invalid(CodeInvalidInput, what+" names "+id.String()+" twice")
		}
		seen[id] = true
	}
	return nil
}

// SameIDs reports whether a and b hold the same ids, given that neither names one twice (b has
// passed CheckIDList, a is a set of rows): a reorder's list names every row in use, and only those.
func SameIDs(a, b []uuid.UUID) bool {
	if len(a) != len(b) {
		return false
	}
	for _, id := range b {
		if !slices.Contains(a, id) {
			return false
		}
	}
	return true
}

// CheckExpectedVersion refuses the command (ErrConflict) when the caller sent the version it read
// (ExpectedVersion) and the record, now at current, has changed since (docs/SPEC.md §3.12).
func (t Tx) CheckExpectedVersion(current int64) error {
	if expected, ok := t.ExpectedVersion(); ok && expected != current {
		return ErrConflict
	}
	return nil
}
