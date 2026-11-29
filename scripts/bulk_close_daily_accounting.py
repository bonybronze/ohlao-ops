#!/usr/bin/env python3
import argparse
import concurrent.futures
import json
import urllib.error
import urllib.parse
import urllib.request


def request_json(url, method="GET", payload=None, timeout=120):
    body = None
    headers = {"Accept": "application/json"}
    if payload is not None:
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        headers["Content-Type"] = "application/json"
    request = urllib.request.Request(url, data=body, headers=headers, method=method)
    try:
        with urllib.request.urlopen(request, timeout=timeout) as response:
            result = json.load(response)
    except urllib.error.HTTPError as error:
        detail = error.read().decode("utf-8", errors="replace")
        raise RuntimeError(f"HTTP {error.code}: {detail}") from error
    return result.get("data", result)


def is_trusted_newapi_cost(item):
    source = str(item.get("cost_source") or "").lower()
    return (
        item.get("channel_type") == "newapi"
        and not item.get("collection_error")
        and not item.get("cost_coverage_incomplete")
        and "unmatched" not in source
        and ("channel_snapshot" in source or source == "upstream_usage_stats")
    )


def collect_day(base_url, business_date):
    query = urllib.parse.urlencode({"range": "custom", "start": business_date, "end": business_date})
    monitor = request_json(f"{base_url}/ohlao/rate-monitor?{query}")
    if monitor.get("source", {}).get("connected") is False:
        raise RuntimeError(monitor.get("source", {}).get("error") or "rate monitor source disconnected")
    external = request_json(f"{base_url}/ohlao/business-external-costs?{query}")
    details = []
    for item in monitor.get("business_channels") or []:
        revenue = float(item.get("billed_cost") or 0)
        administrator_cost = float(item.get("internal_billed_cost") or 0)
        channel_cost = float(item.get("actual_cost") or 0)
        coverage_complete = (
            item.get("profit_comparable") is not False
            and not item.get("cost_coverage_incomplete")
            and not item.get("cost_disputed")
        )
        if is_trusted_newapi_cost(item):
            coverage_complete = True
        details.append(
            {
                "channel_id": int(item.get("channel_id") or 0),
                "channel_name": str(item.get("channel_name") or ""),
                "channel_type": str(item.get("channel_type") or ""),
                "customer_revenue": revenue,
                "administrator_cost": administrator_cost,
                "channel_cost": channel_cost,
                "channel_margin": revenue + administrator_cost - channel_cost,
                "requests": int(item.get("requests") or 0),
                "cost_source": str(item.get("cost_source") or ""),
                "cost_coverage_complete": coverage_complete,
            }
        )
    billing = monitor.get("billing") or {}
    channel_cost = sum(item["channel_cost"] for item in details)
    if not details:
        channel_cost = float(billing.get("total_upstream_cost") or 0)
    payload = {
        "business_date": business_date,
        "customer_revenue": float(billing.get("total_user_billed_cost") or 0),
        "channel_cost": channel_cost,
        "external_cost": float(external.get("total") or 0),
        "administrator_cost": float(billing.get("total_internal_billed_cost") or 0),
        "channel_details": details,
        "source_generated_at": monitor.get("generated_at"),
        "note": "批量结账：按 OPS 现有日账快照确认（2026-08-06）",
    }
    return business_date, payload


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--base-url", default="http://127.0.0.1:18089/api")
    parser.add_argument("--start", required=True)
    parser.add_argument("--end", required=True)
    parser.add_argument("--audit-file", required=True)
    parser.add_argument("--workers", type=int, default=2)
    args = parser.parse_args()

    query = urllib.parse.urlencode({"range": "custom", "start": args.start, "end": args.end})
    snapshot = request_json(f"{args.base_url}/ohlao/daily-accounting-closures?{query}")
    pending_dates = list(snapshot.get("pending_dates") or [])
    print(f"pending={len(pending_dates)} existing={len(snapshot.get('items') or [])}", flush=True)
    completed = 0
    with open(args.audit_file, "a", encoding="utf-8") as audit:
        with concurrent.futures.ThreadPoolExecutor(max_workers=max(1, args.workers)) as pool:
            futures = {pool.submit(collect_day, args.base_url, date): date for date in pending_dates}
            for future in concurrent.futures.as_completed(futures):
                date = futures[future]
                try:
                    business_date, payload = future.result()
                    result = request_json(
                        f"{args.base_url}/ohlao/daily-accounting-closures",
                        method="POST",
                        payload=payload,
                    )
                    audit.write(json.dumps({"status": "confirmed", "payload": payload, "result": result}, ensure_ascii=False) + "\n")
                    audit.flush()
                    completed += 1
                    print(f"confirmed {business_date} ({completed}/{len(pending_dates)})", flush=True)
                except Exception as error:
                    audit.write(json.dumps({"status": "failed", "business_date": date, "error": str(error)}, ensure_ascii=False) + "\n")
                    audit.flush()
                    print(f"failed {date}: {error}", flush=True)
    final_snapshot = request_json(f"{args.base_url}/ohlao/daily-accounting-closures?{query}")
    print(
        f"final confirmed={len(final_snapshot.get('items') or [])} pending={len(final_snapshot.get('pending_dates') or [])}",
        flush=True,
    )
    if final_snapshot.get("pending_dates"):
        raise SystemExit(1)


if __name__ == "__main__":
    main()
