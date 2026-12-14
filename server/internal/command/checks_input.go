package command

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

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

// CheckExpectedVersion refuses the command (ErrConflict) when the caller sent the version it read
// (ExpectedVersion) and the record, now at current, has changed since (docs/SPEC.md §3.12).
func (t Tx) CheckExpectedVersion(current int64) error {
	if expected, ok := t.ExpectedVersion(); ok && expected != current {
		return ErrConflict
	}
	return nil
}
