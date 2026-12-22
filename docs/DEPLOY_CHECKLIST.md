# Twiggy Genie — Deployment Checklist

- **Date:** 2026-12-22
- **Chosen Host:** **Render Free Web Service**

## 1. Why Render Free

| Criterion | Render Free | Fly.io (No Card) | Cloud Run | Koyeb |
| --- | --- | --- | --- | --- |
| Credit card required? | **No (\$0)** | No (\$1 credit) | Yes (billing required) | Yes (\$29 hold) |
| Idle sleep behaviour | Spins down after **15 min** idle (~30–60s cold start) | Hard-stops after **5 min runtime** even if busy | Scales to zero | Sleeps after 1 hr idle |
| Long HTTP / SSE support | **Up to 100 min** per response (send `: ping\n\n` every 15–30s) | Good, but blocked by 5-min no-card stop | Good (up to 60 min) | Sluggish (0.1 vCPU) |

- **Decision:** Use **Render Free** for zero-cost / no-card deployment; pair with a **keep-warm ping hitting `/healthz`** every **4 minutes** during demos and the hidden evaluation window so both Render and Neon stay warm (Render sleeps at 15 min; Neon Free suspends at 5 min).
- **SSE resilience:** `internal/agent/stream.go` already emits `: ping\n\n` keep-alives every 15s and cleans up goroutines on disconnect.
- **DB-touching `/healthz`:** When `DATABASE_URL` is configured, `/healthz` performs a bounded (`2s`) `pool.Ping` check, returning `200 {"status":"ok","db":"ok"}` or `503 {"status":"degraded","db":"error"}` without leaking raw DB errors (in no-DB local runs it returns `200 {"status":"ok","db":"memory"}`). All handlers (`/mcp`, `/graphql`, `/agent/stream`, `/api/eval/token`, `/api/me`) run on `PostgresStore` when `DATABASE_URL` is set and fail fast at startup if the pool cannot connect.

### Keep-Warm Plan (Demo & Eval Window)
1. Configure an external uptime ping (e.g., cron-job.org / UptimeRobot free tier) to send `GET https://<render-host>/healthz` every **4 minutes** (keeps both Render `<15 min` and Neon `<5 min` warm).
2. Pause the monitor outside evaluation/demo windows to conserve Neon Free CU-hours (100 CU-hrs/project/month).
3. Before the hidden test window, run one manual `curl -fsS https://<render-host>/healthz` and one `POST /api/eval/token` smoke check.

## 2. Database Branching & Environment Split (Neon)

- **App branch:** `twiggy-genie` (`br-winter-tooth-auyvpkkd`) — production/demo data only. **Never run destructive tests here.**
  - `DATABASE_URL` — **pooled (`-pooler`)** connection string, `?sslmode=require` (used by `twiggyd`).
  - `DATABASE_URL_DIRECT` — **direct (non-pooled)** connection string, `?sslmode=require` (used **only** by `cmd/seed` and migrations).
- **Test / Eval branch:** `twiggy-test` (`br-long-unit-auhe08s5`) — isolated branch for integration tests and eval runs.
  - `TEST_DATABASE_URL` — pooled URL for test suite.
  - `TEST_DATABASE_URL_DIRECT` — direct URL for test migrations/seed.
- Note: `org-winter-fog-42398534` is Vercel-managed, so isolated branches on project `patient-cell-64234263` are used instead of separate Neon projects.

## 3. Pre-Deploy & Deploy Checklist

- [ ] **Migrations & Seed (direct URL only):**
  ```powershell
  go run ./cmd/seed -dsn "$env:DATABASE_URL_DIRECT" -migrations db/migrations -data data/twiggy_genie_v1
  ```
  Verify counts: `120` restaurants, `8` flagged, `3000` dishes (`2843` verified, `157` unknown), `29` findings.
- [ ] **Required Host Env Vars (set in Render Dashboard — never commit):**
  - `PORT=8080`
  - `ENV=production`
  - `DATABASE_URL=<twiggy-genie pooled URL>`
  - `GEMINI_API_KEY=<project key>`
  - `GEMINI_MODEL=gemini-3.5-flash-lite` *(note: `gemini-2.5-flash` deprecated Dec 1, 2026)*
  - `EVAL_ENABLED=true` *(required for hidden test suite calling `POST /api/eval/token`)*
  - `EVAL_MAX_ACTIVE_USERS=100`
  - `EVAL_TOKEN_TTL_MIN=30`
  - `EVAL_RATE_LIMIT_PER_MIN=60`
  - `ALLOWED_ORIGINS=<exact mobile/web origins, comma-separated; never *>`
  - `ALLOWED_HOSTS=<render-host>,localhost,127.0.0.1`
  - `SIM_SPEED=1`
- [ ] **Verify endpoints on live HTTPS URL:**
  - `GET /healthz` → `200` (`"db":"ok"`)
  - `GET /readyz` → `200`
  - `POST /mcp` without token → `401` + `WWW-Authenticate: Bearer`
  - `POST /mcp` with `Origin: https://evil.example` → `403`
  - `POST /api/eval/token` → `200` (`twg_evl_...`, `<200ms` when warm)
  - Official MCP SDK demo / Inspector lists exactly 8 tools
- [ ] **Security reminders:**
  - Never send real PII/tokens/secrets to Gemini Free Tier (unpaid tier allows product improvement / human review per official Terms).
  - Run `gitleaks` and `govulncheck` clean before release.
  - Keep `main` clean and verify repo visibility/history before pushing.
- [ ] **Gemini Cost Estimate (55 eval + 48 adversarial = 103 cases, `gemini-3.5-flash-lite`):**
  - Measured 5-case pilot averages: `4.6` model calls/case, `15,040` input tokens/case, `150` output tokens/case, `$0.004887`/case (`0` 429s).
  - Full 103-case estimate: `~474` calls, `~1.55M` in / `~15.5k` out → **`~$0.50` paid tier** (Free Tier: `$0.00`, check active RPM/RPD in AI Studio).

## 4. Post-Deploy Verification Commands (Run Once URL Is Live)

```bash
export BASE_URL="https://<your-render-host>.onrender.com"

# 1. Health & readiness (DB ping + seeded restaurants)
curl -fsS "$BASE_URL/healthz" && echo
curl -fsS "$BASE_URL/readyz" && echo

# 2. Auth & Origin/Host boundary checks
curl -i -sS -X POST "$BASE_URL/mcp" | head -n 10                         # expect 401 + WWW-Authenticate: Bearer
curl -i -sS -X POST "$BASE_URL/mcp" -H "Origin: https://evil.example" | head -n 10  # expect 403

# 3. Eval token issuance (expect 200, <200ms warm)
TOK="$(curl -fsS -w '\n%{time_total}' -X POST "$BASE_URL/api/eval/token" \
  -H 'Content-Type: application/json' \
  -d '{"diet":"veg","allergens":["peanut"],"city":"Bengaluru","approval_mode":"preview_id_only"}' | tee /dev/stderr | head -n 1 | jq -r .token)"

# 4. Run bare 8-tool MCP smoke client
go run ./cmd/mcpclient-demo -url "$BASE_URL/mcp" -token "$TOK"
```
