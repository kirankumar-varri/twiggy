#!/usr/bin/env bash
# Post-deploy live smoke script for Twiggy Genie.
# Usage: BASE_URL=https://<your-render-host>.onrender.com bash scripts/smoke_live.sh
set -euo pipefail

BASE_URL="${BASE_URL:?Set BASE_URL (e.g. https://twiggy-genie.onrender.com)}"
BASE_URL="${BASE_URL%/}"

echo "=== 1. /healthz (DB ping) ==="
curl -fsS -w "\nHTTP=%{http_code} TIME=%{time_total}s\n" "$BASE_URL/healthz"

echo "=== 2. /readyz (seeded catalog check) ==="
curl -fsS -w "\nHTTP=%{http_code} TIME=%{time_total}s\n" "$BASE_URL/readyz"

echo "=== 3. /mcp auth & origin guards ==="
code_unauth="$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$BASE_URL/mcp" -H 'Content-Type: application/json' -d '{}')"
echo "unauthenticated /mcp -> HTTP $code_unauth (expect 401)"
test "$code_unauth" -eq 401

code_evil="$(curl -sS -o /dev/null -w '%{http_code}' -X POST "$BASE_URL/mcp" -H 'Origin: https://evil.example' -H 'Content-Type: application/json' -d '{}')"
echo "evil Origin /mcp -> HTTP $code_evil (expect 403)"
test "$code_evil" -eq 403

echo "=== 4. POST /api/eval/token (token NOT printed) ==="
tok_json="$(curl -fsS -w '\n%{time_total}' -X POST "$BASE_URL/api/eval/token" \
  -H 'Content-Type: application/json' \
  -d '{"diet":"veg","allergens":["peanut"],"city":"Bengaluru","approval_mode":"preview_id_only"}')"
tok_time="$(echo "$tok_json" | tail -n 1)"
tok_body="$(echo "$tok_json" | head -n 1)"
echo "eval token issued in ${tok_time}s"
TOK="$(printf '%s' "$tok_body" | node -e 'const d = JSON.parse(require("fs").readFileSync(0,"utf8")); console.log(d.token || "");')"
test -n "$TOK"

echo "=== 5. MCP initialize + tools/list (expect 8 tools) ==="
curl -fsS -X POST "$BASE_URL/mcp" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H "Authorization: Bearer $TOK" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke","version":"1.0"}}}'
echo
tools_raw="$(curl -fsS -X POST "$BASE_URL/mcp" \
  -H 'Content-Type: application/json' \
  -H 'Accept: application/json, text/event-stream' \
  -H "Authorization: Bearer $TOK" \
  -d '{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}')"
printf '%s' "$tools_raw" | node -e '
const j = JSON.parse(require("fs").readFileSync(0,"utf8"));
const names = (j.result?.tools || []).map(t => t.name).sort();
console.log("tools_count=" + names.length, names.join(", "));
if (names.length !== 8) process.exit(1);
'

echo "=== 6. Full order & trap suite via cmd/mcpclient-demo ==="
TWIGGY_MCP_TOKEN="$TOK" go run ./cmd/mcpclient-demo -url "$BASE_URL/mcp"

echo "=== SMOKE PASS ==="
