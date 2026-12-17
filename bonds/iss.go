package main

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

type issTable struct {
	Columns []string
	Data    [][]json.RawMessage
}

// Decode by column name, not position. ISS can append or reorder fields.
func (t issTable) decode(row []json.RawMessage, dst any) error {
	if len(row) != len(t.Columns) {
		return fmt.Errorf("ISS returned %d values under %d columns", len(row), len(t.Columns))
	}
	fields := make(map[string]json.RawMessage, len(row))
	for i, name := range t.Columns {
		if fields[name] != nil {
			return fmt.Errorf("duplicate ISS column %s", name)
		}
		fields[name] = row[i]
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

// Go's JSON decoder matches ISS column names case-insensitively.
type historyRow struct {
	BoardID, TradeDate, LastTradeDate, ISIN, SecID, FaceUnit, CurrencyID, MatDate string
	BuybackDate, OfferDate, CallOptionDate, PutOptionDate, DateYieldFromIssuer    string
	CouponDetails                                                                 string `json:"COUPON_DETAILS"`
	TradingSession                                                                json.Number
	NumTrades                                                                     *int
	Value, WAPrice, YieldAtWAP, Duration                                          *float64
}

func earlyDate(maturity, date string, events ...string) string {
	var first string
	for _, event := range events {
		if event >= date && event < maturity && (first == "" || event < first) {
			first = event
		}
	}
	return first
}

func rub(s string) bool { return s == "RUB" || s == "SUR" }

func (m *marketData) addHistory(h issTable) error {
	for _, name := range []string{"TRADEDATE", "BOARDID", "SECID", "TRADINGSESSION", "NUMTRADES", "VALUE", "FACEUNIT", "CURRENCYID", "MATDATE", "OFFERDATE", "BUYBACKDATE", "WAPRICE", "YIELDATWAP", "DURATION"} {
		if !slices.Contains(h.Columns, name) {
			return fmt.Errorf("missing ISS column %s", name)
		}
	}
	for _, row := range h.Data {
		var r historyRow
		if err := h.decode(row, &r); err != nil {
			return err
		}
		if r.TradeDate != m.Date || r.BoardID != "TQCB" || r.TradingSession.String() != "3" {
			return fmt.Errorf("unexpected ISS date, board or session for %s: %s %s %s", r.SecID, r.TradeDate, r.BoardID, r.TradingSession)
		}
		if !rub(r.FaceUnit) || !rub(r.CurrencyID) {
			continue
		}
		if r.ISIN == "" {
			r.ISIN = r.SecID
		} // matched only by exact registry ISIN
		q := quote{ISIN: r.ISIN, Price: r.WAPrice, Yield: r.YieldAtWAP, Trades: r.NumTrades,
			Turnover: r.Value, Maturity: r.MatDate, LastTrade: r.LastTradeDate, Coupon: strings.TrimSpace(r.CouponDetails)}
		q.Option = earlyDate(q.Maturity, m.Date, r.OfferDate, r.BuybackDate, r.CallOptionDate, r.PutOptionDate, r.DateYieldFromIssuer)
		if r.Duration != nil {
			days := int(*r.Duration)
			if float64(days) != *r.Duration {
				return fmt.Errorf("nonintegral ISS duration for %s", r.ISIN)
			}
			q.Days = &days
		}
		m.Quotes = append(m.Quotes, q)
	}
	return nil
}

func (m *marketData) fetchISS(get getFunc) error {
	m.Source = issDaily
	m.URL = "https://iss.moex.com/iss/history/engines/stock/markets/bonds/boards/TQCB/securities.json?date=" + m.Date + "&tradingsession=3&iss.meta=off"
	total := -1
	for offset := 0; offset != total; {
		data, err := get(m.URL + "&start=" + strconv.Itoa(offset))
		if err != nil {
			return err
		}
		var page struct {
			History issTable
			Cursor  issTable `json:"history.cursor"`
		}
		if err = json.Unmarshal(data, &page); err != nil {
			return err
		}
		var cur struct{ Index, Total *int }
		if len(page.Cursor.Data) != 1 {
			return fmt.Errorf("missing ISS history cursor")
		}
		if err = page.Cursor.decode(page.Cursor.Data[0], &cur); err != nil {
			return err
		}
		n := len(page.History.Data)
		if cur.Index == nil || *cur.Index != offset || cur.Total == nil || *cur.Total > 100000 ||
			(total >= 0 && total != *cur.Total) || n == 0 || offset+n > *cur.Total {
			return fmt.Errorf("empty or inconsistent ISS history page at offset %d", offset)
		}
		total = *cur.Total
		if err := m.addHistory(page.History); err != nil {
			return err
		}
		offset += n
	}
	return nil
}
