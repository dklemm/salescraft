package store

import "strings"

// likeEscaper escapes the characters LIKE and ILIKE give a meaning (\ is their default escape
// character).
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// EscapeLike is s with the characters LIKE and ILIKE give a meaning escaped, so a pattern built from
// it matches s literally.
func EscapeLike(s string) string { return likeEscaper.Replace(s) }

// ContainsPattern is the LIKE pattern matching q, without its surrounding spaces, anywhere in a
// text, as the queries' optional filters take it: nil (no filter) for a blank q.
func ContainsPattern(q string) *string {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil
	}
	pattern := "%" + EscapeLike(q) + "%"
	return &pattern
}
