package httpapi_test

import (
	"encoding/base64"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/httpapi"
)

type pagingKey struct {
	At   time.Time `json:"a"`
	Name string    `json:"n"`
	ID   uuid.UUID `json:"i"`
}

// A cursor gives back the key it was made from.
func TestCursorRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		key := pagingKey{
			At:   time.Unix(rapid.Int64Range(-62135596800, 253402300799).Draw(t, "at"), 0).UTC(), // years 1 to 9999
			Name: rapid.String().Draw(t, "name"),
			ID:   uuid.UUID(rapid.SliceOfN(rapid.Byte(), 16, 16).Draw(t, "id")),
		}
		cursor, err := httpapi.EncodeCursor(key)
		if err != nil {
			t.Fatal(err)
		}
		back, ok, err := httpapi.DecodeCursor[pagingKey](cursor)
		if err != nil || !ok || !back.At.Equal(key.At) || back.Name != key.Name || back.ID != key.ID {
			t.Fatalf("%+v → %q → %+v, %v, %v", key, cursor, back, ok, err)
		}
	})
}

// Regression: a key JSON cannot encode is an error, never the empty cursor of the last page (found by
// TestCursorRoundTrip with a time in the year 10000).
func TestUnencodableKeyIsAnError(t *testing.T) {
	far := pagingKey{At: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}
	if cursor, err := httpapi.EncodeCursor(far); err == nil || cursor != "" {
		t.Errorf("EncodeCursor: %q %v", cursor, err)
	}
	items, next, err := httpapi.Paginate([]pagingKey{far, far}, 1, func(k pagingKey) pagingKey { return k })
	if err == nil || next.NextCursor != "" || len(items) != 1 {
		t.Errorf("Paginate: %v %+v %v", items, next, err)
	}
}

// No cursor is the first page; anything that is not a cursor of this key is invalid input.
func TestDecodeCursorRefusesWhatIsNotACursor(t *testing.T) {
	if key, ok, err := httpapi.DecodeCursor[pagingKey](""); err != nil || ok || key != (pagingKey{}) {
		t.Errorf("empty: %+v %v %v", key, ok, err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	for _, bad := range []string{"!!", enc([]byte("not json")), enc([]byte(`{"x":1}`)), enc([]byte(`{"n":"a"} {}`)), enc([]byte(`{"n":5}`)), string(make([]byte, 1025))} {
		key, ok, err := httpapi.DecodeCursor[pagingKey](bad)
		if err == nil || ok || key != (pagingKey{}) {
			t.Errorf("%q: %+v %v %v", bad, key, ok, err)
		}
	}
}

// Paging through any sorted list with any limit by Paginate and the cursors it makes visits every item
// exactly once, in order, and the last page has no cursor.
func TestPaginateVisitsEveryItemOnce(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		items := slices.Sorted(slices.Values(rapid.SliceOfDistinct(rapid.IntRange(-1000, 1000), func(n int) int { return n }).Draw(t, "items")))
		limit := rapid.IntRange(1, 30).Draw(t, "limit")
		var seen []int
		cursor := ""
		for range len(items) + 2 {
			after, ok, err := httpapi.DecodeCursor[int](cursor)
			if err != nil {
				t.Fatal(err)
			}
			start := 0
			if ok {
				start, _ = slices.BinarySearch(items, after+1)
			}
			rows := items[start:min(len(items), start+limit+1)] // what the reader's SQL returns
			page, next, err := httpapi.Paginate(rows, limit, func(n int) int { return n })
			if err != nil {
				t.Fatal(err)
			}
			if len(page) > limit {
				t.Fatalf("a page of %d for limit %d", len(page), limit)
			}
			seen = append(seen, page...)
			if next.NextCursor == "" {
				break
			}
			cursor = next.NextCursor
		}
		if !slices.Equal(seen, items) {
			t.Fatalf("visited %v, want %v", seen, items)
		}
	})
}
