package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Synthetic market with a single selected issue per issuer.
func peerSample(spreads ...[]float64) ([]issuer, []observation) {
	var rows []issuer
	var obs []observation
	for i, group := range spreads {
		for _, bp := range group {
			id := strconv.Itoa(len(rows) + 1)
			r := issuer{INN: id, PeerStatus: "PRELIMINARY", amounts: amounts{Revenue: ptr(int64(1_000_000))},
				ICR: ptr(float64(i) + 0.5), CoverageBand: coverageLabels[i]}
			rows = append(rows, r)
			obs = append(obs, observation{Issuer: &r, Selected: true, Status: "OK", Issue: issue{ISIN: "bond-" + id},
				Spread: ptr(bp), OFZ: ptr(13.0), Quote: &quote{Yield: ptr(13 + bp/100)}})
		}
	}
	return rows, obs
}

func TestMedianPoolingAndDispersion(t *testing.T) {
	// A median of the two band medians would be 300. The five individual
	// spreads have a median of 400. The last, stronger band stays separate.
	_, obs := peerSample([]float64{100, 300}, []float64{500, 400, 400}, []float64{-100, 0, 100})
	c := fitPremiums("all", obs, "", 2)
	if *c[0].Q25 != 150 || *c[0].Raw != 200 || *c[0].Q75 != 250 || *c[1].Raw != 400 {
		t.Fatal("lost raw order statistics", c)
	}
	if *c[0].Premium != 400 || *c[1].Premium != 400 || c[0].PoolN != 5 || c[1].Status != "POOLED" ||
		*c[2].Premium != 0 || c[2].Status != "SINGLE_BAND" || *c[2].SizeOnly != 200 {
		t.Fatal(c)
	}

	// Merging the last two bands can require a second merge with the first.
	_, obs = peerSample([]float64{25, 25}, []float64{0, 0}, []float64{100, 100, 100})
	c = fitPremiums("all", obs, "", 2)
	for _, v := range c {
		if v.PoolN != 7 || *v.Premium != 25 || !slices.Equal(v.Pool, coverageLabels[:]) {
			t.Fatal(v)
		}
	}
}

func TestInsufficientPeersAndMatchedErrors(t *testing.T) {
	rows, obs := peerSample([]float64{100, 200, 300}, []float64{500, 600})
	out := comparePeers(rows, obs, nil, marketOptions{minPeers: 2})
	if out.Cells[2].Raw != nil || out.Cells[2].Premium != nil || out.Cells[1].Status != "POOLED" {
		t.Fatal(out.Cells)
	}
	// Holding out one of the two middle-band issuers drops it below support.
	// Its quote cannot borrow support from a pooled full-sample estimate.
	x := out.Issuers[3]
	if x.Peers.Status != "INSUFFICIENT_PEERS" || x.Peers.N != 1 || x.Peers.SizeN != 4 ||
		x.Gap != nil || x.PeerYield != nil || x.Peers.Premium != nil || x.SizeGap == nil {
		t.Fatal(x)
	}
	v := out.Validation[0]
	if v.N != 3 || v.Selected != 5 || *v.RawMAE != 100 || math.Abs(*v.SizeMAE-550.0/3) > 1e-6 || *v.FitMAE != *v.SizeMAE {
		t.Fatal(v)
	}
	out = comparePeers(rows, obs, nil, marketOptions{minPeers: 6})
	if out.Validation[0].FitMAE != nil || out.Validation[0].SizeMAE != nil || out.Issuers[0].Peers.SizeOnly != nil {
		t.Fatal(out)
	}
}

func TestIssuerExcludedBeforePooling(t *testing.T) {
	rows, obs := peerSample([]float64{400, 500}, []float64{100, 500, 900})
	// A second issue from the target did not win the turnover comparison.
	other := obs[2]
	other.Selected = false
	other.Spread = ptr(9000.0)
	obs = append(obs, other)
	got := comparePeers(rows, obs, nil, marketOptions{minPeers: 2, inn: "5"})
	if len(got.Issuers) != 1 || len(got.Peers) != 4 || len(got.Cells) != 0 || len(got.Validation) != 0 {
		t.Fatal(got)
	}
	x := got.Issuers[0]
	if x.Peers.N != 2 || x.Peers.PoolN != 2 || *x.Peers.Premium != 300 ||
		*x.PeerYield != 16 || *x.Gap != 600 || *x.SizeGap != 450 {
		t.Fatal(x)
	}
	for _, p := range got.Peers {
		if p.INN == "5" || p.InPool != (p.Band == "1 to <2") {
			t.Fatal(p)
		}
	}
	// Changing only the held-out observation cannot change the estimate.
	obs[4].Spread = ptr(-100.0)
	x = comparePeers(rows, obs, nil, marketOptions{minPeers: 2}).Issuers[4]
	if *x.Peers.Premium != 300 || *x.Gap != -400 {
		t.Fatal(x)
	}
}

func TestPremiumCLI(t *testing.T) {
	// Actual registry identities with made-up yields. The fourth bond sits
	// in a different revenue band and must not influence the other three.
	m := testMarket()
	for i, id := range []string{"RU000A10EXG9", "RU000A10FVC9", "RU000A10BG13"} {
		q := m.Quotes[0]
		q.ISIN, q.Yield = id, ptr([]float64{14, 16, 96}[i])
		m.Quotes = append(m.Quotes, q)
	}
	path := filepath.Join(t.TempDir(), "inputs.json")
	if err := saveMarket(path, m); err != nil {
		t.Fatal(err)
	}
	base := []string{"-market", path, "-premiums", "-min-peers", "2"}
	call := func(args ...string) []byte {
		t.Helper()
		var buf bytes.Buffer
		if err := run(slices.Concat(base, args), &buf); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	if !bytes.Contains(call(), []byte("Leave-one-issuer-out")) {
		t.Fatal("missing summary")
	}
	var report premiumResults
	if err := json.Unmarshal(call("-format", "json"), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Issuers) != 480 || len(report.Cells) != 6 || report.Validation[2].N != 3 || report.Validation[2].Selected != 4 {
		t.Fatal(report.Validation)
	}
	var focus premiumResults
	if err := json.Unmarshal(call("-inn", "5835103100"), &focus); err != nil {
		t.Fatal(err)
	}
	x := focus.Issuers[0]
	if len(focus.Peers) != 2 || *x.Peers.Premium != 200 || *x.Gap != 200 || *x.PeerYield != 15 {
		t.Fatal(focus)
	}
	var excluded premiumResults
	if err := json.Unmarshal(call("-inn", "5835103100", "-rfsd-only"), &excluded); err != nil {
		t.Fatal(err)
	}
	if excluded.Issuers[0].Peers != nil || excluded.Issuers[0].Gap != nil || len(excluded.Peers) != 0 {
		t.Fatal(excluded)
	}

	data, err := csv.NewReader(bytes.NewReader(call("-format", "csv"))).ReadAll()
	if err != nil || len(data) != 481 {
		t.Fatal(err, len(data))
	}
	for _, v := range data[1:] {
		r := map[string]string{}
		for i, field := range data[0] {
			r[field] = v[i]
		}
		switch r["inn"] {
		case "5835103100":
			if r["cell_n"] != "2" || r["gap_bp"] != "200" || r["selected_isin"] != "RU000A10D3R8" {
				t.Fatal(r)
			}
		case "5047104371":
			if r["market_status"] != "NO_QUOTE" || r["premium_bp"] != "300" || r["gap_bp"] != "" || r["peer_yield_pct"] != "" {
				t.Fatal(r)
			}
		}
	}
	if !strings.Contains(string(call("-min-turnover", "200001", "-inn", "5835103100")), `"market_status": "THIN"`) {
		t.Fatal("lost turnover filter")
	}
	for _, args := range [][]string{{"-premiums"}, {"-min-peers", "4"}, {"-market", path, "-premiums", "-min-peers", "0"},
		{"-market", path, "-premiums", "-inn", "5835103100", "-format", "summary"}} {
		if err := run(args, &bytes.Buffer{}); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}
