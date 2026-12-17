# Russian bond issuer screen

This command counts each legal issuer once, even when it has many issues. It combines the Bank of Russia registry with standalone annual РСБУ accounts by ИНН and checks ОГРН. The results are for credit research. They contain no prices, spreads, trading eligibility or orders.

## Run from the repository root

Use Go 1.24 or newer. Only the Go standard library is required. Both input files are embedded in the executable. The command never loads broker settings or contacts external services.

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

## Refresh the data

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
