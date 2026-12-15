package store

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

// MaxPage is the most items one page of a list holds, whatever limit a caller asks for.
const MaxPage = 1000

// RowLimit is the rows a page of limit items reads (limit within 0 to MaxPage): one more, to know
// whether another page follows.
func RowLimit(limit int) int32 {
	return int32(min(max(limit, 0), MaxPage) + 1)
}

// IDFilter is an id as the queries' optional filters take it: nil (no filter) for the nil id.
func IDFilter(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}

// DateText is a Postgres date as the API writes it, YYYY-MM-DD ("" for NULL).
func DateText(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(time.DateOnly)
}
