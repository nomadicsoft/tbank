# Russian bond issuer screen

This command counts each legal issuer once, even when it has many issues. It combines the Bank of Russia registry with standalone annual РСБУ accounts by ИНН and checks ОГРН. The optional market screen joins fixed-rate issues to MOEX prices by ISIN and measures spreads over the OFZ curve. It does not determine trading eligibility or place orders.

## Run from the repository root

Use Go 1.24 or newer. Only the Go standard library is required. Both issuer input files are embedded in the executable. The command never loads broker settings. Network access is limited to explicit market downloads.

```sh
go run ./bonds
go run ./bonds -inn 7806472555
go run ./bonds -inn 7708503727 -rfsd-only
go run ./bonds -format csv > issuers.csv
go run ./bonds -format json > issuers.json
go run ./bonds -sizes all
go run ./bonds -sizes 1,5
go test ./bonds
```

For a portable binary, use `go build -o bin/bonds ./bonds` or `go build -o bin/bonds.exe ./bonds` on Windows. In Windows PowerShell 5.1, pipe CSV output to `Set-Content -Encoding UTF8 issuers.csv` to preserve Cyrillic.

- The summary counts preliminary fixed-rate peers by revenue and interest coverage (ICR). The starting split is ₽3 billion. Change it with `-sizes` using ascending whole billions separated by commas. A boundary belongs to the higher band. Use `all` to pool issuers.
- `-inn` checks a 10-digit corporate ИНН and returns one issuer in JSON by default. A valid ИНН outside the registry snapshot returns an error. A registered issuer without accounts still appears.
- CSV and JSON retain excluded issuers and their reasons. Import INN, OGRN and identifiers as text to preserve leading zeroes. CSV includes fixed-rate ISINs. JSON includes every issue with its CBR ID, registration number and CFI, including the two without ISINs.
- `-rfsd-only` disables manual filings. `-snapshot path.zip` loads a replacement snapshot without recompiling.

## Reproduce the first screen

The **31 October 2026** CBR snapshot contains **2,414 RUB DB issues and 480 distinct issuers** after filtering. Of these, 409 have a FY2025 RFSD row. Some rows explicitly lack a filing. The filters below leave 245 issuers with usable financials outside sectors K and O, including 157 with at least one DBF issue. The three verified disclosures bring those counts to 248 and 160. Setting aside 22 issuers for review gives the following results.

| Standalone FY2025 revenue | ICR below 1× | 1× to below 2× | 2× and above | Issuers |
| --- | ---: | ---: | ---: | ---: |
| Below ₽3bn | 27 | 26 | 17 | 70 |
| ₽3bn and above | 26 | 20 | 22 | 68 |
| Total | 53 | 46 | 39 | 138 |

With `-rfsd-only` the same screen returns 135 issuers. These counts precede checks for actual exchange admission, maturity, coupon resets, offers, defaults, liquidity and comparable prices. The size cut is a research assumption. This snapshot cannot reproduce what an investor knew on a historical trading date.

## Financial and peer rules

All four financial lines are in **thousands of RUB** from a single annual statement. Line 2110 is sales revenue, 1600 is total assets, 2200 is profit from sales (an EBIT proxy), and 2330 is interest expense. Amounts preserve source signs. ICR is `2200 / abs(2330)`. Negative profit stays negative. Empty values are blank in CSV and null in JSON. Missing or zero interest never produces a ratio.

1. Keep RUB issues with CFI starting with `DB`. Group by ИНН, preserving each issue ID. Require one ОГРН per ИНН. Duplicate CBR IDs, conflicting ISINs or ambiguous RFSD joins stop the run.
2. Use a filed, non-imputed, full RFSD statement. `rfsd_status` distinguishes `OK`, `NO_ROW`, `NO_FILING`, `MISSING_LINE`, `ZERO_INTEREST`, `IMPUTED` and `FORM_REVIEW`. The latter covers simplified statements and incomplete flags.
3. For `NO_ROW` or `NO_FILING` only, [filings.json](data/filings.json) can supply all four amounts for the same fiscal year, ИНН and ОГРН. It records the issuer's disclosure ZIP and PDF pages for Rostelecom, RZD and СтанкоМашСтрой. РЖД prints an extra trailing zero on the line codes. The original RFSD status remains visible. Never mix filings or use a parent company's accounts.
4. `EXCLUDED` covers financial and public administration sectors (ОКВЭД K and O), missing ratios and missing or non-positive revenue. `NO_FIXED` retains other issuers without an issue whose CFI begins with `DBF`.
5. `REVIEW` sets aside possible head offices (70.1), collection agencies (82.91 or ПКО in the name), unknown industries, missing or non-positive assets, and revenue below 5% of assets. These are provisional checks for misleading standalone figures, particularly at holding companies. Only `PRELIMINARY` enters the table.

## Market spreads

Start with a dated market snapshot. The first two commands below are independent downloads. Use a completed trading day with a published [Bank of Russia OFZ curve](https://www.cbr.ru/hd_base/zcyc_params/). The CLI never switches sources or substitutes the previous day's curve on failure.

```sh
# Direct MOEX daily history
go run ./bonds -market 2026-12-16 -save-market var/bonds/daily.json

# Optional third-party intraday archive, tested on 14 and 16 December 2026
go run ./bonds -market mirror:2026-12-16 -save-market var/bonds/dec16.json

# Offline replay, using the same quotes and curve for all comparisons
go run ./bonds -market var/bonds/dec16.json
go run ./bonds -market var/bonds/dec16.json -inn 5835103100
go run ./bonds -market var/bonds/dec16.json -min-turnover 100000 -sizes all
go run ./bonds -market var/bonds/dec16.json -format csv > spreads.csv
go run ./bonds -market var/bonds/dec16.json -format json > spreads.json
```

`-save-market` creates a new file, including the source URL, date, normalized RUB quotes and 12 curve nodes. Choose a new name for each download. The ignored `var/` directory keeps market data local. The CSV and JSON reports contain the calculated observations. Only the file written by `-save-market` can be replayed with `-market`.

| Input | Price and yield | Limitations |
| --- | --- | --- |
| [MOEX ISS daily history](https://iss.moex.com/iss/history/engines/stock/markets/bonds/boards/TQCB/securities.json?date=2026-12-16&tradingsession=3&iss.meta=off) | Session 3 aggregate, `WAPRICE` in percent of par and its corresponding `YIELDATWAP` in percent per year. The importer follows `history.cursor` and checks each page. | The exchange returned HTTP 503 from the development environment. The direct parser was tested on synthetic multi-page fixtures. No yield ceiling is applied. |
| [Third-party ISS archive](https://github.com/rudnitskiyds-prog/invest-analytics/blob/4eefb0fc0c73f01af56d68b861fcc0df593b04d6/public/data/screener_bonds.json) | The [collector](https://github.com/rudnitskiyds-prog/invest-analytics/blob/4eefb0fc0c73f01af56d68b861fcc0df593b04d6/scripts/collect_data.py) uses last price with previous-price fallback and effective yield with exchange-yield fallback. The CLI converts fractional yields to percentages and requires positive reported turnover. | Collection time is a proxy for trade time. The 16 December snapshot omits yields below −10% and above 100% and lacks separate call, put and coupon-type fields. Earlier versions used different filters. |

The archive lookup takes the latest file committed by the end of the Moscow calendar day, then checks the file's own timestamp. It rejects other dates and snapshots collected before 07:00 MSK. GitHub's anonymous API limits apply. Both sources use only TQCB with an exact match to the registry ISIN. When the feed provides only SECID it must equal that ISIN. Missing quotes can reflect other boards, expired issues or gaps in the source.

### Reading the results

- The estimate follows [MOEX formula 31](https://www.moex.com/files/4pmhxzvda2tkqs08jcb19jmedh#page=12). Convert Macaulay duration in days to years using 365. Linearly interpolate the daily CBR zero yields at that duration. Compute `spread_bp = 100 × (yield_pct − ofz_pct)`. The published grid is rounded. Intraday observations and the daily curve have different timestamps. These estimates can differ from exchange G-spreads.
- For example, the 16 December archive shows 68.601% for СтанкоМашСтрой, RU000A10D3R8. At 402 days, interpolation between the one-year rate of 14.35% and two-year rate of 15.16% gives 14.43211% and a spread of 5,416.89 bp.
- CSV and JSON keep all registry DBF issues, including issuers outside the preliminary sample. Inspect `peer_status` for issuer eligibility and `market_status` for each issue. Missing fields stay blank or null. A zero yield is flagged for review. Negative spreads remain visible.
- The summary requires a future maturity, positive turnover, positive price, a usable yield and a duration within 0.25–30 years. The daily feed also requires a positive trade count. Stale trades, reported early options or yield dates, and conflicting coupon descriptions are set aside. A `THIN` issue keeps its spread but falls below the optional RUB turnover floor.
- Among eligible issues for each preliminary issuer, the highest turnover wins, with the lowest ISIN breaking ties. Filter on `selected=true` to reproduce the medians. This preserves one vote per ИНН. The results are descriptive. Credit events, guarantees, cash flows and sustained liquidity still need review before estimating a fair premium.

### Observed intraday sample

On 16 December 2026 at 17:24 MSK the archive matched 210 of 311 DBF issues from 138 preliminary issuers. Of these, 155 issues across **74 issuers** passed. The 55 other matches comprised 28 missing yields, 16 durations outside the curve, 5 without trades, 2 matured issues, 2 with options and 2 without a maturity date. A ₽100,000 minimum turnover reduced the sample to 131 issues across 67 issuers.

Each cell shows the number of distinct issuers and the median spread in basis points with no additional turnover floor.

| FY2025 revenue | ICR below 1× | 1× to below 2× | 2× and above |
| --- | ---: | ---: | ---: |
| Below ₽3bn | 8 / 4,231 | 11 / 4,758 | 13 / 1,759 |
| ₽3bn and above | 17 / 660 | 13 / 405 | 12 / 733 |

The medians do not consistently decline with rising coverage. Avoid treating this single snapshot as a rating scale. The screen rejects market dates before the registry snapshot. Later dates still use the embedded issuer universe until it is refreshed.

## Empirical premiums and issuer review

Add `-premiums` to any market run. A saved market file keeps the experiment offline.

```sh
go run ./bonds -market var/bonds/dec16.json -premiums
go run ./bonds -market var/bonds/dec16.json -premiums -inn 5835103100
go run ./bonds -market var/bonds/dec16.json -premiums -format csv > issuer-review.csv
go run ./bonds -market var/bonds/dec16.json -premiums -format json > premiums.json
go run ./bonds -market var/bonds/dec16.json -premiums -sizes 3,100 -min-peers 5
go run ./bonds -market var/bonds/dec16.json -premiums -min-turnover 100000
```

- **Summary** shows the whole sample by revenue and interest coverage, then compares three methods by holding out each issuer in turn. The middle 50% of observations fall between P25 and P75. A dash means there is no estimate.
- **CSV** keeps one row per registry ИНН. For market comparisons, filter to `peer_status=PRELIMINARY` and `market_status=OK`. Review `size_gap_bp` and `gap_bp` together. A positive gap means the observed spread exceeds the reference. A large gap may reflect a credit event, an unusual bond feature or thin trading.
- **JSON** contains the cells, validation errors and issuer comparisons. A single `-inn` lookup shows that issuer and the other names in its revenue band. `in_premium_pool` identifies exactly which peers contributed to its estimate.

The issuer's own issues never enter its reference values. Each coverage band needs `-min-peers` other issuers (default 5) to contribute to a fitted premium. Sparse bands retain their raw observations with `INSUFFICIENT_PEERS`. A qualifying issuer with no usable quote can receive a peer premium, while its observed spread, implied yield and gap remain empty. For individual issue exclusions rerun `-market` with the same ИНН and omit `-premiums`.

See [the method and seven-date comparison](PREMIUMS.md) for the pooling rule, sensitivity checks and limitations.

## Refresh the issuer data

The checked-in [snapshot.zip](data/snapshot.zip) contains a single UTF-8 JSON file. Its issue and statement arrays preserve the selected input fields before the join. It records SHA-256 sums of the CBR ZIP and uncompressed Parquet. To inspect the JSON, use `unzip -p bonds/data/snapshot.zip snapshot.json`.

Only the preparation step uses Python 3.11+, DuckDB and openpyxl. Download the [CBR registry archive](https://www.cbr.ru/registries/rcb/reestr-cb/) and one [annual RFSD Parquet ZIP](https://tochno.st/datasets/rfsd). The following commands use the exact editions in this checkout. Run them from the repository root in a shell with Python 3.11+ and curl.

```sh
mkdir -p var/bonds
curl -fL https://www.cbr.ru/vfs/registers/rcb/list_reestrcb_20261031.zip -o var/bonds/cbr.zip
curl -fL https://storage.yandexcloud.net/tochno-st-catalog/FNS/data_rfsd_152_v20260904/by_years/data_152_rfsd_2025_v20260904_parquet.zip -o var/bonds/rfsd.zip
python3 -m venv var/bonds/venv
var/bonds/venv/bin/python -m pip install duckdb openpyxl
var/bonds/venv/bin/python bonds/prepare.py var/bonds/cbr.zip var/bonds/rfsd.zip var/bonds/candidate.zip
go run ./bonds -snapshot var/bonds/candidate.zip
go run ./bonds -snapshot var/bonds/candidate.zip -format csv > var/bonds/candidate.csv
```

On Windows use `curl.exe`, `py -3` and `var\bonds\venv\Scripts\python.exe`. The RFSD argument can also be an extracted annual Parquet file. Keep the full source archives under the ignored `var/` directory. Review the output before replacing `bonds/data/snapshot.zip`. For a new year, verify the filing links, controls and expected counts in `screen_test.go` and update this table. Rebuild any standalone binary after updating embedded files.

## Sources

- [Bank of Russia securities registry](https://www.cbr.ru/registries/rcb/reestr-cb/) and [field guide](https://www.cbr.ru/vfs/registers/rcb/reestrcb.pdf). The import selects RUB DB issues and keeps identifiers and issuer names.
- [Russian Financial Statements Database](https://github.com/irlcode/RFSD), Sergey Bondarkov, Victor Ledenev and Dmitriy Skougarevskiy, [Scientific Data (2025)](https://doi.org/10.1038/s41597-025-05150-1), [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). The [Точно.ст](https://tochno.st/datasets/rfsd) release of 4 September 2026 was filtered to FY2025 rows matching the registry ИННs. The extract retains identity, industry, reporting flags and four financial lines. The CLI calculates ratios, review flags and peer groups.
- [Interfax issuer disclosures](https://www.e-disclosure.ru/). The three supplementary rows were transcribed from the issuers' annual standalone statements. The CLI performs no PDF scraping or OCR.
