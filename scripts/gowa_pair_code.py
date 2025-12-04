#!/usr/bin/env python3
import argparse
import json
import os
import sys
import urllib.parse
import urllib.request


def request_pair_code(base_url: str, phone: str, timeout: int = 15) -> str:
    parsed = urllib.parse.urlparse(base_url)
    if not parsed.scheme:
        base_url = "http://" + base_url
    endpoint = urllib.parse.urljoin(base_url, "/app/login-with-code")
    query = urllib.parse.urlencode({"phone": phone})
    url = f"{endpoint}?{query}"

    req = urllib.request.Request(url, method="GET")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        if resp.status != 200:
            raise RuntimeError(f"GoWA returned HTTP {resp.status}")
        data = json.loads(resp.read().decode("utf-8"))
    pair_code = data.get("results", {}).get("pair_code")
    if not pair_code:
        msg = data.get("message", "unknown error")
        raise RuntimeError(f"Pair code missing: {msg}")
    return pair_code


def main():
    parser = argparse.ArgumentParser(
        description="Request GoWA pairing code for a phone number."
    )
    parser.add_argument(
        "--phone",
        required=True,
        help="Phone number without '+' (e.g., 628912345678).",
    )
    parser.add_argument(
        "--base-url",
        default=os.getenv("WHATSAPP_BOT_BASE_URL", "http://localhost:3003"),
        help="GoWA REST base URL (default from WHATSAPP_BOT_BASE_URL or http://localhost:3003).",
    )
    args = parser.parse_args()

    try:
        code = request_pair_code(args.base_url, args.phone)
        print(code)
    except Exception as exc:  # noqa: BLE001
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
