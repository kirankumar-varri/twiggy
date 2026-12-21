# Infrastructure Verification Notes (Spike S4)

- **Date:** 2026-12-21
- **Status:** Draft — column mapping against `SPEC.md` section D is **pending `docs/SPEC.md`**.
- **Rule:** Only official docs cited below; live quotas not directly verified in account dashboards are marked **`unverified`**.

## 1. Database — Neon PostgreSQL (Free Plan)

| Property | Value | Source / Verification |
| --- | --- | --- |
| Monthly price | \$0 (no credit card required) | Neon Pricing docs (retrieved 2026-12-21) |
| Projects per account | Up to 100 | Neon Pricing docs |
| Compute allowance | 100 CU-hours / project / month (`1 CU = 1 vCPU + 4 GB RAM`) | Neon Pricing docs |
| Max autoscaling (Free) | Up to 2 CU (~8 GB RAM) | Neon Pricing docs |
| Storage allowance | 1 GB / project (continuous cap) | Neon Pricing docs |
| Network egress | 5 GB / project | Neon Pricing docs |
| Scale-to-zero / sleep | Suspends after **5 minutes** of inactivity; fixed on Free plan (cannot disable). Wake latency: a few hundred ms | Neon Scale-to-Zero docs |
| Paid overage reference | Launch: \$0.106/CU-hr, \$0.35/GB-month storage; Scale: \$0.222/CU-hr (no base monthly minimum) | Neon Pricing docs |
| Region latency / exact free connection limits | **unverified** — check Neon Console for chosen region and pooler limit | N/A |

- **Official links:** `https://neon.com/pricing`, `https://neon.com/docs/introduction/scale-to-zero`

## 2. Backend Hosting Comparison (Free Tier, Sleep & SSE)

| Host | Free Tier / Allowance | Sleep / Auto-stop Behaviour | SSE / Streaming Support | Notes |
| --- | --- | --- | --- | --- |
| **Render** | Free Web Service | Spins down after **15 min** inactivity (inbound HTTP requests & WS messages count as activity). Cold start ~**1 min** | HTTP responses can stay open up to **100 min**; send SSE keep-alive comment (`: ping\n\n`) every 15–30s to avoid proxy idle disconnects | Ephemeral filesystem wiped on spin-down/restart. Exact free bandwidth/hours cap: **unverified** |
| **Fly.io** | No-card: \$1 credit; with card: \$5/mo allowance (up to 3 shared-cpu-1x machines; exact eligibility terms may vary — **unverified**) | No-card free plan **hard-stops after 5 min runtime** even if busy. Standard `auto_stop_machines = "stop"` stops idle machines (`SIGTERM` + grace period); can disable via `auto_stop_machines = "off"`, `min_machines_running = 1` (~$2.19/mo for 256MB shared-cpu-1x) | Proxies HTTP/SSE; send periodic heartbeats (`: ping\n\n`) every 15–30s and handle `SIGTERM` cleanly | Avoid no-card plan for demo/eval reliability |
| **Google Cloud Run** | Monthly free tier (vCPU-s, GiB-s, requests — exact current numbers: **unverified**) | Scales to zero when idle; active streaming connections count as **active billable compute time** | Native HTTP streaming / SSE supported; **default timeout 5 min (300s)**, configurable up to **60 min (3,600s)** (`--timeout`) | Clients must handle reconnect on timeout |
| **Railway** | **unverified** — not checked in official docs yet | **unverified** | **unverified** | Verify only if chosen over Render / Fly / Cloud Run |

- **Official links:**
  - Render: `https://render.com/docs/free`, `https://render.com/docs/web-services`, `https://render.com/docs/sse-vs-websockets`
  - Fly.io: `https://fly.io/docs/reference/configuration/`, `https://fly.io/docs/about/pricing/`
  - Google Cloud Run: `https://cloud.google.com/run/docs/configuring/request-timeout`, `https://cloud.google.com/run/pricing`

### Operational Implication for Hidden Eval Suite
- If hosted on Render Free, cold starts of ~1 min can time out hidden test calls to `/api/eval/token` or `/mcp`. Either keep warm before eval window or deploy on an always-on instance (e.g., Fly.io `min_machines_running = 1` or Cloud Run).
- Always emit SSE keep-alive comments (`: ping\n\n`) every 15–30s on streaming chat and `/mcp` Streamable HTTP endpoints.

## 3. Gemini API (Free Tier Limits & Data Terms)

| Property | Official Policy / Status | Source |
| --- | --- | --- |
| Rate limit structure | Enforced **per project** (not per API key) across **RPM**, **TPM**, and **RPD**; varies by model. Exceeding returns `429 RESOURCE_EXHAUSTED` | Google AI for Developers (`ai.google.dev`) Rate Limits docs |
| Exact free-tier RPM/TPM/RPD numbers per model | **unverified** — numbers change frequently per model and are authoritative only inside Google AI Studio / live rate-limits page | Check AI Studio before running M6 evals |
| Paid tier upgrade | Link Google Cloud billing account → billed per 1M input/output tokens (Tier 1+) | Gemini API Pricing docs |
| **Data Terms — Free Tier ("Unpaid Services")** | Prompts, responses, and related data **may be used by Google to improve its products and services** (including model training & human review). **Do NOT send real PII, secrets, or tokens.** | Gemini API Additional Terms of Service |
| **Data Terms — Paid Tier ("Paid Services")** | Linking an active billing account moves the project to Paid Services terms where Google states content is **not** used to improve products | Gemini API Additional Terms of Service |

- **Official links:** `https://ai.google.dev/gemini-api/docs/rate-limits`, `https://ai.google.dev/gemini-api/docs/pricing`, `https://ai.google.dev/gemini-api/terms`
