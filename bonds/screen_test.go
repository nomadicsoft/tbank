package main

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

// From the 13 standalone FY2025 reports. Positive expense magnitudes in thousands of RUB.
func TestAnnualFilingPairs(t *testing.T) {
	var buf bytes.Buffer
	if err := run([]string{"-format", "json"}, &buf); err != nil {
		t.Fatal(err)
	}
	var result struct {
		FY      int
		Issuers []issuer
	}
	if err := json.Unmarshal(buf.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.FY != 2025 || len(result.Issuers) != 480 {
		t.Fatalf("FY %d, issuers %d", result.FY, len(result.Issuers))
	}
	got := map[string]issuer{}
	for _, r := range result.Issuers {
		got[r.INN] = r
	}
	if len(got) != len(result.Issuers) {
		t.Fatal("more than one row per INN")
	}
	for _, tc := range []struct {
		inn              string
		profit, interest int64
		source           string
	}{
		{"7740000076", 104576618, 183657184, "RFSD"},
		{"7707049388", -1771042, 101836990, "DISCLOSURE"},
		{"7708503727", 405524034, 477319846, "DISCLOSURE"},
		{"7805688897", 246881, 339050, "RFSD"},
		{"5406305355", 2396120, 980934, "RFSD"},
		{"5835103100", 139228, 129240, "DISCLOSURE"},
		{"7806472555", 167028, 64516, "RFSD"},
		{"7801485085", 217482, 137871, "RFSD"},
		{"9721088350", 387084, 204063, "RFSD"},
		{"9715335241", -4520, 686741, "RFSD"},
		{"9715395000", 155710, 57236, "RFSD"},
		{"5520900173", 185834, 132502, "RFSD"},
		{"5257164835", 1363612, 2294526, "RFSD"},
	} {
		r := got[tc.inn]
		if r.Source != tc.source || r.Profit == nil || *r.Profit != tc.profit || r.Interest == nil || math.Abs(float64(*r.Interest)) != float64(tc.interest) || r.ICR == nil || *r.ICR != float64(tc.profit)/float64(tc.interest) {
			t.Errorf("%s failed filing comparison, source %q", tc.inn, r.Source)
		}
	}
	if got["2309085638"].PeerStatus != "REVIEW" {
		t.Error("low revenue relative to assets should trigger review")
	}
	if len(got["7813323258"].Issues) != 2 {
		t.Error("lost entries without ISIN")
	}
}

func TestIssuerCounts(t *testing.T) {
	for _, tc := range []struct {
		args   []string
		counts string
	}{
		{nil, "<3 27 26 17 70 >=3 26 20 22 68"},
		{[]string{"-rfsd-only"}, "<3 27 25 17 69 >=3 24 20 22 66"},
		{[]string{"-sizes", "all"}, "all 53 46 39 138"},
		{[]string{"-sizes", "1,5"}, "<1 20 13 10 43 1 to <5 13 17 13 43 >=5 20 16 16 52"},
	} {
		var buf bytes.Buffer
		if err := run(tc.args, &buf); err != nil {
			t.Fatal(err)
		}
		out := strings.Join(strings.Fields(buf.String()), " ")
		if !strings.Contains(out, "RUB DB issues 2414") || !strings.HasSuffix(out, tc.counts) {
			t.Errorf("%v: %s", tc.args, out)
		}
	}
}

func TestLookupAndCSV(t *testing.T) {
	var buf bytes.Buffer
	if err := run([]string{"-inn", "7708503727", "-rfsd-only", "-format", "csv"}, &buf); err != nil {
		t.Fatal(err)
	}
	records, err := csv.NewReader(&buf).ReadAll()
	if err != nil || len(records) != 2 {
		t.Fatalf("CSV %v, %v", records, err)
	}
	values := map[string]string{}
	for i, k := range records[0] {
		values[k] = records[1][i]
	}
	if values["inn"] != "7708503727" || values["icr"] != "" || values["rfsd_status"] != "NO_FILING" || values["line_2200_krub"] != "" {
		t.Fatal(values)
	}
	for _, args := range [][]string{{"-inn", "7740000075"}, {"-inn", "123"}, {"-sizes", "5,1"}, {"-sizes", "1,1"}, {"-sizes", "0"}, {"-format", "unknown"}} {
		if err := run(args, &buf); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func ptr[T any](x T) *T { return &x }

func fixture() snapshot {
	b := issue{ID: "1234", INN: "0107033922", OGRN: "1180105002758", Name: "example", CFI: "DBFUFB"}
	v := statement{INN: b.INN, OGRN: b.OGRN, OKVED: "10.1", Section: "C", Filed: ptr(1), Imputed: ptr(0), Simplified: ptr(0),
		amounts: amounts{Revenue: ptr(int64(3_000_000)), Assets: ptr(int64(4_000_000)), Profit: ptr(int64(200)), Interest: ptr(int64(-100))}}
	return snapshot{Year: 2025, Issues: []issue{b}, Statements: []statement{v}}
}

func TestMissingDataAndBoundaries(t *testing.T) {
	for _, tc := range []struct {
		status string
		set    func(*statement)
	}{
		{"IMPUTED", func(s *statement) { s.Imputed = ptr(1) }},
		{"NO_FILING", func(s *statement) { s.Filed = ptr(0) }},
		{"FORM_REVIEW", func(s *statement) { s.Simplified = ptr(1) }},
		{"FORM_REVIEW", func(s *statement) { s.Imputed = nil }},
		{"MISSING_LINE", func(s *statement) { s.Profit = nil }},
		{"MISSING_LINE", func(s *statement) { s.Interest = nil }},
		{"ZERO_INTEREST", func(s *statement) { s.Interest = ptr(int64(0)) }},
	} {
		s := fixture()
		tc.set(&s.Statements[0])
		rows, err := screen(s, nil, bands{3})
		if err != nil || rows[0].RFSDStatus != tc.status || rows[0].ICR != nil || rows[0].PeerStatus != "EXCLUDED" {
			t.Fatalf("%s: %v %v", tc.status, rows, err)
		}
	}
	s := fixture()
	for _, interest := range []int64{100, -100, 200} {
		s.Statements[0].Interest = &interest
		rows, err := screen(s, nil, bands{3})
		if err != nil {
			t.Fatal(err)
		}
		want := ">=2"
		if interest == 200 {
			want = "1 to <2"
		}
		if rows[0].SizeBand != ">=3" || rows[0].CoverageBand != want {
			t.Error(rows)
		}
	}
}

func TestJoinGuards(t *testing.T) {
	for _, change := range []func(*snapshot){
		func(s *snapshot) { s.Statements[0].OGRN = "other" },
		func(s *snapshot) { s.Issues = append(s.Issues, s.Issues[0]) },
		func(s *snapshot) { s.Statements = append(s.Statements, s.Statements[0]) },
	} {
		s := fixture()
		change(&s)
		if _, err := screen(s, nil, nil); err == nil {
			t.Error("accepted ambiguous join")
		}
	}
	s := fixture()
	v := s.Statements[0]
	f := filing{Year: s.Year, INN: v.INN, OGRN: v.OGRN, amounts: v.amounts, URL: "issuer", Pages: "1"}
	s.Statements[0].Interest = nil
	rows, err := screen(s, []filing{f}, nil)
	if err != nil || rows[0].Interest != nil || rows[0].ICR != nil {
		t.Fatal("combined two statements")
	}
	s.Statements = nil
	f.Year--
	rows, err = screen(s, []filing{f}, nil)
	if err != nil || rows[0].RFSDStatus != "NO_ROW" || rows[0].ICR != nil {
		t.Fatal("accepted stale disclosure")
	}
}
