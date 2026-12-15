package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
)

// The keyset paging convention of list queries (docs/SPEC.md §5.3): a list's input embeds Page, its
// answer embeds NextPage next to its items. The reader orders by a unique key (e.g. name, then id),
// fetches limit+1 rows after the cursor's key, and Paginate cuts them to the page and the cursor of
// the next one. A cursor is opaque to clients: they pass back what they were given.

// Limits of a page.
const (
	DefaultPageLimit = 50
	MaxPageLimit     = 200
	// maxCursorLength bounds a cursor: a key of a few columns, encoded.
	maxCursorLength = 1024
)

// Page is the paging part of a list query's input; embed it in the input struct.
type Page struct {
	Cursor string `query:"cursor" maxLength:"1024" doc:"Where to continue: the nextCursor of the previous page. Absent for the first page."`
	Limit  int    `query:"limit" minimum:"1" maximum:"200" default:"50" doc:"The most items to answer."`
}

// NextPage is the paging part of a list query's answer; embed it in the answer struct.
type NextPage struct {
	NextCursor string `json:"nextCursor,omitempty" doc:"Pass as cursor to read the next page; absent on the last page."`
}

// EncodeCursor is the opaque cursor that resumes a listing after key: the key as JSON, base64url. A
// key JSON cannot encode (a time past the year 9999) is an error, never an empty cursor, which would
// end the listing early.
func EncodeCursor[K any](key K) (string, error) {
	data, err := json.Marshal(key)
	if err != nil {
		return "", fmt.Errorf("httpapi: encode a cursor: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(data), nil
}

// DecodeCursor reads a cursor EncodeCursor made for a K. An empty cursor is the first page: the zero
// key and false. A cursor that is not one is 422 invalid_input at query.cursor; a well-formed cursor
// is only a position, so a forged one shows nothing the reader would not show anyway.
func DecodeCursor[K any](cursor string) (key K, ok bool, err error) {
	if cursor == "" {
		return key, false, nil
	}
	invalid := &invalidInputError{
		errs:   []FieldError{{Location: "query.cursor", Message: "not a cursor this list gave; start again without one"}},
		detail: queryInputDetail,
	}
	if len(cursor) > maxCursorLength {
		return key, false, invalid
	}
	data, decErr := base64.RawURLEncoding.DecodeString(cursor)
	if decErr != nil {
		return key, false, invalid
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&key) != nil || dec.More() {
		var zero K
		return zero, false, invalid
	}
	return key, true, nil
}

// InvalidParam is 422 invalid_input at one parameter of a query (location, e.g. "query.cursor"): a
// value the parameter's schema accepts but the query refuses, such as a cursor sent without the
// parameter it belongs with.
func InvalidParam(location, message string) error {
	return &invalidInputError{errs: []FieldError{{Location: location, Message: message}}, detail: queryInputDetail}
}

// Paginate cuts rows, read with a limit of limit+1, to at most limit items and the cursor after the
// last of them; the cursor is empty when there is nothing more. The error is EncodeCursor's.
func Paginate[T, K any](rows []T, limit int, key func(T) K) ([]T, NextPage, error) {
	if limit < 1 || len(rows) <= limit {
		return rows, NextPage{}, nil
	}
	items := rows[:limit]
	cursor, err := EncodeCursor(key(items[limit-1]))
	return items, NextPage{NextCursor: cursor}, err
}
