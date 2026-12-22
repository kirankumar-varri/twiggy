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
- **DB-touching `/healthz`:** When `DATABASE_URL` is configured, `/healthz` performs a bounded (`2s`) `pool.Ping` check, returning `200 {"status":"ok","db":"ok"}` or `503 {"status":"degraded","db":"error"}` without leaking raw DB errors (in no-DB local runs it returns `200 {"status":"ok","db":"memory"}`). All `cmd/twiggyd` request handlers (`/mcp`, `/graphql`, `/agent/stream`, `/api/eval/token`, `/api/auth/google`, `/api/me`) use `PostgresStore` when `DATABASE_URL` is set.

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
  - Avg ~3 model calls/case ≈ ~310 API calls (~3k input tokens + ~400 output tokens/call)
  - Total ≈ **~930k input tokens, ~124k output tokens**
  - Paid tier rate (`$0.30/1M` input, `$2.50/1M` output): **`$0.28 + $0.31 ≈ $0.59` total** (Free Tier: `$0.00`, subject to dynamic RPM/RPD caps in AI Studio & `429` exponential backoff).

## 5. Click-by-Click Render Free Setup

1. Push the clean `develop` (or `main` once approved) to your new public GitHub repository.
2. In the [Render Dashboard](https://dashboard.render.com/), click **New → Blueprint** (or **New → Web Service** and connect the repository).
   - If using **Blueprint**: Render reads `render.yaml` automatically (`plan: free`, `runtime: docker`, `healthCheckPath: /healthz`, `EVAL_ENABLED=true`, `GEMINI_MODEL=gemini-3.5-flash-lite`).
   - If creating **Web Service** manually: select **Docker**, **Free** instance, region **Virginia (US East)** *(co-located with Neon `aws-us-east-1` for `<5ms` DB RTT!)*, health check path `/healthz`.
3. Fill in the 4 secret env vars (`sync: false`):
   - `DATABASE_URL` → Neon `twiggy-genie` **pooled** URL (`-pooler`, `?sslmode=require`).
   - `GEMINI_API_KEY` → your Gemini API key.
   - `ALLOWED_ORIGINS` → exact app/web origin(s), comma-separated (never `*`).
   - `ALLOWED_HOSTS` → `<your-service>.onrender.com,localhost,127.0.0.1`.
4. Before sending traffic (one-time per migration), apply migrations & seed on `twiggy-genie` using **`DATABASE_URL_DIRECT`**:
   ```powershell
   go run ./cmd/seed -dsn "$env:DATABASE_URL_DIRECT" -migrations db/migrations -data data/twiggy_genie_v1
   ```
5. Click **Create Web Service** and wait for `/healthz` to report `{"status":"ok","db":"ok"}`.
6. Run the post-deploy smoke script against the live URL:
   ```bash
   BASE_URL="https://<your-service>.onrender.com" bash scripts/smoke_live.sh
   ```
7. Enable the 4-minute `/healthz` uptime ping during demo/evaluation windows; pause afterward to save Neon CU-hours.

## 6. Build Installable Android APK Against Live Render URL (EAS Cloud Build)

No LAN IP, no cleartext HTTP, no local Android SDK required (free tier: 15 Android builds/month, 45-min cap, low-priority queue):

```powershell
cd mobile

# 1. Log in to your Expo account (interactive)
npx eas login

# 2. Point the preview APK strictly at your HTTPS Render backend (never a LAN IP)
$env:EXPO_PUBLIC_API_URL = "https://<your-service>.onrender.com"
$env:EXPO_PUBLIC_MCP_URL = "https://<your-service>.onrender.com/mcp"
$env:EXPO_PUBLIC_USE_MOCK = "false"

# 3. Build the installable preview APK
npx eas build --platform android --profile preview
```

Alternatively, store `EXPO_PUBLIC_API_URL` and `EXPO_PUBLIC_MCP_URL` as EAS environment variables (`npx eas env:create --name EXPO_PUBLIC_API_URL --value https://<your-service>.onrender.com --environment preview`) so they never sit in git. Verify the downloaded `.apk` checksum with `Get-FileHash <app.apk> -Algorithm SHA256` before installing via `adb install <app.apk>` or direct phone download.
