#!/usr/bin/env python3
"""Convert a Codex rollout session (.jsonl) into an opencode import JSON.

Usage:
  python3 convert_codex.py <codex-session.jsonl> [--project <project-id>]
      [--directory <cwd>] [--title <title>] [--version <opencode-version>]

The output JSON is written to stdout and can be piped into:

  opencode import <file>

Codex rollout files live at ~/.codex/sessions/YYYY/MM/DD/rollout-*.jsonl.
"""
import argparse
import datetime
import json
import sys
import time
import urllib.parse

DEFAULT_VERSION = "1.18.13"
MODEL_ID = "codex-import"

# Optional: map known session IDs to human titles. Unknown sessions fall back
# to the first user message or "<Codex session <id>>".
TITLES = {
    "019fa593-da45-7390-ad3f-9fa1cec474e0": "Build mobile link capabilities",
    "019fa5cc-d3a8-7982-89b9-7507c4c784a1": "Assess standalone backend status",
    "019faafc-f67f-7da0-b4da-7a92fbfe4f9f": "Assess current OCI capabilities",
    "019fa8e9-ae9e-79e0-b6b9-948cbeecd272": "Migrate desktop app to Tauri",
    "019fbe82-ade3-7b72-8649-1af63c8767bb": "Explore iOS BrowserKit features",
    "019fbd70-4b52-72d0-bf5e-34763d2f2a5b": "Continue display-runtime work",
}

def ts_to_ms(iso):
    if not iso:
        return int(time.time() * 1000)
    try:
        s = iso.split(".")[0]
        if s.endswith("Z"):
            s = s[:-1]
        dt = datetime.datetime.strptime(s, "%Y-%m-%dT%H:%M:%S")
        return int(dt.timestamp() * 1000)
    except Exception:
        return int(time.time() * 1000)

def conv_id(prefix, sid):
    return f"{prefix}_{urllib.parse.quote(sid, safe='')}"

def conv_sid(sid):
    return conv_id("ses", sid)

def text_from_content(content):
    if isinstance(content, str):
        return content.strip()
    texts = []
    for c in content or []:
        if isinstance(c, dict) and c.get("type") in ("input_text", "output_text", "text"):
            texts.append(c.get("text", ""))
    return "\n".join(texts).strip()

def first_user_message(path):
    for line in open(path):
        try:
            rec = json.loads(line)
        except Exception:
            continue
        pay = rec.get("payload", {})
        if rec.get("type") == "response_item" and pay.get("type") == "message" and pay.get("role") == "user":
            for c in pay.get("content", []):
                if isinstance(c, dict) and c.get("type") in ("input_text", "text"):
                    txt = c.get("text", "").strip()
                    if txt:
                        return txt[:80]
    return ""

def convert(path, project, directory, version, title_override=None):
    sid = None
    created = int(time.time() * 1000)
    messages = []
    for line in open(path):
        try:
            rec = json.loads(line)
        except Exception:
            continue
        t = rec.get("type")
        pay = rec.get("payload", {})
        if t == "session_meta":
            sid = pay.get("session_id") or pay.get("id")
            if pay.get("timestamp"):
                created = ts_to_ms(pay["timestamp"])
            continue
        if t != "response_item":
            continue
        rtype = pay.get("type")
        mid = pay.get("id")
        if rtype == "message":
            role = pay.get("role")
            if role not in ("user", "assistant"):
                continue
            mtime = ts_to_ms(pay.get("timestamp", "")) if pay.get("timestamp") else created
            parts = []
            part_idx = 0
            for c in pay.get("content", []):
                ct = c.get("type")
                if ct in ("input_text", "output_text", "text"):
                    txt = c.get("text", "").strip()
                    if txt:
                        part_idx += 1
                        parts.append({
                            "type": "text",
                            "text": txt,
                            "id": f"{conv_id('prt', mid)}_{part_idx}",
                            "sessionID": conv_sid(sid),
                            "messageID": conv_id("msg", mid),
                        })
            if not parts:
                continue
            mmsg_id = conv_id("msg", mid)
            if role == "user":
                info = {
                    "role": "user",
                    "time": {"created": mtime},
                    "agent": "build",
                    "model": {"providerID": "opencode", "modelID": MODEL_ID, "variant": "high"},
                    "summary": {"diffs": []},
                    "id": mmsg_id,
                    "sessionID": conv_sid(sid),
                }
            else:
                info = {
                    "parentID": mmsg_id,
                    "role": "assistant",
                    "mode": "build",
                    "agent": "build",
                    "variant": "high",
                    "path": {"cwd": directory, "root": directory},
                    "cost": 0,
                    "tokens": {"total": 0, "input": 0, "output": 0, "reasoning": 0,
                               "cache": {"write": 0, "read": 0}},
                    "modelID": MODEL_ID,
                    "providerID": "opencode",
                    "time": {"created": mtime, "completed": mtime},
                    "finish": "end_turn",
                    "id": mmsg_id,
                    "sessionID": conv_sid(sid),
                }
            messages.append({"info": info, "parts": parts})
        elif rtype == "custom_tool_call":
            call_id = pay.get("call_id") or pay.get("id")
            name = pay.get("name", "exec")
            inp = pay.get("input", "")
            ctime = ts_to_ms(pay.get("timestamp", "")) if pay.get("timestamp") else created
            state = {
                "status": "completed",
                "input": {"command": inp if isinstance(inp, str) else json.dumps(inp)},
                "title": "",
                "time": {"start": ctime, "end": ctime},
            }
            if messages:
                last = messages[-1]
                if last["info"].get("role") == "assistant":
                    last["parts"].append({
                        "type": "tool",
                        "tool": "bash" if name == "exec" else name,
                        "callID": conv_id("call", call_id),
                        "state": state,
                        "id": conv_id("prt", pay.get("id")),
                        "sessionID": conv_sid(sid),
                        "messageID": last["info"]["id"],
                    })
        elif rtype == "custom_tool_call_output":
            call_id = pay.get("call_id") or pay.get("id")
            out = text_from_content(pay.get("output"))
            for m in reversed(messages):
                for p in m["parts"]:
                    if p.get("type") == "tool" and p.get("callID") == conv_id("call", call_id):
                        p["state"]["output"] = out
                        p["state"]["metadata"] = {"output": out}
                        break
                else:
                    continue
                break
        elif rtype == "reasoning":
            if messages and messages[-1]["info"].get("role") == "assistant":
                summary = pay.get("summary") or []
                rtext = " ".join(s.get("text", "") for s in summary if isinstance(s, dict) and s.get("text"))
                if rtext.strip():
                    messages[-1]["parts"].append({
                        "type": "reasoning",
                        "text": rtext,
                        "time": {"start": mtime, "end": mtime},
                        "id": conv_id("prt", mid),
                        "sessionID": conv_sid(sid),
                        "messageID": messages[-1]["info"]["id"],
                    })

    if not messages:
        return None
    if title_override:
        title = title_override
    else:
        title = TITLES.get(sid, first_user_message(path) or f"Codex session {sid}")
    info = {
        "id": conv_sid(sid),
        "slug": "imported-codex",
        "projectID": project,
        "directory": directory,
        "path": "",
        "title": title,
        "agent": "build",
        "model": {"id": MODEL_ID, "providerID": "opencode", "variant": "high"},
        "version": version,
        "summary": {"additions": 0, "deletions": 0, "files": 0},
        "cost": 0,
        "tokens": {"input": 0, "output": 0, "reasoning": 0, "cache": {"read": 0, "write": 0}},
        "time": {"created": created, "updated": created},
    }
    return {"info": info, "messages": messages}

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("session", help="path to a Codex rollout .jsonl file")
    parser.add_argument("--project", help="opencode project id (required)", required=True)
    parser.add_argument("--directory", help="repo directory the session ran in", required=True)
    parser.add_argument("--title", help="override session title")
    parser.add_argument("--version", default=DEFAULT_VERSION, help="opencode version string")
    args = parser.parse_args()

    out = convert(args.session, args.project, args.directory, args.version, args.title)
    if out is None:
        sys.stderr.write("no messages found in session\n")
        sys.exit(1)
    print(json.dumps(out))

if __name__ == "__main__":
    main()
