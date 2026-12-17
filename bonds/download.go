package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type getFunc func(string) ([]byte, error)

func download(address string) ([]byte, error) {
	client := http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tbank-bonds/1.0 (+https://github.com/nomadicsoft/tbank)")
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", res.Request.URL.Host, res.Status)
	}
	const limit = 16 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if len(data) > limit {
		return nil, fmt.Errorf("oversized response from %s", res.Request.URL.Host)
	}
	return data, err
}

// A dated request fetches both sources. A file replays the two together,
// without contacting either server or following any links in the file.
func loadMarket(arg string, get getFunc) (marketData, error) {
	var m marketData
	date, archived := strings.CutPrefix(arg, "mirror:")
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		if archived {
			return m, fmt.Errorf("expected mirror:YYYY-MM-DD")
		}
		data, err := os.ReadFile(arg)
		if err != nil {
			return m, err
		}
		err = json.Unmarshal(data, &m)
		return m, err
	}
	m.Date = date
	m.Curve, err = fetchCurve(day, get)
	if err != nil {
		return m, fmt.Errorf("CBR curve for %s: %w", date, err)
	}
	if archived {
		err = m.fetchMirror(day, get)
	} else {
		err = m.fetchISS(get)
	}
	if err != nil {
		return m, fmt.Errorf("%s %s: %w", m.Source, date, err)
	}
	return m, nil
}

func saveMarket(path string, m marketData) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(m)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

// A weekend or missing fixing must not silently select an adjacent day.
// Check all tenor labels to catch CBR table layout changes.
func fetchCurve(day time.Time, get getFunc) (curve, error) {
	var c curve
	date := day.Format("02.01.2006")
	data, err := get("https://www.cbr.ru/hd_base/zcyc_params/?UniDbQuery.Posted=True&UniDbQuery.From=" + date + "&UniDbQuery.To=" + date)
	if err != nil {
		return c, err
	}
	start := bytes.Index(data, []byte(`<table class="data spaced">`))
	if start < 0 {
		return c, fmt.Errorf("missing rates table")
	}
	end := bytes.Index(data[start:], []byte("</table>"))
	if end < 0 {
		return c, fmt.Errorf("incomplete rates table")
	}
	var table struct {
		Rows []struct {
			Headers []string `xml:"th"`
			Cells   []struct {
				Date  string `xml:"a"`
				Value string `xml:",chardata"`
			} `xml:"td"`
		} `xml:"tr"`
	}
	if err := xml.Unmarshal(data[start:start+end+len("</table>")], &table); err != nil {
		return c, err
	}
	if len(table.Rows) != 3 || len(table.Rows[1].Headers) != len(tenors) ||
		len(table.Rows[2].Cells) != len(tenors)+1 || table.Rows[2].Cells[0].Date != date {
		return c, fmt.Errorf("expected one full curve for %s", date)
	}
	number := func(s string) (float64, error) {
		return strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(s), ",", "."), 64)
	}
	c.Date = day.Format(time.DateOnly)
	for i, years := range tenors {
		t, err := number(table.Rows[1].Headers[i])
		if err != nil || t != years {
			return c, fmt.Errorf("expected %.2f-year tenor", years)
		}
		rate, err := number(table.Rows[2].Cells[i+1].Value)
		if err != nil || math.IsInf(rate, 0) || math.IsNaN(rate) {
			return c, fmt.Errorf("invalid rate at %.2f years", years)
		}
		c.Rates = append(c.Rates, &rate)
	}
	return c, nil
}

// This optional public archive contains intraday TQCB observations. The
// commit time chooses a candidate file, never the observation date.
func (m *marketData) fetchMirror(day time.Time, get getFunc) error {
	m.Source = mirror
	const repo = "rudnitskiyds-prog/invest-analytics"
	const path = "public/data/screener_bonds.json"
	end := time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, moscow)
	until := end.UTC().Format(time.RFC3339)
	data, err := get("https://api.github.com/repos/" + repo + "/commits?path=" + path + "&until=" + url.QueryEscape(until) + "&per_page=1")
	if err != nil {
		return err
	}
	var commits []struct{ SHA string }
	if err = json.Unmarshal(data, &commits); err != nil {
		return err
	}
	if len(commits) == 0 || !regexp.MustCompile("^[a-f0-9]{40}$").MatchString(commits[0].SHA) {
		return fmt.Errorf("no valid archive commit")
	}
	m.URL = "https://raw.githubusercontent.com/" + repo + "/" + commits[0].SHA + "/" + path
	data, err = get(m.URL)
	if err != nil {
		return err
	}
	var archive struct {
		Source, Updated string
		Data            []struct {
			SecID, Board string
			Currency     string   `json:"face_currency"`
			Maturity     string   `json:"maturity_date"`
			Offer        string   `json:"offer_date"`
			Price        *float64 `json:"price_pct"`
			Yield        *float64
			Days         *int     `json:"duration_days"`
			Turnover     *float64 `json:"volume_rub"`
		}
	}
	if err = json.Unmarshal(data, &archive); err != nil {
		return err
	}
	if archive.Source != "ISS MOEX" {
		return fmt.Errorf("unexpected archive source %q", archive.Source)
	}
	m.AsOf = archive.Updated
	for _, r := range archive.Data {
		if r.Board != "TQCB" || r.Currency != "RUB" {
			continue
		}
		q := quote{ISIN: r.SecID, Maturity: r.Maturity, Price: r.Price, Days: r.Days, Turnover: r.Turnover}
		if r.Yield != nil {
			// Archive yields are fractions rounded to six decimal places.
			pct := math.Round(*r.Yield*1e6) / 1e4
			q.Yield = &pct
		}
		q.Option = earlyDate(q.Maturity, m.Date, r.Offer)
		m.Quotes = append(m.Quotes, q)
	}
	return nil
}
