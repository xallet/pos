#!/usr/bin/env python3
import argparse
import json
import os
import sys
import base64
import urllib.parse
import urllib.request


def request_pair_code(
    base_url: str, phone: str, username: str | None = None, password: str | None = None, timeout: int = 15
) -> str:
    parsed = urllib.parse.urlparse(base_url)
    if not parsed.scheme:
        base_url = "http://" + base_url
    endpoint = urllib.parse.urljoin(base_url, "/app/login-with-code")
    query = urllib.parse.urlencode({"phone": phone})
    url = f"{endpoint}?{query}"

    req = urllib.request.Request(url, method="GET")
    if username and password:
        token = base64.b64encode(f"{username}:{password}".encode("utf-8")).decode("utf-8")
        req.add_header("Authorization", f"Basic {token}")
    with urllib.request.urlopen(req, timeout=timeout) as resp:
        if resp.status != 200:
            raise RuntimeError(f"WhatsApp adapter returned HTTP {resp.status}")
        data = json.loads(resp.read().decode("utf-8"))
    pair_code = data.get("results", {}).get("pair_code")
    if not pair_code:
        msg = data.get("message", "unknown error")
        raise RuntimeError(f"Pair code missing: {msg}")
    return pair_code


def main():
    parser = argparse.ArgumentParser(
        description="Link a WhatsApp account through the Xallet WhatsApp adapter."
    )
    parser.add_argument(
        "--phone",
        required=True,
        help="Phone number without '+' (e.g., 628912345678).",
    )
    parser.add_argument(
        "--base-url",
        default=os.getenv("WHATSAPP_HEADLESS_URL", "http://localhost:3003"),
        help="WhatsApp headless REST URL (default from WHATSAPP_HEADLESS_URL or http://localhost:3003).",
    )
    parser.add_argument(
        "--username",
        default=os.getenv("WHATSAPP_HEADLESS_USER", "admin"),
        help="Basic auth username (default env WHATSAPP_HEADLESS_USER or 'admin').",
    )
    parser.add_argument(
        "--password",
        default=os.getenv("WHATSAPP_HEADLESS_PASSWORD", "admin"),
        help="Basic auth password (default env WHATSAPP_HEADLESS_PASSWORD or 'admin').",
    )
    args = parser.parse_args()

    try:
        code = request_pair_code(args.base_url, args.phone, args.username, args.password)
        print(code)
    except Exception as exc:  # noqa: BLE001
        print(f"error: {exc}", file=sys.stderr)
        sys.exit(1)


if __name__ == "__main__":
    main()
