package main

import (
	"math"
	"slices"
	"strings"
)

// One revenue and ICR combination. Keep the empirical distribution
// separate from the fitted value.
type premiumCell struct {
	Size     string   `json:"size_rub_bn"`
	Band     string   `json:"icr_band"`
	N        int      `json:"n"`
	Revenue  *float64 `json:"median_revenue_bn"`
	Q25      *float64 `json:"q25_bp"`
	Raw      *float64 `json:"median_bp"`
	Q75      *float64 `json:"q75_bp"`
	SizeN    int      `json:"size_n"`
	SizeOnly *float64 `json:"size_median_bp"`
	Pool     []string `json:"pooled_bands"`
	PoolN    int      `json:"pooled_n"`
	Premium  *float64 `json:"premium_bp"`
	Status   string   `json:"premium_status"`
}

func rounded(x float64) *float64 {
	x = math.Round(x*1e6) / 1e6
	return &x
}

// Linear interpolation on the sorted observations, including both endpoints.
func quantile(sorted []float64, p float64) *float64 {
	if len(sorted) == 0 {
		return nil
	}
	pos := p * float64(len(sorted)-1)
	i := int(pos)
	j := int(math.Ceil(pos))
	return rounded(sorted[i] + (pos-float64(i))*(sorted[j]-sorted[i]))
}

type premiumRow [len(coverageLabels)]premiumCell

// Refit each time an issuer is held out. Removing it can change both the
// medians and which adjacent coverage bands need to be pooled.
func fitPremiums(label string, peers []observation, exclude string, minPeers int) premiumRow {
	var spreads, revenues [len(coverageLabels)][]float64
	var all []float64
	for _, o := range peers {
		r := o.Issuer
		if r.INN == exclude {
			continue
		}
		i := coverageBand(*r.ICR)
		spreads[i] = append(spreads[i], *o.Spread)
		revenues[i] = append(revenues[i], float64(*r.Revenue)/1e6)
		all = append(all, *o.Spread)
	}
	var sizeOnly *float64
	if len(all) >= minPeers {
		slices.Sort(all)
		sizeOnly = quantile(all, 0.5)
	}

	// Pool adjacent violators with medians. Each underlying issuer keeps
	// one vote. Unsupported cells neither supply nor receive a pooled fit.
	type block struct {
		indices []int
		values  []float64
		median  float64
	}
	var blocks []block
	var row premiumRow
	for i, values := range spreads {
		slices.Sort(values)
		slices.Sort(revenues[i])
		row[i] = premiumCell{
			Size: label, Band: coverageLabels[i], N: len(values),
			Revenue: quantile(revenues[i], 0.5), Q25: quantile(values, 0.25),
			Raw: quantile(values, 0.5), Q75: quantile(values, 0.75),
			SizeN: len(all), SizeOnly: sizeOnly, Status: "INSUFFICIENT_PEERS",
		}
		if len(values) < minPeers {
			continue
		}
		next := block{indices: []int{i}, values: values, median: *row[i].Raw}
		for len(blocks) > 0 && blocks[len(blocks)-1].median < next.median {
			prev := blocks[len(blocks)-1]
			blocks = blocks[:len(blocks)-1]
			next.indices = append(prev.indices, next.indices...)
			next.values = append(prev.values, next.values...)
			slices.Sort(next.values)
			next.median = *quantile(next.values, 0.5)
		}
		blocks = append(blocks, next)
	}
	for _, b := range blocks {
		for _, i := range b.indices {
			for _, j := range b.indices {
				row[i].Pool = append(row[i].Pool, coverageLabels[j])
			}
			row[i].PoolN = len(b.values)
			row[i].Premium = rounded(b.median)
			row[i].Status = "SINGLE_BAND"
			if len(b.indices) > 1 {
				row[i].Status = "POOLED"
			}
		}
	}
	return row
}

// All three errors use exactly the same held-out issuers.
type comparison struct {
	Size     string   `json:"size_rub_bn"`
	Selected int      `json:"selected"`
	N        int      `json:"evaluated"`
	SizeMAE  *float64 `json:"size_mae_bp"`
	RawMAE   *float64 `json:"raw_mae_bp"`
	FitMAE   *float64 `json:"pooled_mae_bp"`
}

type errorsBP struct {
	count          int
	size, raw, fit float64
}

func (e *errorsBP) add(observed float64, c premiumCell) {
	e.count++
	e.size += math.Abs(observed - *c.SizeOnly)
	e.raw += math.Abs(observed - *c.Raw)
	e.fit += math.Abs(observed - *c.Premium)
}

func (e errorsBP) result(size string, n int) comparison {
	c := comparison{Size: size, Selected: n, N: e.count}
	if e.count > 0 {
		c.SizeMAE = rounded(e.size / float64(e.count))
		c.RawMAE = rounded(e.raw / float64(e.count))
		c.FitMAE = rounded(e.fit / float64(e.count))
	}
	return c
}

type issuerComparison struct {
	INN          string       `json:"inn"`
	Name         string       `json:"issuer"`
	Status       string       `json:"peer_status"`
	Reason       string       `json:"reason,omitempty"`
	Source       string       `json:"financial_source"`
	Revenue      *int64       `json:"line_2110_krub"`
	ICR          *float64     `json:"icr"`
	MarketStatus string       `json:"market_status,omitempty"`
	ISIN         string       `json:"selected_isin"`
	Turnover     *float64     `json:"turnover_rub"`
	Duration     *int         `json:"duration_days"`
	Price        *float64     `json:"price_pct"`
	Yield        *float64     `json:"yield_pct"`
	OFZ          *float64     `json:"ofz_pct"`
	Spread       *float64     `json:"spread_bp"`
	Peers        *premiumCell `json:"other_issuers"`
	SizeGap      *float64     `json:"size_gap_bp"`
	PeerYield    *float64     `json:"peer_yield_pct"`
	Gap          *float64     `json:"gap_bp"`
}

type peerDetail struct {
	INN     string  `json:"inn"`
	Name    string  `json:"issuer"`
	ISIN    string  `json:"isin"`
	Band    string  `json:"icr_band"`
	ICR     float64 `json:"icr"`
	Revenue int64   `json:"line_2110_krub"`
	Spread  float64 `json:"spread_bp"`
	InPool  bool    `json:"in_premium_pool"`
}

func listPeers(peers []observation, excluded string, cell premiumCell) []peerDetail {
	var details []peerDetail
	for _, p := range peers {
		r := p.Issuer
		if r.INN == excluded {
			continue
		}
		details = append(details, peerDetail{
			INN: r.INN, Name: r.Name, ISIN: p.Issue.ISIN,
			Band: r.CoverageBand, ICR: *r.ICR, Revenue: *r.Revenue, Spread: *p.Spread,
			InPool: slices.Contains(cell.Pool, r.CoverageBand),
		})
	}
	return details
}

type premiumResults struct {
	Cells      []premiumCell      `json:"cells,omitempty"`
	Validation []comparison       `json:"leave_one_out,omitempty"`
	Issuers    []issuerComparison `json:"issuers"`
	Peers      []peerDetail       `json:"size_peers,omitempty"`
}

func comparePeers(rows []issuer, obs []observation, cuts bands, opts marketOptions) premiumResults {
	groups := make([][]observation, len(cuts)+1)
	selected := make(map[string]observation)
	reasons := make(map[string][]string)
	for _, o := range obs {
		if !o.Selected {
			if o.Issuer.PeerStatus == "PRELIMINARY" && o.Status != "OK" {
				id := o.Issuer.INN
				reasons[id] = append(reasons[id], o.Status)
			}
			continue
		}
		i := cuts.index(*o.Issuer.Revenue)
		groups[i] = append(groups[i], o)
		selected[o.Issuer.INN] = o
	}

	var result premiumResults
	var total errorsBP
	errors := make([]errorsBP, len(groups))
	for _, r := range rows {
		if opts.inn != "" && r.INN != opts.inn {
			continue
		}
		x := issuerComparison{INN: r.INN, Name: r.Name, Status: r.PeerStatus, Reason: r.Reason,
			Source: r.Source, Revenue: r.Revenue, ICR: r.ICR}
		if r.PeerStatus != "PRELIMINARY" {
			result.Issuers = append(result.Issuers, x)
			continue
		}
		i := cuts.index(*r.Revenue)
		c := fitPremiums(cuts.label(i), groups[i], r.INN, opts.minPeers)[coverageBand(*r.ICR)]
		x.Peers = &c
		if opts.inn != "" {
			result.Peers = listPeers(groups[i], r.INN, c)
		}
		if o, ok := selected[r.INN]; ok {
			x.MarketStatus = "OK"
			x.ISIN, x.Turnover, x.Duration = o.Issue.ISIN, o.Quote.Turnover, o.Quote.Days
			x.Price, x.Yield, x.OFZ, x.Spread = o.Quote.Price, o.Quote.Yield, o.OFZ, o.Spread
			if c.SizeOnly != nil {
				x.SizeGap = rounded(*o.Spread - *c.SizeOnly)
			}
			if c.Premium != nil {
				x.PeerYield = rounded(*o.OFZ + *c.Premium/100)
				x.Gap = rounded(*o.Spread - *c.Premium)
				errors[i].add(*o.Spread, c)
				total.add(*o.Spread, c)
			}
		} else {
			failed := reasons[r.INN]
			slices.Sort(failed)
			x.MarketStatus = strings.Join(slices.Compact(failed), " ")
		}
		result.Issuers = append(result.Issuers, x)
	}
	if opts.inn == "" {
		for i, g := range groups {
			label := cuts.label(i)
			row := fitPremiums(label, g, "", opts.minPeers)
			result.Cells = append(result.Cells, row[:]...)
			result.Validation = append(result.Validation, errors[i].result(label, len(g)))
		}
		if len(groups) > 1 {
			result.Validation = append(result.Validation, total.result("all", len(selected)))
		}
	}
	return result
}
