package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"text/tabwriter"
	"time"
)

type marketOptions struct {
	format, input, save string
	minimum             int64
	minPeers            int
	inn                 string
}

func showMarket(w io.Writer, s snapshot, rows []issuer, cuts bands, opts marketOptions) error {
	switch opts.format {
	case "", "summary", "json", "csv":
	default:
		return fmt.Errorf("unknown format %q", opts.format)
	}
	if opts.inn != "" && opts.format == "summary" {
		return fmt.Errorf("choose csv or json for a single issuer")
	}
	m, err := loadMarket(opts.input, download)
	if err != nil {
		return err
	}
	if m.Date < s.Date {
		return fmt.Errorf("market date %s predates registry %s", m.Date, s.Date)
	}
	obs, err := measureAll(m, rows, opts.minimum)
	if err != nil {
		return err
	}
	if opts.save != "" {
		if err := saveMarket(opts.save, m); err != nil {
			return err
		}
	}
	if opts.minPeers > 0 {
		return showPremiums(w, s, m, comparePeers(rows, obs, cuts, opts), opts)
	}
	switch opts.format {
	case "csv":
		return spreadCSV(w, s, m, obs, opts.minimum)
	case "json":
		type entry struct {
			observation
			Source     string   `json:"financial_source"`
			ICR        *float64 `json:"icr"`
			Band       string   `json:"icr_band"`
			Size       string   `json:"size_rub_bn"`
			PeerStatus string   `json:"peer_status"`
			Reason     string   `json:"reason,omitempty"`
		}
		items := make([]entry, 0, len(obs))
		for _, o := range obs {
			r := o.Issuer
			items = append(items, entry{o, r.Source, r.ICR, r.CoverageBand, r.SizeBand, r.PeerStatus, r.Reason})
		}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"registry_date": s.Date, "fy": s.Year, "market_source": m.Source, "source_url": m.URL,
			"trade_date": m.Date, "observed_at": m.AsOf, "min_turnover_rub": opts.minimum, "observations": items})
	default:
		return spreadSummary(w, s, m, obs, cuts, opts.minimum)
	}
}

func spreadCSV(w io.Writer, s snapshot, m marketData, obs []observation, minimum int64) error {
	c := csv.NewWriter(w)
	if err := c.Write([]string{"registry_date", "fy", "inn", "ogrn", "issuer", "cbr_id", "isin", "financial_source", "icr", "size_rub_bn", "icr_band", "peer_status", "reason",
		"trade_date", "market_source", "observed_at", "maturity", "option_or_early_yield_date", "coupon_details", "last_trade_date", "price_pct", "yield_pct", "duration_days", "turnover_rub", "trades",
		"ofz_pct", "spread_bp", "min_turnover_rub", "market_status", "selected"}); err != nil {
		return err
	}
	for _, o := range obs {
		r := o.Issuer
		var q quote
		if o.Quote != nil {
			q = *o.Quote
		}
		if err := c.Write([]string{s.Date, strconv.Itoa(s.Year), r.INN, r.OGRN, r.Name, o.Issue.ID, o.Issue.ISIN, r.Source, decimal(r.ICR), r.SizeBand, r.CoverageBand, r.PeerStatus, r.Reason,
			m.Date, m.Source, m.AsOf, q.Maturity, q.Option, q.Coupon, q.LastTrade, decimal(q.Price), decimal(q.Yield), integer(q.Days), decimal(q.Turnover), integer(q.Trades),
			decimal(o.OFZ), decimal(o.Spread), strconv.FormatInt(minimum, 10), o.Status, strconv.FormatBool(o.Selected)}); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func decimal(v *float64) string {
	if v == nil {
		return ""
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func integer(v *int) string {
	if v == nil {
		return ""
	}
	return strconv.Itoa(*v)
}

func medianCell(values []float64) string {
	n := len(values)
	if n == 0 {
		return "0 / -"
	}
	slices.Sort(values)
	return fmt.Sprintf("%d / %.0f", n, (values[(n-1)/2]+values[n/2])/2)
}

func spreadSummary(w io.Writer, s snapshot, m marketData, obs []observation, cuts bands, minimum int64) error {
	grid := make([][3][]float64, len(cuts)+1)
	var fixed, matched, ok, selected int
	issuers := map[string]bool{}
	for _, o := range obs {
		r := o.Issuer
		if r.PeerStatus != "PRELIMINARY" {
			continue
		}
		issuers[r.INN] = true
		fixed++
		if o.Quote != nil {
			matched++
		}
		if o.Status == "OK" {
			ok++
		}
		if o.Selected {
			i, j := cuts.index(*r.Revenue), coverageBand(*r.ICR)
			grid[i][j] = append(grid[i][j], *o.Spread)
			selected++
		}
	}
	t := tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
	marketHeader(t, s, m)
	fmt.Fprintf(t, "Preliminary issuers: %d  |  DBF issues: %d  |  matched: %d  |  usable: %d  |  selected issuers: %d\n", len(issuers), fixed, matched, ok, selected)
	fmt.Fprintf(t, "Positive turnover, minimum RUB %d. Cells show issuer count / median observed spread (bp).\n\n", minimum)
	fmt.Fprintln(t, "Revenue (RUB bn)\tICR <1\t1 to <2\t>=2")
	for i, c := range grid {
		fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", cuts.label(i), medianCell(c[0]), medianCell(c[1]), medianCell(c[2]))
	}
	return t.Flush()
}

func marketHeader(w io.Writer, s snapshot, m marketData) {
	fmt.Fprintf(w, "%s  |  TQCB %s  |  CBR registry %s  |  FY%d\n", m.Source, m.Date, s.Date, s.Year)
	if m.Source == mirror {
		stamp, _ := time.Parse(time.RFC3339, m.AsOf)
		fmt.Fprintf(w, "Intraday %s MSK vs daily OFZ. Archive filters vary by date and may omit extreme yields.\n", stamp.In(moscow).Format("15:04"))
	}
}
