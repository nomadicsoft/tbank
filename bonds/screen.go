package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

type issuer struct {
	INN          string `json:"inn"`
	OGRN         string `json:"ogrn"`
	Name         string `json:"name"`
	OKVED        string `json:"okved"`
	Section      string `json:"okved_section"`
	SizeBand     string `json:"size_rub_bn"`
	CoverageBand string `json:"icr_band"`
	Fixed        int    `json:"fixed_issue_count"`
	RFSDStatus   string `json:"rfsd_status"`
	Source       string `json:"source"`
	URL          string `json:"filing_url,omitempty"`
	Pages        string `json:"filing_pages,omitempty"`
	amounts
	ICR        *float64 `json:"icr"`
	PeerStatus string   `json:"peer_status"`
	Reason     string   `json:"reason,omitempty"`
	Issues     []issue  `json:"issues"`
}

func rfsdStatus(s statement) string {
	switch {
	case s.INN == "":
		return "NO_ROW"
	case s.Imputed != nil && *s.Imputed == 1:
		return "IMPUTED"
	case s.Filed != nil && *s.Filed == 0:
		return "NO_FILING"
	case s.Filed == nil || *s.Filed != 1 || s.Imputed == nil || *s.Imputed != 0 || s.Simplified == nil || *s.Simplified != 0:
		return "FORM_REVIEW"
	case s.Profit == nil || s.Interest == nil:
		return "MISSING_LINE"
	case *s.Interest == 0:
		return "ZERO_INTEREST"
	default:
		return "OK"
	}
}

// Status applies to the fixed-rate peer sample. The ratio remains observable
// for an issuer without fixed-rate issues, or one held for business-model review.
func classify(r issuer) (string, string) {
	switch {
	case r.Section == "K" || r.Section == "O":
		return "EXCLUDED", "financial or public sector"
	case r.Interest != nil && *r.Interest == 0 && r.Profit != nil:
		return "EXCLUDED", "ZERO_INTEREST"
	case r.ICR == nil:
		return "EXCLUDED", r.RFSDStatus
	case r.Revenue == nil || *r.Revenue <= 0:
		return "EXCLUDED", "no positive revenue"
	case r.Fixed == 0:
		return "NO_FIXED", "no DBF issue"
	case r.Section == "" || r.OKVED == "":
		return "REVIEW", "unknown industry"
	case strings.HasPrefix(r.OKVED, "82.91") || strings.Contains(strings.ToUpper(r.Name), "ПКО "):
		return "REVIEW", "collections"
	case strings.HasPrefix(r.OKVED, "70.1"):
		return "REVIEW", "head office"
	case r.Assets == nil || *r.Assets <= 0:
		return "REVIEW", "check assets"
	case float64(*r.Revenue)/float64(*r.Assets) < 0.05:
		return "REVIEW", "revenue below 5% of assets"
	default:
		return "PRELIMINARY", ""
	}
}

func screen(s snapshot, filings []filing, cuts bands) ([]issuer, error) {
	// The CBR issue ID survives null ISINs. Never key the issuer by its display name.
	byINN := map[string]*issuer{}
	ids := map[string]bool{}
	isins := map[string]bool{}
	for _, b := range s.Issues {
		if !validINN(b.INN) || len(b.OGRN) != 13 || b.ID == "" || b.Name == "" || !strings.HasPrefix(b.CFI, "DB") {
			return nil, fmt.Errorf("invalid registry issue %q for %q", b.ID, b.INN)
		}
		if ids[b.ID] || (b.ISIN != "" && isins[b.ISIN]) {
			return nil, fmt.Errorf("duplicate issue %s (%s)", b.ID, b.ISIN)
		}
		ids[b.ID] = true
		if b.ISIN != "" {
			isins[b.ISIN] = true
		}
		r := byINN[b.INN]
		if r == nil {
			r = &issuer{INN: b.INN, OGRN: b.OGRN, Name: b.Name}
			byINN[b.INN] = r
		}
		if r.OGRN != b.OGRN {
			return nil, fmt.Errorf("registry OGRN conflict for %s", b.INN)
		}
		if strings.Contains(r.Name, "***") && !strings.Contains(b.Name, "***") {
			r.Name = b.Name
		}
		if strings.HasPrefix(b.CFI, "DBF") {
			r.Fixed++
		}
		r.Issues = append(r.Issues, b)
	}
	statements := map[string]statement{}
	for _, v := range s.Statements {
		r := byINN[v.INN]
		if r == nil || r.OGRN != v.OGRN || statements[v.INN].INN != "" {
			return nil, fmt.Errorf("unmatched or duplicate RFSD identity for %s", v.INN)
		}
		statements[v.INN] = v
	}
	supplements := map[string]filing{}
	for _, f := range filings {
		if f.Year != s.Year || byINN[f.INN] == nil {
			continue
		}
		if byINN[f.INN].OGRN != f.OGRN || supplements[f.INN].INN != "" || f.URL == "" || f.Pages == "" ||
			f.Revenue == nil || f.Assets == nil || f.Profit == nil || f.Interest == nil {
			return nil, fmt.Errorf("invalid or duplicate filing for %s", f.INN)
		}
		supplements[f.INN] = f
	}
	out := make([]issuer, 0, len(byINN))
	for id, r := range byINN {
		v := statements[id]
		r.OKVED, r.Section = v.OKVED, v.Section
		r.RFSDStatus = rfsdStatus(v)
		switch r.RFSDStatus {
		case "OK", "MISSING_LINE", "ZERO_INTEREST":
			r.Source = "RFSD"
			r.amounts = v.amounts
		case "NO_FILING", "NO_ROW":
			// Only substitute a complete statement of the same year and issuer.
			if f, ok := supplements[id]; ok {
				r.Source = "DISCLOSURE"
				r.amounts, r.URL, r.Pages = f.amounts, f.URL, f.Pages
			}
		}
		if r.Profit != nil && r.Interest != nil && *r.Interest != 0 {
			icr := float64(*r.Profit) / math.Abs(float64(*r.Interest))
			r.ICR = &icr
			r.CoverageBand = [...]string{"<1", "1 to <2", ">=2"}[coverageBand(icr)]
		}
		if r.Revenue != nil && *r.Revenue > 0 {
			r.SizeBand = cuts.label(cuts.index(*r.Revenue))
		}
		r.PeerStatus, r.Reason = classify(*r)
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b issuer) int { return strings.Compare(a.INN, b.INN) })
	return out, nil
}
