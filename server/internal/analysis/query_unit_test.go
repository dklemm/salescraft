package analysis_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"pgregory.net/rapid"

	"github.com/chaordic-io/crm/server/internal/analysis"
	"github.com/chaordic-io/crm/server/internal/command"
)

// encodedLen counts what a percent-encoder writes at most for any text: Go's own query escaping, a
// space written as %20 rather than +.
func TestEncodedLenIsThePercentEncodedLength(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		s := rapid.String().Draw(t, "s")
		if raw := rapid.SliceOf(rapid.Byte()).Draw(t, "raw"); len(raw) > 0 {
			s += string(raw)
		}
		want := len(strings.ReplaceAll(url.QueryEscape(s), "+", "%20"))
		if got := analysis.EncodedLen(s); got != want {
			t.Fatalf("EncodedLen(%q) = %d, want %d", s, got, want)
		}
	})
}

// queryError: only the caller's own statements are refused as query_invalid, and only outside the
// SQLSTATE classes of failures of the server; a statement canceled for its time is query_timeout
// wherever it ran; everything else is a failure of the server (no *command.Error, so a 500, logged).
func TestQueryErrorClassifies(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		caller bool
		want   string // the code of the expected outcome; empty for a failure of the server
	}{
		{"the caller's syntax error", &pgconn.PgError{Code: "42601", Message: "syntax error"}, true, analysis.CodeQueryInvalid},
		{"the caller's bad cast", &pgconn.PgError{Code: "22P02", Message: "invalid input syntax"}, true, analysis.CodeQueryInvalid},
		{"the caller's query, timed out", &pgconn.PgError{Code: "57014"}, true, analysis.CodeQueryTimeout},
		{"the caller's query, past the temp file limit", &pgconn.PgError{Code: "53400"}, true, analysis.CodeQueryTimeout},
		{"a statement of the tool, timed out", &pgconn.PgError{Code: "57014"}, false, analysis.CodeQueryTimeout},
		{"a broken connection", &pgconn.PgError{Code: "08006"}, true, ""},
		{"disk full", &pgconn.PgError{Code: "53100"}, true, ""},
		{"an internal error", &pgconn.PgError{Code: "XX000"}, true, ""},
		{"a serialization failure", &pgconn.PgError{Code: "40001"}, true, ""},
		{"the tool's SET ROLE refused", &pgconn.PgError{Code: "42501", Message: `permission denied to set role "crm_query"`}, false, ""},
		{"the tool's function missing", &pgconn.PgError{Code: "42883", Message: "function does not exist"}, false, ""},
		{"an unsafe query role", analysis.ErrQueryRoleUnsafeForTest, false, ""},
		{"an expected outcome", command.Invalid(command.CodeInvalidInput, "no"), false, command.CodeInvalidInput},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := analysis.QueryErrorOf(context.Background(), tc.err, tc.caller)
			ce, expected := errors.AsType[*command.Error](err)
			switch {
			case tc.want == "" && expected:
				t.Errorf("%v answered as %s, want a failure of the server", tc.err, ce.Code)
			case tc.want == "" && !errors.Is(err, tc.err):
				t.Errorf("%v answered as %v, want it wrapped", tc.err, err)
			case tc.want != "" && (!expected || ce.Code != tc.want):
				t.Errorf("%v answered as %v, want %s", tc.err, err, tc.want)
			}
		})
	}
}

// The query slots: a workspace holds at most its share, all of them at most theirs; a query that finds
// none is refused at once (its workspace's share) or after the wait (all), as 429 too_many_attempts;
// a release frees exactly what was taken.
func TestQuerySlotsBoundQueries(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		all := rapid.IntRange(1, 4).Draw(t, "all")
		per := rapid.IntRange(1, 3).Draw(t, "per")
		s := analysis.NewSlots(all, per, time.Millisecond)
		workspaces := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
		held := map[int][]func(){}
		total := 0
		for range rapid.IntRange(0, 40).Draw(t, "steps") {
			w := rapid.IntRange(0, len(workspaces)-1).Draw(t, "workspace")
			if rapid.Bool().Draw(t, "release") && len(held[w]) > 0 {
				held[w][0]()
				held[w] = held[w][1:]
				total--
			} else {
				release, err := s.Acquire(context.Background(), workspaces[w])
				free := len(held[w]) < per && total < all
				ce, busy := errors.AsType[*command.Error](err)
				switch {
				case free && err != nil:
					t.Fatalf("workspace %d (%d held, %d in all) refused: %v", w, len(held[w]), total, err)
				case !free && (!busy || ce.Kind != command.KindRateLimited || ce.Code != "too_many_attempts"):
					t.Fatalf("workspace %d (%d held, %d in all): %v, want too_many_attempts", w, len(held[w]), total, err)
				case free:
					held[w] = append(held[w], release)
					total++
				}
			}
			inAll, inWorkspaces := s.InUse()
			holding := 0
			for _, h := range held {
				if len(h) > 0 {
					holding++
				}
			}
			if inAll != total || inWorkspaces != holding {
				t.Fatalf("in use %d in %d workspaces, want %d in %d", inAll, inWorkspaces, total, holding)
			}
		}
	})
}

// The reader's share of the pool: a quarter of its connections in all, half of those per workspace,
// never none.
func TestQuerySlotsAreAShareOfThePool(t *testing.T) {
	for _, tc := range []struct{ conns, all, per int }{{0, 1, 1}, {4, 1, 1}, {8, 2, 1}, {16, 4, 2}, {40, 10, 5}} {
		if all, per := analysis.SlotsFor(tc.conns); all != tc.all || per != tc.per {
			t.Errorf("SlotsFor(%d) = %d, %d; want %d, %d", tc.conns, all, per, tc.all, tc.per)
		}
	}
}

// A query that waits for a slot stops when its caller does.
func TestQuerySlotsStopWithTheCaller(t *testing.T) {
	s := analysis.NewSlots(1, 1, time.Minute)
	release, err := s.Acquire(t.Context(), uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Acquire(ctx, uuid.New()); !errors.Is(err, context.Canceled) {
		t.Errorf("Acquire after the caller stopped = %v, want context.Canceled", err)
	}
}

// The contract's text of the parameters states the limits checkQueryInput enforces.
func TestQueryParamDocStatesTheLimits(t *testing.T) {
	f, _ := reflect.TypeFor[analysis.QueryInput]().FieldByName("Params")
	doc := f.Tag.Get("doc")
	for _, want := range []string{
		fmt.Sprintf("at most %s characters", thousands(analysis.QueryMaxParam)),
		fmt.Sprintf("at most %s bytes percent-encoded", thousands(analysis.QueryMaxEncoded)),
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("the param doc %q does not say %q", doc, want)
		}
	}
	if items := f.Tag.Get("maxItems"); items != strconv.Itoa(analysis.QueryMaxParams) {
		t.Errorf("maxItems %s, want %d", items, analysis.QueryMaxParams)
	}
}

// thousands writes n with commas between its groups of three digits.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
