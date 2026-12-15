package deal

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/chaordic-io/crm/server/internal/command"
	"github.com/chaordic-io/crm/server/internal/money"
	"github.com/chaordic-io/crm/server/internal/pipeline"
)

// MaxAmountMinor is the largest amount a deal takes or is worth, in minor units (10^15: ten trillion
// euros).
const MaxAmountMinor int64 = 1_000_000_000_000_000

// MaxExactMinor is the largest amount the API answers (2^53-1): every amount it sends, a deal's
// total contract value and a board's totals included, stays exact as a JSON number in a browser,
// whose numbers are IEEE doubles. Larger ones are refused (amount_out_of_range), never rounded.
const MaxExactMinor int64 = 1<<53 - 1

// Bounds of the motion fields.
const (
	// MaxMonths bounds a retainer's months and a contract's term.
	MaxMonths = 600
	// MaxSeats bounds a SaaS deal's seats.
	MaxSeats = 10_000_000
	// MaxPlan is the longest plan name, in characters.
	MaxPlan = 100
	// UnitsScale is the most digits estimated units have after the point; maxUnits is the bound
	// (exclusive) of their whole part.
	UnitsScale = 2
	maxUnits   = 10_000_000_000
)

// FeeType is how consulting work is charged (docs/SPEC.md §3.4).
type FeeType string

// The fee types.
const (
	FeeFixed            FeeType = "fixed"
	FeeTimeAndMaterials FeeType = "time_and_materials"
	FeeRetainer         FeeType = "retainer"
)

// RateUnit is what a consulting rate is per.
type RateUnit string

// The rate units.
const (
	RateDay  RateUnit = "day"
	RateHour RateUnit = "hour"
)

// Motion is a deal's motion fields (docs/SPEC.md §3.4): only those of the deal's motion type are set,
// and of a consulting deal only those of its fee type (and the expected start). Amounts are minor
// units of the deal's currency; dates are YYYY-MM-DD. The tags carry the bounds Check applies
// (amounts up to MaxAmountMinor, units below maxUnits with at most UnitsScale places), so the
// published schema refuses what Check refuses.
type Motion struct {
	FeeType         FeeType        `json:"feeType,omitempty" enum:"fixed,time_and_materials,retainer" doc:"consulting: how the work is charged"`
	FixedFeeMinor   *int64         `json:"fixedFeeMinor,omitempty" minimum:"0" maximum:"1000000000000000" doc:"consulting, fixed: the fee"`
	RateMinor       *int64         `json:"rateMinor,omitempty" minimum:"0" maximum:"1000000000000000" doc:"consulting, time_and_materials: the rate per unit"`
	RateUnit        RateUnit       `json:"rateUnit,omitempty" enum:"day,hour" doc:"consulting, time_and_materials: what the rate is per"`
	EstimatedUnits  *money.Decimal `json:"estimatedUnits,omitempty" pattern:"^0*[0-9]{1,10}(\\.[0-9]{1,2})?$" maxLength:"40" doc:"consulting, time_and_materials: the days or hours expected, a decimal as a string with at most 2 digits after the point (\"12.5\")"`
	MonthlyFeeMinor *int64         `json:"monthlyFeeMinor,omitempty" minimum:"0" maximum:"1000000000000000" doc:"consulting, retainer: the fee per month"`
	RetainerMonths  *int           `json:"retainerMonths,omitempty" minimum:"1" maximum:"600" doc:"consulting, retainer: the months it runs"`
	ExpectedStart   string         `json:"expectedStart,omitempty" format:"date" doc:"consulting: when the work is expected to start"`
	ProductID       *uuid.UUID     `json:"productId,omitempty" doc:"saas_sales: a product of the deal's business line"`
	Plan            string         `json:"plan,omitempty" maxLength:"100" doc:"saas_sales: the plan's name"`
	Seats           *int           `json:"seats,omitempty" minimum:"1" maximum:"10000000" doc:"saas_sales"`
	MRRMinor        *int64         `json:"mrrMinor,omitempty" minimum:"0" maximum:"1000000000000000" doc:"saas_sales: the monthly recurring revenue"`
	TermMonths      *int           `json:"termMonths,omitempty" minimum:"1" maximum:"600" doc:"saas_sales: the contract's term"`
	TrialStart      string         `json:"trialStart,omitempty" format:"date" doc:"saas_sales"`
	TrialEnd        string         `json:"trialEnd,omitempty" format:"date" doc:"saas_sales: on or after trialStart"`
	AmountMinor     *int64         `json:"amountMinor,omitempty" minimum:"0" maximum:"1000000000000000" doc:"generic: the value, entered by hand"`
}

// field is one motion field: its name in the API, whether it is given, and the motion type (and, for
// consulting, the fee type) it belongs to.
type field struct {
	name   string
	given  bool
	motion pipeline.MotionType
	fee    FeeType
}

func (m *Motion) fields() []field {
	c, s, g := pipeline.MotionConsulting, pipeline.MotionSaaSSales, pipeline.MotionGeneric
	return []field{
		{"feeType", m.FeeType != "", c, ""},
		{"fixedFeeMinor", m.FixedFeeMinor != nil, c, FeeFixed},
		{"rateMinor", m.RateMinor != nil, c, FeeTimeAndMaterials},
		{"rateUnit", m.RateUnit != "", c, FeeTimeAndMaterials},
		{"estimatedUnits", m.EstimatedUnits != nil, c, FeeTimeAndMaterials},
		{"monthlyFeeMinor", m.MonthlyFeeMinor != nil, c, FeeRetainer},
		{"retainerMonths", m.RetainerMonths != nil, c, FeeRetainer},
		{"expectedStart", m.ExpectedStart != "", c, ""},
		{"productId", m.ProductID != nil, s, ""},
		{"plan", m.Plan != "", s, ""},
		{"seats", m.Seats != nil, s, ""},
		{"mrrMinor", m.MRRMinor != nil, s, ""},
		{"termMonths", m.TermMonths != nil, s, ""},
		{"trialStart", m.TrialStart != "", s, ""},
		{"trialEnd", m.TrialEnd != "", s, ""},
		{"amountMinor", m.AmountMinor != nil, g, ""},
	}
}

// Check returns every reason the motion fields are not ones of a deal of the motion type: a field of
// another motion type or fee type, a fee type, rate unit, amount, count, decimal or date out of its
// range. nil: they are.
func (m *Motion) Check(motion pipeline.MotionType) []string {
	var reasons []string
	for _, f := range m.fields() {
		switch {
		case !f.given:
		case f.motion != motion:
			reasons = append(reasons, fmt.Sprintf("motion.%s: a field of %s deals, not of %s deals", f.name, f.motion, motion))
		case f.fee != "" && m.FeeType != f.fee:
			reasons = append(reasons, fmt.Sprintf("motion.%s: a field of the fee type %s only", f.name, f.fee))
		}
	}
	if m.FeeType != "" && m.FeeType != FeeFixed && m.FeeType != FeeTimeAndMaterials && m.FeeType != FeeRetainer {
		reasons = append(reasons, "motion.feeType: not a fee type")
	}
	if m.RateUnit != "" && m.RateUnit != RateDay && m.RateUnit != RateHour {
		reasons = append(reasons, "motion.rateUnit: not a rate unit")
	}
	for _, a := range m.amounts() {
		if a.v != nil && (*a.v < 0 || *a.v > MaxAmountMinor) {
			reasons = append(reasons, fmt.Sprintf("motion.%s: an amount from 0 to %d minor units", a.name, MaxAmountMinor))
		}
	}
	reasons = append(reasons, checkCount("retainerMonths", m.RetainerMonths, MaxMonths)...)
	reasons = append(reasons, checkCount("termMonths", m.TermMonths, MaxMonths)...)
	reasons = append(reasons, checkCount("seats", m.Seats, MaxSeats)...)
	if u := m.EstimatedUnits; u != nil && (u.Sign() < 0 || u.Scale() > UnitsScale || u.Cmp(money.DecimalFromInt(maxUnits)) >= 0) {
		reasons = append(reasons, fmt.Sprintf("motion.estimatedUnits: 0 to under %d, with at most %d digits after the point", maxUnits, UnitsScale))
	}
	if m.Plan != "" && (strings.TrimSpace(m.Plan) == "" || len([]rune(strings.TrimSpace(m.Plan))) > MaxPlan) {
		reasons = append(reasons, fmt.Sprintf("motion.plan: 1 to %d characters", MaxPlan))
	}
	if command.HasControl(m.Plan) {
		reasons = append(reasons, "motion.plan: holds a control character")
	}
	if _, err := parseDate(m.ExpectedStart); err != nil {
		reasons = append(reasons, "motion.expectedStart: "+err.Error())
	}
	start, err := parseDate(m.TrialStart)
	if err != nil {
		reasons = append(reasons, "motion.trialStart: "+err.Error())
	}
	end, err := parseDate(m.TrialEnd)
	if err != nil {
		reasons = append(reasons, "motion.trialEnd: "+err.Error())
	}
	if start != nil && end != nil && end.Before(*start) {
		reasons = append(reasons, "motion.trialEnd: on or after trialStart")
	}
	return reasons
}

// amount is a motion field that is an amount of minor units of the deal's currency.
type amount struct {
	name string
	v    *int64
}

// amounts are the motion's amount fields, set or not.
func (m *Motion) amounts() []amount {
	return []amount{
		{"fixedFeeMinor", m.FixedFeeMinor},
		{"rateMinor", m.RateMinor},
		{"monthlyFeeMinor", m.MonthlyFeeMinor},
		{"mrrMinor", m.MRRMinor},
		{"amountMinor", m.AmountMinor},
	}
}

func checkCount(name string, v *int, most int) []string {
	if v != nil && (*v < 1 || *v > most) {
		return []string{fmt.Sprintf("motion.%s: 1 to %d", name, most)}
	}
	return nil
}

// errNotADate is a date that is not YYYY-MM-DD, or not a real one.
var errNotADate = errors.New("a real date as YYYY-MM-DD")

// parseDate reads a YYYY-MM-DD date; "" is none (nil).
func parseDate(s string) (*time.Time, error) {
	if s == "" {
		return nil, nil //nolint:nilnil // no date is a valid answer, not a failure
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return nil, errNotADate
	}
	return &t, nil
}

// Valuation is a deal's value as its motion computes it (docs/SPEC.md R-3.4.1): Value in minor units
// of the deal's currency (the ARR of a SaaS deal), TCV the total contract value of a SaaS deal with a
// term, and Incomplete the fields the value still needs (it is 0 until they are given).
type Valuation struct {
	Value      int64
	TCV        *int64
	Incomplete []string
}

// ErrAmountOutOfRange is a value beyond MaxAmountMinor, or a total contract value beyond
// MaxExactMinor.
var ErrAmountOutOfRange = command.Invalid(money.CodeOutOfRange,
	fmt.Sprintf("the deal's value is beyond %d minor units, or its total contract value beyond %d", MaxAmountMinor, MaxExactMinor))

// Value computes a deal's value from its motion fields, which Check accepted: a fixed fee; rate ×
// estimated units (rounded half to even); monthly fee × retainer months; ARR = MRR × 12, with TCV =
// MRR × term months; or the amount entered by hand. A value beyond MaxAmountMinor, or a TCV beyond
// MaxExactMinor, is ErrAmountOutOfRange.
func Value(motion pipeline.MotionType, m *Motion) (Valuation, error) {
	var (
		v   Valuation
		err error
	)
	missing := func(names ...string) { v.Incomplete = append(v.Incomplete, names...) }
	switch motion {
	case pipeline.MotionConsulting:
		err = consultingValue(m, &v, missing)
	case pipeline.MotionSaaSSales:
		if m.MRRMinor == nil {
			missing("mrrMinor")
			break
		}
		if v.Value, err = money.MulInt(*m.MRRMinor, 12); err != nil {
			break
		}
		if m.TermMonths != nil {
			tcv, tcvErr := money.MulInt(*m.MRRMinor, int64(*m.TermMonths))
			v.TCV, err = &tcv, tcvErr
		}
	case pipeline.MotionGeneric:
		if m.AmountMinor == nil {
			missing("amountMinor")
		} else {
			v.Value = *m.AmountMinor
		}
	default:
		return Valuation{}, fmt.Errorf("deal: no value for the motion type %q", motion)
	}
	if errors.Is(err, money.ErrOutOfRange) || v.Value > MaxAmountMinor || (v.TCV != nil && *v.TCV > MaxExactMinor) {
		return Valuation{}, ErrAmountOutOfRange
	}
	if err != nil {
		return Valuation{}, fmt.Errorf("deal: value: %w", err)
	}
	return v, nil
}

func consultingValue(m *Motion, v *Valuation, missing func(...string)) error {
	var err error
	switch m.FeeType {
	case FeeFixed:
		if m.FixedFeeMinor == nil {
			missing("fixedFeeMinor")
			return nil
		}
		v.Value = *m.FixedFeeMinor
	case FeeTimeAndMaterials:
		if m.RateMinor == nil {
			missing("rateMinor")
		}
		if m.EstimatedUnits == nil {
			missing("estimatedUnits")
		}
		if m.RateMinor != nil && m.EstimatedUnits != nil {
			v.Value, err = money.MulRound(*m.RateMinor, *m.EstimatedUnits)
		}
	case FeeRetainer:
		if m.MonthlyFeeMinor == nil {
			missing("monthlyFeeMinor")
		}
		if m.RetainerMonths == nil {
			missing("retainerMonths")
		}
		if m.MonthlyFeeMinor != nil && m.RetainerMonths != nil {
			v.Value, err = money.MulInt(*m.MonthlyFeeMinor, int64(*m.RetainerMonths))
		}
	default:
		missing("feeType")
	}
	return err //nolint:wrapcheck // Value says what failed
}

// Weighted is a value weighted by its stage's win probability (0-100 %), rounded half to even
// (docs/assumptions/crm-core.md#a11: no per-deal probability).
func Weighted(value int64, winProbability int) (int64, error) {
	w, err := money.MulRound(value, money.Percent(int64(winProbability)))
	if err != nil {
		return 0, fmt.Errorf("deal: weighted value: %w", err)
	}
	return w, nil
}
