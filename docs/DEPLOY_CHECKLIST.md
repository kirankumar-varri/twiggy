# Twiggy Genie — Deployment Checklist (Render Only)

- **Date:** 2026-12-22
- **Primary Target:** **Render Docker Web Service** (`region: virginia`, co-located with Neon `aws-us-east-1`)
- **Documented Fallback:** **Google Cloud Run** (US East region) — only if live testing shows Render buffers or cuts off a 45-second `/agent/stream` SSE turn.

## 1. Platform Decision (Verified Official Docs)

| Criterion | Render Free (`$0/mo`) | Render Starter (`$7/mo`) |
| --- | --- | --- |
| Workspace base fee | Hobby `$0/mo` | Hobby `$0/mo` |
| Credit card required? | **No** | **Yes** |
| Specs | 512 MB RAM, ~0.1 CPU | 512 MB RAM, 0.5 CPU |
| Idle sleep / spin-up | Spins down after **15 min** idle (~1 min cold start); 750 free hrs/mo | **Always-on** (zero spin-down) |
| HTTP / SSE streaming | Supported; `: ping\n\n` every 15s keeps responses alive *(verify 45s live turn post-deploy)* | Supported; `: ping\n\n` every 15s keeps responses alive |
| Region | `virginia` (US East, next to Neon `aws-us-east-1`) | `virginia` (US East, next to Neon `aws-us-east-1`) |

- **Official references:** `https://render.com/docs/free`, `https://render.com/pricing`, `https://render.com/docs/regions`, `https://render.com/docs/sse` (retrieved 2026-12-22).
- **Hidden-test safety recommendation:**
  - **Free tier** works with a **4-minute external `/healthz` keep-warm ping** (keeps both Render `<15 min` and Neon `<5 min` warm). Risk: if the pinger misses or Render restarts, the first hidden test sees a ~60s cold start.
  - **Starter (`$7/mo`)** eliminates spin-down risk completely for the grading/demo window (`0.5 CPU` also helps concurrent requests). Only enable Starter after explicit owner approval.
- **Note:** `render.yaml` stays on `plan: free` by default; no billable setting is enabled without owner approval.

## 2. Source Path for Render (Recommended: Git Repo)

| Path | Pros | Cons |
| --- | --- | --- |
| **A. Fresh Public Git Repo (Recommended)** | Free, zero registry tokens, matches `render.yaml` Blueprint directly, auto-deploys cleanly | Requires creating fresh public repo & clearing old remote first ([PUSH_CHECKLIST.md](./PUSH_CHECKLIST.md)) |
| **B. Pre-built Docker Image (GHCR / Docker Hub)** | Works before making repo public | Requires scoped registry token & manual image push on every update |

## 3. Database Branching & Environment Split (Neon)

- **App branch:** `twiggy-genie` (`br-winter-tooth-auyvpkkd`) — production/demo data only. **Never run destructive tests here.**
  - `DATABASE_URL` — **pooled (`-pooler`)** connection string, `?sslmode=require` (used by `twiggyd`).
  - `DATABASE_URL_DIRECT` — **direct (non-pooled)** connection string, `?sslmode=require` (used **only** for migrations and one-time seed).
- **Test / Eval branch:** `twiggy-test` (`br-long-unit-auhe08s5`) — isolated branch for tests and eval runs.

## 4. Click-by-Click Render Dashboard Setup

1. Push clean local `main` to your **fresh public GitHub repository** per [PUSH_CHECKLIST.md](./PUSH_CHECKLIST.md) (after confirming the new URL and clearing old remote).
2. In the [Render Dashboard](https://dashboard.render.com/), click **New → Blueprint** and select the new public repo (reads `render.yaml`: `runtime: docker`, `region: virginia`, `plan: free`, `healthCheckPath: /healthz`, `EVAL_ENABLED=true`, `GEMINI_MODEL=gemini-3.5-flash-lite`, `EVAL_RATE_LIMIT_PER_MIN=60`).
3. Set the secret/host env vars in the **Render Dashboard only** (never commit them):
   - `DATABASE_URL` → Neon `twiggy-genie` **pooled** URL (`-pooler`, `?sslmode=require`).
   - `DATABASE_URL_DIRECT` → Neon `twiggy-genie` **direct** URL (non-pooled, `?sslmode=require`).
   - `GEMINI_API_KEY` → your Gemini API key.
   - `ALLOWED_HOSTS` → `twiggy-genie-f6t4.onrender.com` (no LAN IP, no wildcard).
   - `ALLOWED_ORIGINS` → `https://twiggy-genie-f6t4.onrender.com` (no LAN IP, no wildcard).
   - *(Optional)* `GOOGLE_CLIENT_IDS` → comma-separated Google OAuth client IDs if enabling `POST /api/auth/google`.
4. Run migrations & idempotent seed **once** against `DATABASE_URL_DIRECT` (from your machine or a one-off Render job):
   ```powershell
   go run ./cmd/seed -dsn "$env:DATABASE_URL_DIRECT" -migrations db/migrations -data data/twiggy_genie_v1
   ```
   Verify counts: `120` restaurants, `8` flagged, `3000` dishes (`2843` verified, `157` unknown), `29` findings.
5. Wait for `/healthz` to return `200 {"status":"ok","db":"ok"}`.
6. **Keep-warm plan (if staying on Free):** configure a free external uptime ping (e.g., cron-job.org / UptimeRobot) hitting `GET https://twiggy-genie-f6t4.onrender.com/healthz` every **4 minutes** during demo and grading windows; pause it afterward to save Neon CU-hours.
7. **Post-deploy verification:**
   ```bash
   BASE_URL="https://twiggy-genie-f6t4.onrender.com" bash scripts/smoke_live.sh
   ```
   Also confirm `/agent/stream` streams tokens without buffering and completes a 45s turn cleanly; if Render buffers or cuts off SSE, switch to the **Cloud Run (US East)** fallback.

## 5. Compact Installable Android APK (EAS Cloud Build)

Profile settings (compact, non-debuggable, HTTPS-only, no LAN IP, no cleartext):
- Hermes JS engine on (Expo SDK 52 default)
- `enableProguardInReleaseBuilds: true` & `enableShrinkResourcesInReleaseBuilds: true` (`expo-build-properties`)
- `buildArchs: ["arm64-v8a"]`
- `usesCleartextTraffic: false`
- Keystores stay in EAS-managed storage (never committed).

Build **only after the Render URL is live**:
```powershell
cd mobile
npx eas login
$env:EXPO_PUBLIC_API_URL = "https://twiggy-genie-f6t4.onrender.com"
$env:EXPO_PUBLIC_MCP_URL = "https://twiggy-genie-f6t4.onrender.com/mcp"
$env:EXPO_PUBLIC_USE_MOCK = "false"
npx eas build --platform android --profile preview
```
Download the `.apk` into a git-ignored directory (e.g., `.coord/builds/`), record size + SHA-256 (`Get-FileHash <app.apk> -Algorithm SHA256`), and install via `adb install <app.apk>` or direct phone download (enable *Install unknown apps*).

## 6. Teardown List

- **Render service:** Dashboard → Service → **Settings** → **Delete Web Service**.
- **Registry image (only if Path B used):** delete the package/tag from GHCR or Docker Hub and revoke the scoped access token.
- **Keep-warm monitor:** delete or pause the 4-minute `/healthz` ping.
- **Secrets:** rotate `GEMINI_API_KEY` or Neon credentials if ever exposed.
