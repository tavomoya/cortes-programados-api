"""Print the tables of a PDF or XLSX schedule as JSON.

Usage: tables.py FILE. The Go side embeds this script and gives the cells their
meaning; this file only deals with geometry.
"""

import datetime
import json
import re
import sys

DAY = re.compile(r"(lunes|martes|mi[eé]rcoles|jueves|viernes|s[aá]bado|domingo)$", re.I)


def headings(words):
    """Day titles such as "LUNES 14 DE DICIEMBRE", wherever they are printed."""
    found = []
    for i, word in enumerate(words[:-3]):
        run = words[i : i + 4]
        if DAY.match(word["text"]) and run[1]["text"].isdigit() and run[2]["text"].lower() == "de":
            found.append({
                "text": " ".join(w["text"] for w in run),
                "x": (run[0]["x0"] + run[3]["x1"]) / 2,
                "top": word["top"],
            })
    return found


def pdf_table(page, table):
    texts = table.extract()
    widest = max(table.rows, key=lambda r: sum(c is not None for c in r.cells))
    rows = []
    for row, cells in zip(table.rows, texts):
        # Some headers are one merged cell. Give each column the words over it.
        if any(c and "provincia" in c.lower() and "municipio" in c.lower() for c in cells):
            words = page.crop(row.bbox, strict=False).extract_words()
            cells = [
                c and " ".join(w["text"] for w in words if c[0] <= (w["x0"] + w["x1"]) / 2 < c[2])
                for c in widest.cells
            ]
        rows.append({"top": row.bbox[1], "cells": cells})
    columns = [[c[0], c[2]] if c else None for c in widest.cells]
    return {"columns": columns, "rows": rows}


def read_pdf(path):
    import pdfplumber

    with pdfplumber.open(path) as doc:
        for page in doc.pages:
            yield {
                "headings": headings(page.extract_words()),
                "tables": [pdf_table(page, t) for t in page.find_tables()],
            }


def read_xlsx(path):
    import openpyxl

    def text(value):
        if value is None:
            return None
        if isinstance(value, datetime.datetime):
            return value.strftime("%d-%m-%Y")
        if isinstance(value, datetime.time):
            return value.strftime("%H:%M")
        return str(value)

    # A file object, because openpyxl refuses paths without the right extension.
    for sheet in openpyxl.load_workbook(open(path, "rb"), data_only=True):
        rows = [{"top": i, "cells": [text(v) for v in r]} for i, r in enumerate(sheet.iter_rows(values_only=True))]
        yield {"headings": [], "tables": [{"columns": [], "rows": rows}]}


def main():
    path = sys.argv[1]
    with open(path, "rb") as f:
        magic = f.read(4)
    if magic == b"%PDF":
        pages = list(read_pdf(path))
    elif magic == b"PK\x03\x04":
        pages = list(read_xlsx(path))
    else:
        sys.exit("not a PDF or XLSX file")
    json.dump(pages, sys.stdout)


main()
