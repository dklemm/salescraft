package model

import (
	"math/big"
	"slices"
	"time"

	"github.com/google/uuid"
)

// Span is a bucket of a period: the dates From to To (YYYY-MM-DD, both included) and the instants
// [Start, End).
type Span struct {
	From, To   string
	Start, End time.Time
}

func (s *Span) holds(t time.Time) bool { return !t.Before(s.Start) && t.Before(s.End) }

func (s *Span) holdsDate(d string) bool { return d >= s.From && d <= s.To }

// ForecastFigures are the won and open deals of a bucket, a row or the period (won deals weigh 0).
type ForecastFigures struct {
	Won, Open Figures
}

// ForecastBucket is a bucket of the forecast and its rows.
type ForecastBucket struct {
	ForecastFigures
	Rows map[uuid.UUID]ForecastFigures
}

// Forecast is the forecast: its buckets, their total, and the open deals apart.
type Forecast struct {
	Buckets                  []ForecastBucket
	Total                    ForecastFigures
	Overdue, Undated         Figures
	OverdueRows, UndatedRows map[uuid.UUID]Figures
}

// ForecastReport is the forecast over the buckets, on the date today: per bucket the deals won in it
// (close time in it) and the open deals whose expected close date is in it and not before today; apart
// the open deals expected before today, and those without a date. Rows by the grouping (none: none).
func ForecastReport(ws *Workspace, scope Scope, f Filter, groupBy string, buckets []Span, today string) Forecast {
	weights := map[uuid.UUID]int{}
	for _, s := range ws.Stages {
		weights[s.ID] = s.WinProbability
	}
	out := Forecast{Buckets: make([]ForecastBucket, len(buckets)), OverdueRows: map[uuid.UUID]Figures{}, UndatedRows: map[uuid.UUID]Figures{}}
	for i := range out.Buckets {
		out.Buckets[i].Rows = map[uuid.UUID]ForecastFigures{}
	}
	grouped := groupBy != "none" && groupBy != ""
	for i := range ws.Deals {
		d := &ws.Deals[i]
		if !keeps(d, scope, f) {
			continue
		}
		id := group(d, groupBy)
		switch {
		case d.Status == "won":
			for b := range buckets {
				if buckets[b].holds(d.ClosedAt) {
					out.Total.Won.add(d, 0)
					out.Buckets[b].Won.add(d, 0)
					if grouped {
						r := out.Buckets[b].Rows[id]
						r.Won.add(d, 0)
						out.Buckets[b].Rows[id] = r
					}
				}
			}
		case d.Status != "open":
		case d.ExpectedClose == "":
			out.Undated.add(d, Weighted(d.Value, weights[d.Stage]))
			if grouped {
				r := out.UndatedRows[id]
				r.add(d, Weighted(d.Value, weights[d.Stage]))
				out.UndatedRows[id] = r
			}
		case d.ExpectedClose < today:
			out.Overdue.add(d, Weighted(d.Value, weights[d.Stage]))
			if grouped {
				r := out.OverdueRows[id]
				r.add(d, Weighted(d.Value, weights[d.Stage]))
				out.OverdueRows[id] = r
			}
		default:
			for b := range buckets {
				if buckets[b].holdsDate(d.ExpectedClose) {
					w := Weighted(d.Value, weights[d.Stage])
					out.Total.Open.add(d, w)
					out.Buckets[b].Open.add(d, w)
					if grouped {
						r := out.Buckets[b].Rows[id]
						r.Open.add(d, w)
						out.Buckets[b].Rows[id] = r
					}
				}
			}
		}
	}
	return out
}

// WinLossMoney is the closed deals of a currency and kind.
type WinLossMoney struct {
	Won, Lost           int
	WonMinor, LostMinor int64
	// ByValue is WonMinor / (WonMinor + LostMinor) to 4 places, "" when that is 0.
	ByValue string
	// Average is WonMinor / Won, rounded half to even; nil without won deals.
	Average *int64
}

// WinLossFigures are the closed deals of the period, a bucket or a row.
type WinLossFigures struct {
	Won, Lost, Unpriced int
	// WinRate is Won / (Won + Lost) to 4 places, "" when nothing closed.
	WinRate string
	Money   map[Key]WinLossMoney
	// CycleDeals are the won deals measured; Median and Mean their cycles in days to 1 place ("" without).
	CycleDeals   int
	Median, Mean string
}

// WinLossBucket is a bucket of the series and its rows.
type WinLossBucket struct {
	WinLossFigures
	Rows map[uuid.UUID]WinLossFigures
}

// WinLoss is the won/lost report.
type WinLoss struct {
	Total       WinLossFigures
	Rows        map[uuid.UUID]WinLossFigures
	Series      []WinLossBucket
	LostReasons map[uuid.UUID]Figures
}

// WinLossReport is the deals won or lost in the period (the buckets' span), their rows by the grouping
// and, per bucket, the series (a series is asked for with series).
func WinLossReport(ws *Workspace, scope Scope, f Filter, groupBy string, buckets []Span, series bool) WinLoss {
	whole := Span{Start: buckets[0].Start, End: buckets[len(buckets)-1].End}
	var closed []*Deal
	for i := range ws.Deals {
		d := &ws.Deals[i]
		if (d.Status == "won" || d.Status == "lost") && keeps(d, scope, f) && whole.holds(d.ClosedAt) {
			closed = append(closed, d)
		}
	}
	rows := func(deals []*Deal) map[uuid.UUID]WinLossFigures {
		out := map[uuid.UUID]WinLossFigures{}
		if groupBy == "none" || groupBy == "" {
			return out
		}
		byGroup := map[uuid.UUID][]*Deal{}
		for _, d := range deals {
			byGroup[group(d, groupBy)] = append(byGroup[group(d, groupBy)], d)
		}
		for id, ds := range byGroup {
			out[id] = winLossOf(ds)
		}
		return out
	}
	out := WinLoss{Total: winLossOf(closed), Rows: rows(closed), LostReasons: map[uuid.UUID]Figures{}}
	for _, d := range closed {
		if d.Status == "lost" {
			r := out.LostReasons[d.LostReason]
			r.add(d, 0)
			out.LostReasons[d.LostReason] = r
		}
	}
	if series {
		for i := range buckets {
			var in []*Deal
			for _, d := range closed {
				if buckets[i].holds(d.ClosedAt) {
					in = append(in, d)
				}
			}
			out.Series = append(out.Series, WinLossBucket{WinLossFigures: winLossOf(in), Rows: rows(in)})
		}
	}
	return out
}

// microsPerDay is a day of 24 hours in microseconds.
const microsPerDay = 86_400_000_000

func winLossOf(deals []*Deal) WinLossFigures {
	out := WinLossFigures{Money: map[Key]WinLossMoney{}}
	var cycles []int64
	for _, d := range deals {
		k := Key{Currency: d.Currency, Kind: Kind(d.Motion)}
		m := out.Money[k]
		if d.Status == "won" {
			out.Won++
			m.Won++
			m.WonMinor = mustAdd(m.WonMinor, d.Value)
			cycles = append(cycles, d.ClosedAt.Sub(d.CreatedAt).Microseconds())
		} else {
			out.Lost++
			m.Lost++
			m.LostMinor = mustAdd(m.LostMinor, d.Value)
		}
		if d.Unpriced {
			out.Unpriced++
		}
		out.Money[k] = m
	}
	out.WinRate = Round(big.NewRat(int64(out.Won), max(1, int64(out.Won+out.Lost))), 4)
	if out.Won+out.Lost == 0 {
		out.WinRate = ""
	}
	for k, m := range out.Money {
		if m.WonMinor+m.LostMinor > 0 {
			m.ByValue = Round(big.NewRat(m.WonMinor, m.WonMinor+m.LostMinor), 4)
		}
		if m.Won > 0 {
			avg, ok := new(big.Int).SetString(Round(big.NewRat(m.WonMinor, int64(m.Won)), 0), 10)
			if !ok {
				panic("an average is an integer")
			}
			a := avg.Int64()
			m.Average = &a
		}
		out.Money[k] = m
	}
	if out.CycleDeals = len(cycles); len(cycles) > 0 {
		slices.Sort(cycles)
		n := len(cycles)
		median := new(big.Rat).SetFrac64(cycles[(n-1)/2]+cycles[n/2], 2*microsPerDay)
		var sum big.Int
		for _, c := range cycles {
			sum.Add(&sum, big.NewInt(c))
		}
		mean := new(big.Rat).SetFrac(&sum, big.NewInt(int64(n)*microsPerDay))
		out.Median, out.Mean = Round(median, 1), Round(mean, 1)
	}
	return out
}

// Round is r rounded half to even to the places, as a decimal string ("2", "0.5000", "-1.5").
func Round(r *big.Rat, places int) string {
	scaled := new(big.Rat).Mul(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)))
	n := new(big.Int).Quo(scaled.Num(), scaled.Denom()) // towards zero
	frac := new(big.Rat).Sub(scaled, new(big.Rat).SetInt(n))
	half := big.NewRat(1, 2)
	if c := new(big.Rat).Abs(frac).Cmp(half); c > 0 || (c == 0 && n.Bit(0) == 1) {
		if scaled.Sign() < 0 {
			n.Sub(n, big.NewInt(1))
		} else {
			n.Add(n, big.NewInt(1))
		}
	}
	text := new(big.Int).Abs(n).String()
	if places > 0 {
		for len(text) <= places {
			text = "0" + text
		}
		text = text[:len(text)-places] + "." + text[len(text)-places:]
	}
	if n.Sign() < 0 {
		text = "-" + text
	}
	return text
}
