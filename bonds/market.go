package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// CBR publishes annual rates in percent at these tenors in years.
var tenors = [...]float64{0.25, 0.5, 0.75, 1, 2, 3, 5, 7, 10, 15, 20, 30}

type curve struct {
	Date  string     `json:"date"`
	Rates []*float64 `json:"rates_pct"`
}

func (c curve) rate(days int) (float64, bool) {
	years := float64(days) / 365
	if years < tenors[0] || years > tenors[len(tenors)-1] {
		return 0, false
	}
	i, exact := slices.BinarySearch(tenors[:], years)
	if exact {
		return *c.Rates[i], true
	}
	weight := (years - tenors[i-1]) / (tenors[i] - tenors[i-1])
	return *c.Rates[i-1] + weight*(*c.Rates[i]-*c.Rates[i-1]), true
}

const (
	issDaily = "MOEX_ISS_WAP"
	mirror   = "ISS_MIRROR_INTRADAY"
)

type marketData struct {
	Source string  `json:"source"`
	URL    string  `json:"source_url"`
	Date   string  `json:"trade_date"`
	AsOf   string  `json:"observed_at,omitempty"`
	Curve  curve   `json:"ofz_curve"`
	Quotes []quote `json:"quotes"`
}

// Only RUB instruments on TQCB are imported. Absence of a trade, a missing
// field and a numeric zero are different observations.
type quote struct {
	ISIN      string   `json:"isin"`
	Maturity  string   `json:"maturity"`
	Option    string   `json:"option_or_early_yield_date,omitempty"`
	Coupon    string   `json:"coupon_details,omitempty"`
	LastTrade string   `json:"last_trade_date,omitempty"`
	Price     *float64 `json:"price_pct"`
	Yield     *float64 `json:"yield_pct"`
	Days      *int     `json:"duration_days"`
	Turnover  *float64 `json:"turnover_rub"`
	Trades    *int     `json:"trades,omitempty"`
}

var moscow = time.FixedZone("MSK", 3*60*60)

func (m marketData) index() (map[string]*quote, error) {
	if _, err := time.Parse(time.DateOnly, m.Date); err != nil || m.Date != m.Curve.Date {
		return nil, fmt.Errorf("mismatched or invalid market and curve dates: %q / %q", m.Date, m.Curve.Date)
	}
	if m.Source == mirror {
		stamp, err := time.Parse(time.RFC3339, m.AsOf)
		if err != nil || stamp.In(moscow).Format(time.DateOnly) != m.Date {
			return nil, fmt.Errorf("mirror timestamp %q does not match %s in Moscow", m.AsOf, m.Date)
		}
		// The archive has a collection timestamp, but no per-trade date.
		// Overnight snapshots can still show yesterday's volume and price.
		if stamp.In(moscow).Hour() < 7 {
			return nil, fmt.Errorf("overnight mirror snapshot %s, trade date uncertain", m.AsOf)
		}
	} else if m.Source != issDaily {
		return nil, fmt.Errorf("unknown market source %q", m.Source)
	}
	if len(m.Curve.Rates) != len(tenors) || slices.Contains(m.Curve.Rates, nil) || len(m.Quotes) == 0 {
		return nil, fmt.Errorf("incomplete OFZ curve or empty market")
	}
	quotes := make(map[string]*quote, len(m.Quotes))
	for i := range m.Quotes {
		q := &m.Quotes[i]
		if q.ISIN == "" || quotes[q.ISIN] != nil {
			return nil, fmt.Errorf("missing or duplicate TQCB identifier %q", q.ISIN)
		}
		quotes[q.ISIN] = q
	}
	return quotes, nil
}

type observation struct {
	Issuer   *issuer  `json:"-"`
	Issue    issue    `json:"issue"`
	Quote    *quote   `json:"quote"`
	Status   string   `json:"market_status"`
	OFZ      *float64 `json:"ofz_pct"`
	Spread   *float64 `json:"spread_bp"`
	Selected bool     `json:"selected"`
}

// Exclude early exercise and ambiguous yield horizons. Never fill a missing
// trade with a previous price or substitute maturity for Macaulay duration.
func (o *observation) measure(m marketData, minimum int64) string {
	q := o.Quote
	if o.Issue.ISIN == "" {
		return "NO_ISIN"
	}
	if q == nil {
		return "NO_QUOTE"
	}
	maturity, err := time.Parse(time.DateOnly, q.Maturity)
	if err != nil {
		return "NO_MATURITY"
	}
	switch {
	case q.Maturity <= m.Date:
		return "MATURED"
	case q.LastTrade != "" && q.LastTrade != m.Date:
		return "STALE_TRADE"
	case q.Turnover == nil || (m.Source == issDaily && q.Trades == nil):
		return "NO_ACTIVITY_DATA"
	case *q.Turnover <= 0 || (q.Trades != nil && *q.Trades <= 0):
		return "NO_TRADES"
	case q.Option != "":
		return "OPTION_REVIEW"
	case q.Coupon != "" && !strings.HasPrefix(strings.ToLower(q.Coupon), "фиксирован"):
		return "COUPON_REVIEW"
	case q.Price == nil || *q.Price <= 0:
		return "NO_PRICE"
	case q.Yield == nil:
		return "NO_YIELD"
	case *q.Yield == 0 || *q.Yield <= -100:
		return "YIELD_REVIEW"
	case q.Days == nil || *q.Days <= 0:
		return "NO_DURATION"
	}
	date, _ := time.Parse(time.DateOnly, m.Date) // validated in index
	if *q.Days > int(maturity.Sub(date).Hours()/24) {
		return "DURATION_REVIEW"
	}
	rate, ok := m.Curve.rate(*q.Days)
	if !ok {
		return "OUTSIDE_CURVE"
	}
	// Both yields are percentages. Convert percentage points to basis
	// points before rounding for display and export.
	spread := (*q.Yield - rate) * 100
	bp := math.Round(spread*100) / 100
	rate = math.Round(rate*1e6) / 1e6
	o.OFZ, o.Spread = &rate, &bp
	if *q.Turnover < float64(minimum) {
		return "THIN"
	}
	return "OK"
}

// Select one observation per eligible legal issuer, independently of
// the size or sign of its spread. Keep every DBF issue in the audit export.
func measureAll(m marketData, rows []issuer, minimum int64) ([]observation, error) {
	quotes, err := m.index()
	if err != nil {
		return nil, err
	}
	var out []observation
	for i := range rows {
		r := &rows[i]
		best := -1
		for _, b := range r.Issues {
			if !strings.HasPrefix(b.CFI, "DBF") {
				continue
			}
			o := observation{Issuer: r, Issue: b, Quote: quotes[b.ISIN]}
			o.Status = o.measure(m, minimum)
			out = append(out, o)
			if r.PeerStatus != "PRELIMINARY" || o.Status != "OK" {
				continue
			}
			if best < 0 || *o.Quote.Turnover > *out[best].Quote.Turnover ||
				(*o.Quote.Turnover == *out[best].Quote.Turnover && b.ISIN < out[best].Issue.ISIN) {
				best = len(out) - 1
			}
		}
		if best >= 0 {
			out[best].Selected = true
		}
	}
	return out, nil
}
