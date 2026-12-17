// Command bonds screens standalone annual issuer accounts and optional market spreads.
package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
)

type bands []int64 // lower boundaries in billions of RUB, excluding the first band

func parseBands(raw string) (bands, error) {
	if raw == "all" {
		return nil, nil
	}
	var cuts bands
	for _, v := range strings.Split(raw, ",") {
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 32)
		if err != nil || n <= 0 || len(cuts) > 0 && n <= cuts[len(cuts)-1] {
			return nil, fmt.Errorf("-sizes requires increasing positive whole billions, or all")
		}
		cuts = append(cuts, n)
	}
	return cuts, nil
}

func (cuts bands) index(revenue int64) int {
	return sort.Search(len(cuts), func(i int) bool { return revenue < cuts[i]*1_000_000 })
}

func (cuts bands) label(i int) string {
	switch {
	case len(cuts) == 0:
		return "all"
	case i == 0:
		return fmt.Sprintf("<%d", cuts[0])
	case i == len(cuts):
		return fmt.Sprintf(">=%d", cuts[i-1])
	default:
		return fmt.Sprintf("%d to <%d", cuts[i-1], cuts[i])
	}
}

var coverageLabels = [...]string{"<1", "1 to <2", ">=2"}

func coverageBand(icr float64) int {
	if icr < 1 {
		return 0
	}
	if icr < 2 {
		return 1
	}
	return 2
}

func summary(w io.Writer, s snapshot, rows []issuer, cuts bands) error {
	grid := make([][3]int, len(cuts)+1)
	var usable, fixed, review, matched, supplemental, total int
	for _, r := range rows {
		if r.RFSDStatus != "NO_ROW" {
			matched++
		}
		if r.Source == "DISCLOSURE" {
			supplemental++
		}
		if r.PeerStatus == "REVIEW" {
			review++
		}
		if r.PeerStatus == "EXCLUDED" {
			continue
		}
		usable++
		if r.Fixed > 0 {
			fixed++
		}
		if r.PeerStatus == "PRELIMINARY" {
			grid[cuts.index(*r.Revenue)][coverageBand(*r.ICR)]++
			total++
		}
	}
	t := tabwriter.NewWriter(w, 0, 4, 3, ' ', 0)
	fmt.Fprintf(t, "CBR %s  |  RUB DB issues %d  |  issuers %d\n", s.Date, len(s.Issues), len(rows))
	fmt.Fprintf(t, "FY%d  |  RFSD rows %d  |  supplemental filings %d\n", s.Year, matched, supplemental)
	fmt.Fprintf(t, "Positive revenue and usable coverage outside K/O: %d\nWith DBF issues: %d  |  held for review: %d  |  preliminary peers: %d\n\n", usable, fixed, review, total)
	fmt.Fprintln(t, "Revenue (RUB bn)\tICR <1\t1 to <2\t>=2\tIssuers")
	for i, c := range grid {
		fmt.Fprintf(t, "%s\t%d\t%d\t%d\t%d\n", cuts.label(i), c[0], c[1], c[2], c[0]+c[1]+c[2])
	}
	return t.Flush()
}

func amount(a *int64) string {
	if a == nil {
		return ""
	}
	return strconv.FormatInt(*a, 10)
}

func export(w io.Writer, s snapshot, rows []issuer) error {
	c := csv.NewWriter(w)
	if err := c.Write([]string{
		"registry_date", "fy", "inn", "ogrn", "issuer", "okved", "okved_section", "rub_db_count", "dbf_count",
		"rfsd_status", "source", "line_2110_krub", "line_2200_krub", "line_2330_krub", "line_1600_krub",
		"icr", "size_rub_bn", "icr_band", "peer_status", "reason", "dbf_isins", "filing_url", "filing_pages",
	}); err != nil {
		return err
	}
	for _, r := range rows {
		var ratio string
		if r.ICR != nil {
			ratio = strconv.FormatFloat(*r.ICR, 'f', -1, 64)
		}
		var fixed []string
		for _, b := range r.Issues {
			if strings.HasPrefix(b.CFI, "DBF") && b.ISIN != "" {
				fixed = append(fixed, b.ISIN)
			}
		}
		if err := c.Write([]string{
			s.Date, strconv.Itoa(s.Year), r.INN, r.OGRN, r.Name, r.OKVED, r.Section, strconv.Itoa(len(r.Issues)), strconv.Itoa(r.Fixed),
			r.RFSDStatus, r.Source, amount(r.Revenue), amount(r.Profit), amount(r.Interest), amount(r.Assets),
			ratio, r.SizeBand, r.CoverageBand, r.PeerStatus, r.Reason, strings.Join(fixed, " "), r.URL, r.Pages,
		}); err != nil {
			return err
		}
	}
	c.Flush()
	return c.Error()
}

func run(args []string, w io.Writer) error {
	f := flag.NewFlagSet("bonds", flag.ContinueOnError)
	path := f.String("snapshot", "", "use a prepared ZIP instead of the bundled snapshot")
	inn := f.String("inn", "", "show one 10-digit issuer INN (defaults to JSON)")
	format := f.String("format", "", "summary, csv or json")
	sizes := f.String("sizes", "3", "annual revenue cuts in RUB billions, e.g. 1,5 or all")
	only := f.Bool("rfsd-only", false, "skip verified fallback statements")
	market := f.String("market", "", "show spreads from MOEX history (YYYY-MM-DD), mirror:YYYY-MM-DD, or a saved market JSON file")
	save := f.String("save-market", "", "save downloaded quotes and curve to a new JSON file for offline use")
	minimum := f.Int64("min-turnover", 0, "minimum RUB turnover for the market summary (positive trades always required)")
	premiums := f.Bool("premiums", false, "compare empirical premiums and leave-one-issuer-out errors with -market")
	minPeers := f.Int("min-peers", 5, "minimum other issuers per coverage band for -premiums estimates")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() > 0 {
		return fmt.Errorf("unexpected arguments, use -inn for an issuer")
	}
	if *inn != "" && !validINN(*inn) {
		return fmt.Errorf("invalid corporate INN %q", *inn)
	}
	if *minimum < 0 || (*market == "" && (*minimum != 0 || *save != "")) {
		return fmt.Errorf("use -market with -save-market or a nonnegative -min-turnover")
	}
	if *premiums && *market == "" {
		return fmt.Errorf("-premiums requires -market")
	}
	if *minPeers < 1 || (!*premiums && *minPeers != 5) {
		return fmt.Errorf("use a positive -min-peers with -premiums")
	}
	cuts, err := parseBands(*sizes)
	if err != nil {
		return err
	}
	data := bundled
	if *path != "" {
		data, err = os.ReadFile(*path)
		if err != nil {
			return err
		}
	}
	s, err := readSnapshot(data)
	if err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	var filings []filing
	if !*only {
		if err = json.Unmarshal(verified, &filings); err != nil {
			return err
		}
	}
	rows, err := screen(s, filings, cuts)
	if err != nil {
		return err
	}
	if *inn != "" {
		i := sort.Search(len(rows), func(i int) bool { return rows[i].INN >= *inn })
		if i == len(rows) || rows[i].INN != *inn {
			return fmt.Errorf("INN %s is absent from the bond snapshot", *inn)
		}
		// The premium comparison needs the other issuers even for one INN.
		if !*premiums {
			rows = rows[i : i+1]
		}
		if *format == "" {
			*format = "json"
		}
	}
	if *market != "" {
		opts := marketOptions{format: *format, input: *market, save: *save, minimum: *minimum}
		if *premiums {
			opts.minPeers, opts.inn = *minPeers, *inn
		}
		return showMarket(w, s, rows, cuts, opts)
	}
	switch *format {
	case "", "summary":
		if *inn != "" {
			return fmt.Errorf("choose csv or json for a single issuer")
		}
		return summary(w, s, rows, cuts)
	case "csv":
		return export(w, s, rows)
	case "json":
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"registry_date": s.Date, "fy": s.Year, "unit": "thousand RUB", "issuers": rows})
	default:
		return fmt.Errorf("unknown format %q", *format)
	}
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil && err != flag.ErrHelp {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
