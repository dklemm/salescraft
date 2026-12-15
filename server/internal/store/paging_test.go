package store_test

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/store"
)

// Property: a page reads one row more than it shows, never fewer than one row nor more than
// MaxPage+1, whatever limit a caller asks for.
func TestRowLimit(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		limit := rapid.Int().Draw(t, "limit")
		got := int(store.RowLimit(limit))
		want := min(max(limit, 0), store.MaxPage) + 1
		if got != want || got < 1 || got > store.MaxPage+1 {
			t.Fatalf("RowLimit(%d) = %d, want %d", limit, got, want)
		}
	})
}

// Property: an id filter is the id, and the nil id filters nothing.
func TestIDFilter(t *testing.T) {
	if store.IDFilter(uuid.Nil) != nil {
		t.Error("the nil id filters")
	}
	rapid.Check(t, func(t *rapid.T) {
		var id uuid.UUID
		copy(id[:], rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(t, "id"))
		if id == uuid.Nil {
			t.Skip("the nil id")
		}
		if got := store.IDFilter(id); got == nil || *got != id {
			t.Fatalf("IDFilter(%s) = %v", id, got)
		}
	})
}

// Property: a date's text reads back as the same date; NULL is "".
func TestDateText(t *testing.T) {
	if got := store.DateText(pgtype.Date{}); got != "" {
		t.Errorf("NULL as %q", got)
	}
	rapid.Check(t, func(t *rapid.T) {
		day := time.Date(rapid.IntRange(1, 9999).Draw(t, "year"), time.January, 1, 0, 0, 0, 0, time.UTC).
			AddDate(0, 0, rapid.IntRange(0, 364).Draw(t, "day"))
		text := store.DateText(pgtype.Date{Time: day, Valid: true})
		back, err := time.Parse(time.DateOnly, text)
		if err != nil || !back.Equal(day) {
			t.Fatalf("%v as %q, read back as %v (%v)", day, text, back, err)
		}
	})
}
