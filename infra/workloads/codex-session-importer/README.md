# Codex Session Importer

Portable converter that brings OpenAI Codex rollout sessions into opencode
as importable session exports, preserving messages, reasoning, and tool
calls/outputs.

Codex stores sessions as JSONL files under `~/.codex/sessions/YYYY/MM/DD/`.
This workload converts one of those files into the JSON shape `opencode
import` expects.

## Requirements

- Python 3
- `opencode` CLI (for the final import step)
- `sqlite3` (only needed to look up the project id)

## Usage

1. Convert a Codex rollout session to opencode import JSON:

   ```sh
   python3 infra/workloads/codex-session-importer/convert_codex.py \
     ~/.codex/sessions/2026/08/01/rollout-2026-08-01T14-08-01-019fbd70-4b52-72d0-bf5e-34763d2f2a5b.jsonl \
     --project e845c7dadffb04b423da435cbaddb532413d0fd9 \
     --directory "$PWD" \
     > /tmp/session.json
   ```

2. Import it into opencode:

   ```sh
   opencode import /tmp/session.json
   ```

The converter writes to stdout; pipe it to a file then run `opencode import`
on that file.

### Finding your project id

```sh
sqlite3 ~/.local/share/opencode/opencode.db \
  "select id, worktree from project;"
```

Use the `id` matching this repository, or run the converter from the repo
root and use the `--directory "$PWD"` flag.

### Options

| Flag | Description |
| ---- | ----------- |
| `--project` | opencode project id (required) |
| `--directory` | repo directory the session ran in (required) |
| `--title` | override the session title (defaults to first user message or a known title map) |
| `--version` | opencode version string (default `1.18.13`) |

### Known sessions

Add stable titles for frequently imported session ids in the `TITLES` map at
the top of `convert_codex.py`.

## Notes

- Importing is idempotent: re-importing the same session id is a no-op.
- The converter never writes back to the Codex session files; it only reads
  them.
