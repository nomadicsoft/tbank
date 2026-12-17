"""Build the offline research inputs from one CBR archive and one RFSD annual file."""

import argparse
import datetime
import hashlib
import json
from pathlib import Path
import re
import shutil
import tempfile
import zipfile

import duckdb
import openpyxl


def sha256(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def member(archive, suffix):
    matches = [n for n in archive.namelist() if n.lower().endswith(suffix)]
    if len(matches) != 1:
        raise ValueError(f"Expected one {suffix} in {archive.filename}")
    return matches[0]


def registry(path):
    with zipfile.ZipFile(path) as archive:
        with archive.open(member(archive, ".xlsx")) as source:
            book = openpyxl.load_workbook(source, read_only=True, data_only=True)
            sheet = book.active
            date = re.search(r"\d{2}\.\d{2}\.\d{4}", sheet.title)
            if not date:
                raise ValueError(f"Unknown registry date in {sheet.title}")
            as_of = datetime.datetime.strptime(date[0], "%d.%m.%Y").date()
            rows = sheet.values
            columns = [str(c).strip() for c in next(rows)]
            keys = ["Идентификатор ценной бумаги в Банке России", "ISIN",
                    "Регистрационный номер выпуска ценных бумаг", "CFI",
                    "Валюта номинала ценной бумаги", "ИНН эмитента", "ОГРН эмитента",
                    "Полное наименование эмитента из ЕГРЮЛ", "Краткое наименование эмитента из ЕГРЮЛ"]
            indices = [columns.index(k) for k in keys]
            issues = []
            for row in rows:
                cbid, isin, regno, cfi, ccy, inn, ogrn, full, name = (
                    str(row[i] or "").strip() for i in indices
                )
                if ccy == "RUB" and cfi.startswith("DB"):
                    issues.append(dict(cbr_id=cbid, isin=isin, regno=regno, cfi=cfi,
                                       inn=inn, ogrn=ogrn, name=name or full))
            book.close()
    if not issues:
        raise ValueError("No RUB DB instruments in registry")
    return as_of.isoformat(), sorted(issues, key=lambda r: (r["inn"], r["cbr_id"]))


def financials(path, inns):
    with duckdb.connect() as db:
        db.read_parquet(str(path)).create_view("annual_data")
        years = db.execute("SELECT DISTINCT year FROM annual_data").fetchall()
        if len(years) != 1 or not years[0][0]:
            raise ValueError("Expected one annual RFSD partition")
        year = int(years[0][0])
        result = db.execute("""
            SELECT inn, ogrn, okved, okved_section, filed, imputed, simplified,
                   line_2110, line_2200, line_2330, line_1600
            FROM annual_data WHERE inn IN (SELECT unnest(?)) ORDER BY inn
        """, [sorted(inns)])
        fields = [col[0] for col in result.description]
        records = []
        for values in result.fetchall():
            row = dict(zip(fields, values))
            for key in fields[4:]:
                value = row[key]
                if value is not None:
                    if int(value) != value:
                        raise ValueError(f"Non-integral {key} for {row['inn']}")
                    row[key] = int(value)
            records.append(row)
        if not records or len({r["inn"] for r in records}) != len(records):
            raise ValueError("No matching RFSD rows or ambiguous issuer IDs")
        return year, records


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cbr", type=Path, help="Bank of Russia registry ZIP")
    parser.add_argument("rfsd", type=Path, help="Annual RFSD Parquet or Parquet ZIP")
    parser.add_argument("output", type=Path, help="Output snapshot ZIP")
    args = parser.parse_args()
    date, issues = registry(args.cbr)
    with tempfile.TemporaryDirectory() as tmp:
        path = args.rfsd
        if path.suffix.lower() == ".zip":
            path = Path(tmp) / "annual.parquet"
            with zipfile.ZipFile(args.rfsd) as archive:
                with archive.open(member(archive, ".parquet")) as src, path.open("wb") as out:
                    shutil.copyfileobj(src, out)
        fy, statements = financials(path, {i["inn"] for i in issues})
        snapshot = dict(registry_date=date, year=fy, cbr_sha256=sha256(args.cbr),
                        parquet_sha256=sha256(path), issues=issues, statements=statements)
    # Fixed ZIP metadata makes refreshing from the same inputs reproducible.
    raw = json.dumps(snapshot, ensure_ascii=False, allow_nan=False, indent=1) + "\n"
    with zipfile.ZipFile(args.output, "w") as archive:
        archive.writestr(zipfile.ZipInfo("snapshot.json"), raw, zipfile.ZIP_DEFLATED, 9)
    print(f"{date} · {len(issues)} RUB DB issues · {len(statements)} FY{fy} RFSD rows")


if __name__ == "__main__":
    main()
