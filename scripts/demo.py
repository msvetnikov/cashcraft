#!/usr/bin/env python3
"""Exercise a running CashCraft gateway. Uses only the Python standard library."""

import argparse
import csv
import io
import json
import os
import secrets
import sys
import uuid
from urllib.error import HTTPError
from urllib.parse import quote
from urllib.request import Request, urlopen


class DemoFailure(Exception):
    pass


def check(condition, message):
    if not condition:
        raise DemoFailure(message)


class Client:
    def __init__(self, url):
        self.url = url.rstrip("/")
        self.token = None

    def call(self, method, path, body=None, expected=200, content_type="application/json"):
        headers = {}
        if self.token:
            headers["Authorization"] = "Bearer " + self.token
        data = None
        if body is not None:
            headers["Content-Type"] = content_type
            data = (json.dumps(body) if content_type == "application/json" else body).encode("utf-8")
        request = Request(self.url + path, data=data, headers=headers, method=method)
        try:
            response = urlopen(request, timeout=25)
        except HTTPError as e:
            response = e
        with response:
            text = response.read().decode("utf-8")
            check(response.status == expected,
                  f"{method} {path}: expected {expected}, received {response.status}. {text[:300]}")
            if response.headers.get_content_type() == "application/json":
                return json.loads(text)
            return text

    def register(self):
        credentials = {
            "email": f"demo-{uuid.uuid4().hex}@example.org",
            "password": secrets.token_urlsafe(24),
        }
        registration = self.call("POST", "/auth/register", credentials, expected=201)
        check(registration.get("access_token"), "Registration did not issue a token")
        self.token = self.call("POST", "/auth/login", credentials)["access_token"]


def run(url):
    client = Client(url)
    check(client.call("GET", "/ping")["status"] == "ok", "Gateway did not answer /ping")
    client.call("GET", "/api/transactions", expected=401)
    client.register()
    food = "Продукты"
    transport = "Транспорт"
    budget_path = "/api/budgets/" + quote(food)
    limit = {"category": food, "limit_cents": 200_000}
    client.call("POST", "/api/budgets", limit, expected=201)
    check(client.call("GET", budget_path) == limit, "Incorrect saved budget")
    for _ in range(2):
        check(client.call("GET", "/api/budgets")["items"] == [limit], "Unexpected budget list")

    tx = {"amount_cents": 75_000, "category": food, "date": "2026-11-02", "description": "Рынок"}
    item = client.call("POST", "/api/transactions", tx, expected=201)
    tx_path = f"/api/transactions/{item['id']}"
    check(client.call("GET", tx_path) == item, "GET returned a different transaction")
    client.call("POST", "/api/transactions", {**tx, "amount_cents": 130_000}, expected=409)
    check(len(client.call("GET", "/api/transactions")["items"]) == 1, "Rejected transaction was saved")
    print("1. Budget stored. Over-budget purchase rejected with HTTP 409.")

    header = ["date", "category", "amount_cents", "description"]
    data = io.StringIO(newline="")
    writer = csv.writer(data)
    writer.writerows([
        header,
        ["2026-11-10", food, 25_000, "Чай, кофе"],
        ["2026-11-11", transport, 8_000, "Билет"],
        ["2026-11-31", transport, 100, "Invalid date"],
    ])
    imported = client.call("POST", "/api/transactions/import.csv", data.getvalue(), content_type="text/csv")
    check(imported["imported"] == 2 and [e["row"] for e in imported["errors"]] == [4],
          "CSV row diagnostics did not match the submitted file")
    exported = client.call("GET", "/api/transactions/export.csv")
    reader = csv.DictReader(io.StringIO(exported))
    rows = list(reader)
    check(reader.fieldnames == header and len(rows) == 3, "Incorrect export schema or row count")
    print("2. CSV imported two purchases. Invalid date reported at row 4.")

    period = "/api/reports/summary?from=2026-11-01&to=2026-11-30"
    report = client.call("GET", period)
    check(report == client.call("GET", period), "Repeated report differs")
    by_category = {row["category"]: row for row in report["categories"]}
    check(report["total_cents"] == 108_000 and by_category[food]["budget_percent"] == 50
          and by_category[food]["spent_cents"] == 100_000 and by_category[transport]["spent_cents"] == 8_000,
          f"Incorrect report totals: {report}")
    print("3. November report: 1,080 RUB total; groceries 50% of budget. Repeated report matches.")

    other = Client(url)
    other.register()
    check(other.call("GET", period)["total_cents"] == 0 and other.call("GET", "/api/budgets")["items"] == [],
          "Another account received data from the first account")
    other.call("GET", tx_path, expected=404)
    other.call("DELETE", tx_path, expected=404)
    again = other.call("POST", "/api/transactions/import.csv", exported, content_type="text/csv")
    check(again == {"imported": 3, "errors": []} and other.call("GET", period)["total_cents"] == 108_000,
          "Export/import round trip changed the data")
    print("4. Second account started empty. CSV round trip reproduced the report total.")

    client.call("PUT", tx_path, {**tx, "amount_cents": 70_000})
    client.call("PUT", budget_path, {"limit_cents": 190_000})
    updated = client.call("GET", period)
    food_report = next(c for c in updated["categories"] if c["category"] == food)
    check(updated["total_cents"] == 103_000 and food_report["budget_percent"] == 50, "Stale report after edit")
    check(client.call("GET", "/api/budgets")["items"][0]["limit_cents"] == 190_000, "Stale budget list")
    client.call("DELETE", tx_path, expected=204)
    check(client.call("GET", period)["total_cents"] == 33_000, "Stale report after deletion")
    client.call("DELETE", budget_path, expected=204)
    check(client.call("GET", "/api/budgets")["items"] == [], "Deleted budget remains visible")
    print("5. Updates and deletes reflected in reports and budget lists.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("url", nargs="?", default=os.environ.get("DEMO_BASE_URL", "http://127.0.0.1:8080"))
    try:
        run(parser.parse_args().url)
    except (DemoFailure, OSError, KeyError, ValueError) as exc:
        sys.exit(f"Demo failed: {exc}")
    print("CashCraft demo passed.")
