// Package report is the reports' query layer (docs/SPEC.md §3.16): figures over the deals a reader may
// see, computed in SQL inside one read-only REPEATABLE READ tenant transaction and answered as typed
// query answers, for REST and (through the query definitions) MCP alike. Money stays exact and
// unconverted: every amount is keyed by its currency and value kind and never added across keys.
// Package model holds a pure reference implementation the tests compare it with; package period
// resolves periods and buckets.
package report

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/deal"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/store"
	"github.com/chaordic-io/crm/server/internal/store/db"
)

// Kind is what a deal's value measures (docs/SPEC.md R-3.16.3): the ARR of a saas_sales deal, or the
// contract value of a consulting or generic deal. Figures of different kinds are never added.
type Kind string

// The value kinds.
const (
	KindARR      Kind = "arr"
	KindContract Kind = "contract"
)

// MoneyFigure is the money of some deals in one currency and of one kind.
type MoneyFigure struct {
	Currency      money.Code `json:"currency" doc:"The ISO 4217 code"`
	Kind          Kind       `json:"kind" enum:"arr,contract" doc:"arr: the ARR of saas_sales deals; contract: the value of consulting and generic deals. Never added to each other."`
	TotalMinor    int64      `json:"totalMinor" doc:"The sum of their values, in minor units"`
	WeightedMinor int64      `json:"weightedMinor" doc:"The sum of their weighted values (each value × its stage's win probability, rounded half to even), in minor units"`
}

// DealFigures are the count of some deals and their money per currency and kind.
type DealFigures struct {
	Count    int           `json:"count" doc:"The deals, whatever their currency and kind"`
	Unpriced int           `json:"unpriced" doc:"Of them, the deals whose value still lacks a motion field (counted, adding 0)"`
	Values   []MoneyFigure `json:"values" nullable:"false" doc:"Per currency and kind, by currency, then kind; never added across"`
}

// The refusals and failures of the reports.
var (
	// ErrMemberNotFound is an owner filter naming no member of the workspace.
	ErrMemberNotFound = command.NotFound("member_not_found", "no such member of this workspace")
	// ErrFigureOutOfRange is a figure beyond deal.MaxExactMinor, which the API cannot answer exactly.
	ErrFigureOutOfRange = command.Invalid(money.CodeOutOfRange,
		fmt.Sprintf("a figure of the report is beyond %d minor units; narrow it by line, pipeline or owner", deal.MaxExactMinor))
	// ErrTimeout is a report that ran past its statement timeout: at the sizes the CRM is built for, a
	// performance bug, so a failure of the server rather than an expected outcome. Adapters answer it
	// as unavailable with its code, report_timeout (HTTP 503, docs/SPEC.md R-3.16.6).
	ErrTimeout error = timeoutError{}
	// errNoActor is a bug in the caller: a report needs the actor it reads for.
	errNoActor = errors.New("report: a report needs an actor with a workspace")
)

// CodeTimeout is the code of ErrTimeout.
const CodeTimeout = "report_timeout"

// timeoutError is ErrTimeout's type: a failure the client may retry later, with its code.
type timeoutError struct{}

func (timeoutError) Error() string { return "report: the report ran past its statement timeout" }

// Unavailable is the code an adapter answers it with (httpapi: 503).
func (timeoutError) Unavailable() string { return CodeTimeout }

// DefaultTimeout bounds each statement of a report.
const DefaultTimeout = 10 * time.Second

// Reader runs the reports in the actor's workspace, over the deals of the lines the actor may see
// (docs/SPEC.md R-2.6).
type Reader struct {
	store   *store.Store
	timeout time.Duration
	now     func() time.Time
}

// Option configures a Reader.
type Option func(*Reader)

// WithTimeout sets the statement timeout of the reports (tests).
func WithTimeout(d time.Duration) Option { return func(r *Reader) { r.timeout = d } }

// WithClock sets the clock today and the default period are read from (tests).
func WithClock(now func() time.Time) Option { return func(r *Reader) { r.now = now } }

// NewReader reads through the store, with DefaultTimeout and the real clock unless options set others.
func NewReader(st *store.Store, opts ...Option) *Reader {
	r := &Reader{store: st, timeout: DefaultTimeout, now: time.Now}
	for _, o := range opts {
		o(r)
	}
	return r
}

// read runs fn in one read-only REPEATABLE READ transaction scoped to the actor's workspace, with the
// reader's statement timeout, and gives it the moment the transaction reads as of. A statement past the
// timeout is ErrTimeout.
func (r *Reader) read(ctx context.Context, actor *command.Actor, fn func(q *db.Queries, asOf time.Time) error) error {
	if actor == nil || actor.Workspace == uuid.Nil {
		return errNoActor
	}
	err := r.store.ReadTenant(ctx, actor.Workspace, func(q *db.Queries, _ pgx.Tx) error {
		begin, err := q.ReportBegin(ctx, fmt.Sprintf("%dms", r.timeout.Milliseconds()))
		if err != nil {
			return fmt.Errorf("begin the report: %w", err)
		}
		return fn(q, begin.AsOf)
	})
	switch {
	case store.StatementTimeout(err):
		return fmt.Errorf("%w: %w", ErrTimeout, err)
	case err != nil:
		return fmt.Errorf("report: read: %w", err)
	}
	return nil
}

// valueKey is what money figures are keyed by.
type valueKey struct {
	currency string
	kind     Kind
}

// amounts are the exact sums of one key, and how many deals they are of.
type amounts struct {
	count           int64
	total, weighted big.Int
}

// sums accumulates figures exactly, in big integers, until they are answered.
type sums struct {
	count, unpriced int64
	values          map[valueKey]*amounts
}

func newSums() *sums { return &sums{values: map[valueKey]*amounts{}} }

// add adds deals: their count, unpriced count, and value and weighted sums (decimal integers, as SQL
// sends numeric sums) in a currency and kind.
func (s *sums) add(count, unpriced int64, currency string, kind Kind, total, weighted string) error {
	s.count += count
	s.unpriced += unpriced
	k := valueKey{currency: currency, kind: kind}
	a := s.values[k]
	if a == nil {
		a = &amounts{}
		s.values[k] = a
	}
	a.count += count
	for _, v := range []struct {
		sum  *big.Int
		text string
	}{{&a.total, total}, {&a.weighted, weighted}} {
		n, ok := new(big.Int).SetString(v.text, 10)
		if !ok {
			return fmt.Errorf("report: the sum %q is not an integer", v.text)
		}
		v.sum.Add(v.sum, n)
	}
	return nil
}

// maxExact is deal.MaxExactMinor, for comparing sums.
var maxExact = big.NewInt(deal.MaxExactMinor)

// figures are the sums as answered, values by currency then kind; ErrFigureOutOfRange when one is
// beyond what the API answers exactly.
func (s *sums) figures() (DealFigures, error) {
	out := DealFigures{Count: int(s.count), Unpriced: int(s.unpriced), Values: make([]MoneyFigure, 0, len(s.values))}
	for _, k := range s.keys() {
		a := s.values[k]
		if a.total.Cmp(maxExact) > 0 || a.weighted.Cmp(maxExact) > 0 {
			return DealFigures{}, ErrFigureOutOfRange
		}
		out.Values = append(out.Values, MoneyFigure{Currency: money.Code(k.currency), Kind: k.kind, TotalMinor: a.total.Int64(), WeightedMinor: a.weighted.Int64()})
	}
	return out, nil
}

// keys are the sums' keys, by currency, then kind.
func (s *sums) keys() []valueKey {
	keys := make([]valueKey, 0, len(s.values))
	for k := range s.values {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b valueKey) int {
		return cmp.Or(strings.Compare(a.currency, b.currency), strings.Compare(string(a.kind), string(b.kind)))
	})
	return keys
}

// AmountFigure is the money of some closed deals in one currency and of one kind.
type AmountFigure struct {
	Currency    money.Code `json:"currency" doc:"The ISO 4217 code"`
	Kind        Kind       `json:"kind" enum:"arr,contract" doc:"arr: the ARR of saas_sales deals; contract: the value of consulting and generic deals. Never added to each other."`
	AmountMinor int64      `json:"amountMinor" doc:"The sum of their values, in minor units"`
}

// ClosedFigures are the count of some closed deals and their money per currency and kind (a closed
// deal has no weighted value).
type ClosedFigures struct {
	Count    int            `json:"count" doc:"The deals, whatever their currency and kind"`
	Unpriced int            `json:"unpriced" doc:"Of them, the deals whose value still lacks a motion field (counted, adding 0)"`
	Values   []AmountFigure `json:"values" nullable:"false" doc:"Per currency and kind, by currency, then kind; never added across"`
}

// closed are the sums as closed deals' figures: their totals, without weighted values.
func (s *sums) closed() (ClosedFigures, error) {
	out := ClosedFigures{Count: int(s.count), Unpriced: int(s.unpriced), Values: make([]AmountFigure, 0, len(s.values))}
	for _, k := range s.keys() {
		a := s.values[k]
		if a.total.Cmp(maxExact) > 0 {
			return ClosedFigures{}, ErrFigureOutOfRange
		}
		out.Values = append(out.Values, AmountFigure{Currency: money.Code(k.currency), Kind: k.kind, AmountMinor: a.total.Int64()})
	}
	return out, nil
}

// roundDiv is num / den rounded half to even, den > 0.
func roundDiv(num, den *big.Int) *big.Int {
	q, r := new(big.Int).QuoRem(num, den, new(big.Int))
	twice := new(big.Int).Abs(r)
	twice.Lsh(twice, 1)
	if c := twice.Cmp(den); c > 0 || (c == 0 && q.Bit(0) == 1) {
		if num.Sign() < 0 {
			q.Sub(q, big.NewInt(1))
		} else {
			q.Add(q, big.NewInt(1))
		}
	}
	return q
}

// decimal is n / 10^places as a decimal string with exactly that many places.
func decimal(n *big.Int, places int) string {
	sign, abs := "", new(big.Int).Abs(n)
	if n.Sign() < 0 {
		sign = "-"
	}
	digits := abs.String()
	if len(digits) <= places {
		digits = strings.Repeat("0", places-len(digits)+1) + digits
	}
	return sign + digits[:len(digits)-places] + "." + digits[len(digits)-places:]
}

// Rate is a share of deals or money (docs/SPEC.md R-3.16.8): numerator / denominator.
type Rate struct {
	Value       *string `json:"value" doc:"numerator / denominator, in [0, 1], rounded half to even to 4 places, as a decimal string (never a float); null when the denominator is 0"`
	Numerator   int64   `json:"numerator" doc:"What is counted (deals, or minor units)"`
	Denominator int64   `json:"denominator" doc:"Out of what (deals, or minor units)"`
}

// RatePlaces is how many decimal places a rate is answered with.
const RatePlaces = 4

// newRate is the rate num / den; ErrFigureOutOfRange when either is beyond what the API answers
// exactly.
func newRate(num, den *big.Int) (Rate, error) {
	if num.Cmp(maxExact) > 0 || den.Cmp(maxExact) > 0 {
		return Rate{}, ErrFigureOutOfRange
	}
	r := Rate{Numerator: num.Int64(), Denominator: den.Int64()}
	if den.Sign() > 0 {
		v := decimal(roundDiv(new(big.Int).Mul(num, pow10(RatePlaces)), den), RatePlaces)
		r.Value = &v
	}
	return r, nil
}

func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }
