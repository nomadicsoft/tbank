package main

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"time"
)

//go:embed data/snapshot.zip
var bundled []byte

//go:embed data/filings.json
var verified []byte

type snapshot struct {
	Date       string      `json:"registry_date"`
	Year       int         `json:"year"`
	CBRHash    string      `json:"cbr_sha256"`
	RFSDHash   string      `json:"parquet_sha256"`
	Issues     []issue     `json:"issues"`
	Statements []statement `json:"statements"`
}

type issue struct {
	ID    string `json:"cbr_id"`
	ISIN  string `json:"isin"`
	RegNo string `json:"regno"`
	CFI   string `json:"cfi"`
	INN   string `json:"inn"`
	OGRN  string `json:"ogrn"`
	Name  string `json:"name"`
}

// Amounts are integral thousands of RUB. A missing line and a reported zero differ.
type amounts struct {
	Revenue  *int64 `json:"line_2110"`
	Profit   *int64 `json:"line_2200"`
	Interest *int64 `json:"line_2330"`
	Assets   *int64 `json:"line_1600"`
}

type statement struct {
	INN        string `json:"inn"`
	OGRN       string `json:"ogrn"`
	OKVED      string `json:"okved"`
	Section    string `json:"okved_section"`
	Filed      *int   `json:"filed"`
	Imputed    *int   `json:"imputed"`
	Simplified *int   `json:"simplified"`
	amounts
}

type filing struct {
	Year  int    `json:"year"`
	INN   string `json:"inn"`
	OGRN  string `json:"ogrn"`
	URL   string `json:"url"`
	Pages string `json:"pages"`
	amounts
}

func readSnapshot(data []byte) (snapshot, error) {
	var s snapshot
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return s, err
	}
	f, err := z.Open("snapshot.json")
	if err != nil {
		return s, err
	}
	defer f.Close()
	// Read to EOF so the archive's checksum is verified.
	const maxSize = 32 << 20
	raw, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return s, err
	}
	if len(raw) > maxSize {
		return s, fmt.Errorf("snapshot exceeds %d bytes", maxSize)
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		return s, err
	}
	date, err := time.Parse(time.DateOnly, s.Date)
	if err != nil || s.Year < 2000 || s.Year > date.Year() || len(s.Issues) == 0 || len(s.Statements) == 0 {
		return s, fmt.Errorf("invalid snapshot dates or empty input")
	}
	return s, nil
}

func validINN(inn string) bool {
	if len(inn) != 10 {
		return false
	}
	sum := 0
	for i, w := range [...]int{2, 4, 10, 3, 5, 9, 4, 6, 8, 0} {
		if inn[i] < '0' || inn[i] > '9' {
			return false
		}
		sum += w * int(inn[i]-'0')
	}
	return sum > 0 && sum%11%10 == int(inn[9]-'0')
}
