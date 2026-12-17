package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"path/filepath"
	"strings"
	"testing"
)

func testMarket() marketData {
	m := marketData{Source: issDaily, Date: "2026-12-16", Quotes: []quote{
		{ISIN: "RU000A10D3R8", Maturity: "2029-01-01", Price: ptr(99.0), Yield: ptr(17.0), Days: ptr(365), Trades: ptr(2), Turnover: ptr(200000.0)},
	}}
	m.Curve.Date = m.Date
	for _, years := range tenors {
		m.Curve.Rates = append(m.Curve.Rates, ptr(12+years))
	}
	return m
}

func TestDurationSpread(t *testing.T) {
	for _, tc := range []struct {
		days   int
		y, bp  float64
		status string
	}{
		{365, 17, 400, "OK"},       // 17% - 13%
		{438, 15, 180, "OK"},       // 1.2 years
		{365, 12.25, -75, "OK"},    // preserve negative spreads
		{365, 123.45, 11045, "OK"}, // no cap on exchange yields
		{91, 20, 0, "OUTSIDE_CURVE"},
		{92, 20, 774.79, "OK"},
		{10950, 50, 800, "OK"},
		{10951, 50, 0, "OUTSIDE_CURVE"},
	} {
		m := testMarket()
		q := &m.Quotes[0]
		q.Days, q.Yield, q.Maturity = &tc.days, &tc.y, "2060-01-01"
		o := observation{Issue: issue{ISIN: q.ISIN}, Quote: q}
		if status := o.measure(m, 0); status != tc.status || (status == "OK" && (o.Spread == nil || *o.Spread != tc.bp)) || (status != "OK" && o.Spread != nil) {
			t.Errorf("%d days: %s, %s bp", tc.days, status, decimal(o.Spread))
		}
	}
}

func TestMarketExclusions(t *testing.T) {
	for _, tc := range []struct {
		want string
		edit func(*quote)
	}{
		{"STALE_TRADE", func(q *quote) { q.LastTrade = "2026-12-15" }},
		{"MATURED", func(q *quote) { q.Maturity = "2026-12-16" }},
		{"NO_MATURITY", func(q *quote) { q.Maturity = "" }},
		{"NO_TRADES", func(q *quote) { q.Trades = ptr(0) }},
		{"NO_TRADES", func(q *quote) { q.Turnover = ptr(0.0) }},
		{"NO_ACTIVITY_DATA", func(q *quote) { q.Trades = nil }},
		{"NO_PRICE", func(q *quote) { q.Price = nil }},
		{"NO_YIELD", func(q *quote) { q.Yield = nil }},
		{"YIELD_REVIEW", func(q *quote) { q.Yield = ptr(0.0) }},
		{"NO_DURATION", func(q *quote) { q.Days = nil }},
		{"DURATION_REVIEW", func(q *quote) { q.Days = ptr(800) }},
		{"OPTION_REVIEW", func(q *quote) { q.Option = "2027-03-12" }},
		{"COUPON_REVIEW", func(q *quote) { q.Coupon = "Плавающий" }},
	} {
		m := testMarket()
		q := &m.Quotes[0]
		tc.edit(q)
		o := observation{Issue: issue{ISIN: q.ISIN}, Quote: q}
		if got := o.measure(m, 0); got != tc.want || o.OFZ != nil || o.Spread != nil {
			t.Errorf("wanted %s, got %s", tc.want, got)
		}
	}
}

func TestRepresentativeAndMissingIssues(t *testing.T) {
	m := testMarket()
	var issues []issue
	for _, code := range []string{"B", "C", "A", "missing", ""} {
		issues = append(issues, issue{ISIN: code, CFI: "DBFUFB"})
	}
	issues = append(issues, issue{ISIN: "floater", CFI: "DBVUFB"})
	rows := []issuer{{PeerStatus: "PRELIMINARY", Issues: issues}}
	q := m.Quotes[0]
	m.Quotes = nil
	for i, name := range []string{"A", "B", "C"} {
		q.ISIN = name
		q.Turnover = ptr([]float64{500, 500, 400}[i])
		q.Yield = ptr([]float64{15, 16, 17}[i])
		m.Quotes = append(m.Quotes, q)
	}
	obs, err := measureAll(m, rows, 500)
	if err != nil || len(obs) != 5 || !obs[2].Selected || obs[0].Selected || obs[1].Status != "THIN" || obs[1].Spread == nil ||
		obs[3].Status != "NO_QUOTE" || obs[4].Status != "NO_ISIN" {
		t.Fatalf("%v %v", err, obs)
	}
	m.Quotes[1].Turnover = ptr(501.0)
	obs, err = measureAll(m, rows, 500)
	if err != nil || !obs[0].Selected || obs[2].Selected {
		t.Fatal("turnover selection", err)
	}
	rows[0].PeerStatus = "REVIEW"
	obs, err = measureAll(m, rows, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range obs {
		if o.Selected {
			t.Fatal("counted a review issuer")
		}
	}
	if medianCell([]float64{800, -10, 600, 300}) != "4 / 450" || medianCell(nil) != "0 / -" {
		t.Fatal("median")
	}
}

func TestMarketIntegrity(t *testing.T) {
	for _, edit := range []func(*marketData){
		func(m *marketData) { m.Curve.Date = "2026-12-15" },
		func(m *marketData) { m.Curve.Rates[1] = nil },
		func(m *marketData) { m.Quotes = append(m.Quotes, m.Quotes[0]) },
		func(m *marketData) { m.Quotes = nil },
		func(m *marketData) { m.Source = "other" },
		func(m *marketData) { m.Source = mirror; m.AsOf = "2026-12-16T21:01:00Z" },
		func(m *marketData) { m.Source = mirror; m.AsOf = "2026-12-15T23:05:42Z" },
	} {
		m := testMarket()
		edit(&m)
		if _, err := m.index(); err == nil {
			t.Fatal("invalid input accepted", m)
		}
	}
}

func TestMarketCLIReplay(t *testing.T) {
	m := testMarket()
	path := filepath.Join(t.TempDir(), "new", "market.json")
	if err := saveMarket(path, m); err != nil {
		t.Fatal(err)
	}
	if err := saveMarket(path, m); err == nil {
		t.Fatal("overwrote a saved input")
	}
	var out bytes.Buffer
	if err := run([]string{"-market", path, "-inn", "5835103100"}, &out); err != nil {
		t.Fatal(err)
	}
	var got struct{ Observations []observation }
	if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got.Observations) != 1 || !got.Observations[0].Selected ||
		math.Abs(*got.Observations[0].Spread-400) > 1e-8 {
		t.Fatalf("%s: %v", out.String(), err)
	}
	out.Reset()
	if err := run([]string{"-market", path, "-format", "csv", "-rfsd-only"}, &out); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(records) < 1200 {
		t.Fatalf("CSV missing DBF rows %d: %v", len(records), err)
	}
	found := false
	for _, row := range records[1:] {
		if row[6] == "RU000A10D3R8" {
			found = row[len(row)-1] == "false" && row[len(row)-2] == "OK"
		}
	}
	if !found {
		t.Fatal("RFSD-only sample should keep the price but exclude the issuer")
	}
	out.Reset()
	if err := run([]string{"-market", path, "-sizes", "all"}, &out); err != nil || !strings.Contains(out.String(), "1 / 400") {
		t.Fatal(out.String(), err)
	}
	for _, args := range [][]string{{"-min-turnover", "1"}, {"-market", path, "-min-turnover", "-1"}, {"-save-market", path}, {"-market", path, "-format", "other"}} {
		if err := run(args, &out); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
