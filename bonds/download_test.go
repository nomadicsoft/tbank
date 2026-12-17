package main

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// Synthetic pages include the distinct last-trade price/yield, a previous
// offer, a EUR nominal settled in RUB and an ISIN different from SECID.
const historyFixture = `{
 "history":{"columns":["TRADEDATE","BOARDID","TRADINGSESSION","SECID","ISIN","MATDATE","FACEUNIT","CURRENCYID","OFFERDATE","BUYBACKDATE","CALLOPTIONDATE","NUMTRADES","VALUE","DURATION","CLOSE","YIELDCLOSE","WAPRICE","YIELDATWAP","LASTTRADEDATE","COUPON_DETAILS"],
 "data":[["2026-12-16","TQCB",3,"ticker","RU000A10D3R8","2029-01-01","SUR","SUR","2025-01-01","0000-00-00",null,2,250000,365,91.0,27,99.5,17,"2026-12-16","Фиксированный с известными купонами"],
 ["2026-12-16","TQCB",3,"other","other","2029-01-01","EUR","SUR",null,null,null,10,100000,112,99,20,99,20,null,null]]},
 "history.cursor":{"columns":["TOTAL","INDEX","PAGESIZE"],"data":[[3,0,2]]}
}`
const lastPage = `{
 "history":{"columns":["NUMTRADES","VALUE","WAPRICE","YIELDATWAP","DURATION","BOARDID","TRADEDATE","SECID","MATDATE","FACEUNIT","CURRENCYID","OFFERDATE","BUYBACKDATE","CALLOPTIONDATE","TRADINGSESSION"],
 "data":[[3,20000,50,113.75,380.0,"TQCB","2026-12-16","RU000A102QP4","2029-01-01","RUB","SUR",null,"2029-01-01","2028-01-01","3"]]},
 "history.cursor":{"columns":["INDEX","TOTAL","PAGESIZE"],"data":[[2,3,2]]}
}`
const curveFixture = `<table class="data spaced">
<tr><th>date</th><th>tenors</th></tr>
<tr><th>0,25</th><th>0,5</th><th>0,75</th><th>1</th><th>2</th><th>3</th><th>5</th><th>7</th><th>10</th><th>15</th><th>20</th><th>30</th></tr>
<tr><td><a href="zcyc/">16.12.2026</a></td><td>12,25</td><td>12,50</td><td>12,75</td><td>13,00</td><td>14,00</td><td>15,00</td><td>17,00</td><td>19,00</td><td>22,00</td><td>27,00</td><td>32,00</td><td>42,00</td></tr></table>`

func TestDailyISS(t *testing.T) {
	requests := 0
	m, err := loadMarket("2026-12-16", func(address string) ([]byte, error) {
		requests++
		u, _ := url.Parse(address)
		q := u.Query()
		if u.Host == "www.cbr.ru" && q.Get("UniDbQuery.From") == "16.12.2026" && q.Get("UniDbQuery.To") == "16.12.2026" {
			return []byte(curveFixture), nil
		}
		if u.Host == "iss.moex.com" && q.Get("date") == "2026-12-16" && q.Get("tradingsession") == "3" {
			switch q.Get("start") {
			case "0":
				return []byte(historyFixture), nil
			case "2":
				return []byte(lastPage), nil
			}
		}
		return nil, fmt.Errorf("bad request %s", address)
	})
	if err != nil || len(m.Quotes) != 2 || requests != 3 || m.Source != issDaily {
		t.Fatal(m, err, requests)
	}
	q := m.Quotes[0]
	if q.ISIN != "RU000A10D3R8" || *q.Price != 99.5 || *q.Yield != 17 || *q.Turnover != 250000 || q.Option != "" {
		t.Fatal(q)
	}
	if m.Quotes[1].Option != "2028-01-01" || *m.Quotes[1].Yield != 113.75 {
		t.Fatal(m.Quotes[1])
	}
	o := observation{Quote: &q, Issue: issue{ISIN: q.ISIN}}
	if got := o.measure(m, 0); got != "OK" || *o.Spread != 400 {
		t.Fatal(got, o)
	}
}

func TestRejectBrokenFeeds(t *testing.T) {
	for _, tc := range []struct{ source, old, new string }{
		{curveFixture, "16.12.2026", "15.12.2026"},
		{curveFixture, "0,75", "0,5"},
		{curveFixture, "12,50", "NaN"},
		{curveFixture, "<td>13,00</td>", ""},
		{historyFixture, "2026-12-16", "2026-12-15"},
		{historyFixture, "TQCB", "TQOB"},
		{historyFixture, `3,"ticker"`, `1,"ticker"`},
		{historyFixture, `"WAPRICE"`, `"CLOSE"`},
		{historyFixture, `"VALUE",`, ""},
		{historyFixture, "history.cursor", "invalid"},
		{lastPage, "[2,3,2]", "[0,3,2]"},
		{lastPage, "[2,3,2]", "[2,4,2]"},
	} {
		_, err := loadMarket("2026-12-16", func(u string) ([]byte, error) {
			s := historyFixture
			if strings.Contains(u, "cbr.ru") {
				s = curveFixture
			} else if strings.HasSuffix(u, "start=2") {
				s = lastPage
			}
			if s == tc.source {
				s = strings.Replace(s, tc.old, tc.new, 1)
			}
			return []byte(s), nil
		})
		if err == nil {
			t.Errorf("accepted replacement of %q with %q", tc.old, tc.new)
		}
	}
}

func TestIntradayMirror(t *testing.T) {
	sha := strings.Repeat("a", 40)
	m, err := loadMarket("mirror:2026-12-16", func(address string) ([]byte, error) {
		u, _ := url.Parse(address)
		switch u.Host {
		case "www.cbr.ru":
			return []byte(curveFixture), nil
		case "api.github.com":
			if u.Query().Get("until") != "2026-12-16T20:59:59Z" {
				t.Fatal(address)
			}
			return []byte(`[{"sha":"` + sha + `"}]`), nil
		case "raw.githubusercontent.com":
			if !strings.Contains(u.Path, "/"+sha+"/") {
				t.Fatal("unpinned snapshot")
			}
			return []byte(`{"source":"ISS MOEX","updated":"2026-12-16T14:24:20+00:00","data":[
				{"board":"TQOB","face_currency":"RUB"},
				{"board":"TQCB","face_currency":"USD"},
				{"board":"TQCB","secid":"RU000A10D3R8","face_currency":"RUB","volume_rub":15000,"yield":0.172736,"price_pct":102,"duration_days":365,"maturity_date":"2029-01-01"},
				{"board":"TQCB","secid":"RU000A102QP4","face_currency":"RUB","volume_rub":0,"yield":null,"price_pct":70,"duration_days":null,"maturity_date":"2028-01-01"}
			]}`), nil
		}
		return nil, fmt.Errorf("unexpected URL %s", u)
	})
	if err != nil || m.Source != mirror || len(m.Quotes) != 2 || *m.Quotes[0].Yield != 17.2736 || m.Quotes[1].Yield != nil {
		t.Fatal(m, err)
	}
	if _, err = m.index(); err != nil {
		t.Fatal(err)
	}
	o := observation{Quote: &m.Quotes[1], Issue: issue{ISIN: m.Quotes[1].ISIN}}
	if got := o.measure(m, 0); got != "NO_TRADES" {
		t.Fatal(got)
	}
}
