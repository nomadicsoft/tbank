package main

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"
)

func showPremiums(w io.Writer, s snapshot, m marketData, result premiumResults, opts marketOptions) error {
	switch opts.format {
	case "json":
		report := struct {
			RegistryDate string `json:"registry_date"`
			FY           int    `json:"fy"`
			TradeDate    string `json:"trade_date"`
			MarketSource string `json:"market_source"`
			URL          string `json:"source_url"`
			ObservedAt   string `json:"observed_at,omitempty"`
			Minimum      int64  `json:"min_turnover_rub"`
			MinPeers     int    `json:"min_peers"`
			premiumResults
		}{s.Date, s.Year, m.Date, m.Source, m.URL, m.AsOf, opts.minimum, opts.minPeers, result}
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(report)
	case "csv":
		return premiumCSV(w, s, m, result.Issuers, opts)
	default:
		t := tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
		marketHeader(t, s, m)
		fmt.Fprintf(t, "Minimum turnover RUB %d  |  minimum issuers per ICR band %d\n", opts.minimum, opts.minPeers)
		fmt.Fprintln(t, "Observed spreads and experimental peer premiums (bp). Revenue in RUB bn.")
		fmt.Fprintln(t, "Revenue\tICR\tN\tMed rev\tP25\tMedian\tP75\tSize only\tPooled\tPool N\tICR bands used")
		for _, c := range result.Cells {
			fmt.Fprintf(t, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n",
				c.Size, c.Band, c.N, display(c.Revenue, 2), display(c.Q25, 0), display(c.Raw, 0), display(c.Q75, 0),
				display(c.SizeOnly, 0), display(c.Premium, 0), c.PoolN, strings.Join(c.Pool, " + "))
		}
		fmt.Fprintln(t, "\nLeave-one-issuer-out mean absolute error (bp). Lower is better.")
		fmt.Fprintln(t, "Revenue\tTested / selected\tSize only\tRaw ICR\tPooled ICR")
		for _, v := range result.Validation {
			fmt.Fprintf(t, "%s\t%d / %d\t%s\t%s\t%s\n", v.Size, v.N, v.Selected,
				display(v.SizeMAE, 0), display(v.RawMAE, 0), display(v.FitMAE, 0))
		}
		return t.Flush()
	}
}

func display(x *float64, places int) string {
	if x == nil {
		return "-"
	}
	return strconv.FormatFloat(*x, 'f', places, 64)
}

func premiumCSV(w io.Writer, s snapshot, m marketData, rows []issuerComparison, opts marketOptions) error {
	c := csv.NewWriter(w)
	if err := c.Write([]string{
		"registry_date", "fy", "trade_date", "market_source", "observed_at", "min_turnover_rub", "min_peers",
		"inn", "issuer", "peer_status", "reason", "financial_source", "line_2110_krub", "icr", "size_rub_bn", "icr_band",
		"market_status", "selected_isin", "turnover_rub", "duration_days", "price_pct", "yield_pct", "ofz_pct", "spread_bp",
		"size_n", "size_median_bp", "size_gap_bp", "cell_n", "q25_bp", "median_bp", "q75_bp",
		"premium_status", "pooled_bands", "pooled_n", "premium_bp", "peer_yield_pct", "gap_bp",
	}); err != nil {
		return err
	}
	for _, r := range rows {
		var p premiumCell
		var sizeN, n, poolN string
		if r.Peers != nil {
			p = *r.Peers
			sizeN, n, poolN = strconv.Itoa(p.SizeN), strconv.Itoa(p.N), strconv.Itoa(p.PoolN)
		}
		if err := c.Write([]string{
			s.Date, strconv.Itoa(s.Year), m.Date, m.Source, m.AsOf, strconv.FormatInt(opts.minimum, 10), strconv.Itoa(opts.minPeers),
			r.INN, r.Name, r.Status, r.Reason, r.Source, amount(r.Revenue), decimal(r.ICR), p.Size, p.Band,
			r.MarketStatus, r.ISIN, decimal(r.Turnover), integer(r.Duration), decimal(r.Price), decimal(r.Yield), decimal(r.OFZ), decimal(r.Spread),
			sizeN, decimal(p.SizeOnly), decimal(r.SizeGap), n, decimal(p.Q25), decimal(p.Raw), decimal(p.Q75),
			p.Status, strings.Join(p.Pool, " + "), poolN, decimal(p.Premium), decimal(r.PeerYield), decimal(r.Gap),
		}); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}
