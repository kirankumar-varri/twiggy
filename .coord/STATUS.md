# Local Coordination Status (git-ignored)

Updated: 2026-12-21T21:47+05:30.

## Milestone 3 — COMMITTED on `develop` (`7902e6c`), NO PUSH

| Commit | Scope | Summary |
| --- | --- | --- |
| `2f46a7b` | Deps & Contracts | Pinned `pgx/v5 v5.13.0`, `modelcontextprotocol/go-sdk v1.9.1`, `gqlgen v0.17.98`, `golang.org/x/crypto v0.62.0`; `AUD-001` (`additionalProperties: false`), `AUD-004` bounds/enums, `AUD-006` `.env.example` |
| `f71acea` | DB, Auth & GraphQL | `platform.OpenDB` + `RunMigrations` + `MapPGError`, `argon2id` PHC hasher, `pgx/v5` repos (`auth`, `approval`, `commerce`), atomic `Consume`, `cmd/seed -dsn` (verified idempotent ×2 on Postgres 16), `gqlgen` generated + thin resolvers, real Postgres integration & 50× concurrency tests |
| `3a31523` | Official MCP SDK | Migrated `/mcp` to `github.com/modelcontextprotocol/go-sdk v1.9.1` (`Stateless: true`, `JSONResponse: true`, `NewInMemoryTransports()`), strict unknown-field rejection (`AUD-001`), SDK client demo (20 steps), `ADR 0004` |
| `e8ba20c` | Genie Runtime & Eval CLI | Hardened `GeminiProvider` REST + SSE + cancel propagation + `ValidateToolArgs` (`AUD-001`/`AUD-007`), `sync.WaitGroup` SSE cleanup, wired `cmd/evalrun` to live `evals/harness` |
| `d3e10e5` | Server Integration | Mounted gqlgen `/graphql`, enforced `order:place` scope on `runtimeApprovalAdapter` (`AUD-011`), deferred `inMemClient.Close()`, updated MCP SDK `Accept` header in integration test |
| `4ca5734` | Mobile | Removed silent prod mock fallback, fixed `session_id` mismatch (`AUD-014`), ESLint 9 config, SWR cache metadata, installed `expo-asset` + `query-string`, Android Hermes export **PASS** (`2.78 MB`) |
| `7902e6c` | Security, CI & Audit | Hardened `.github/workflows/ci.yml` (`AUD-002`/`AUD-003`), added `TestSEC_15_ContractsDisallowUnknownInputFields`, `TestSEC_16_EnvExampleHygiene`, `source_audit_security_test.go`, fixed `AUD-011`/`012`/`014`/`021`, updated `docs/AUDIT.md` |

## Remaining Before Deployment
1. Add `DATABASE_URL` (Neon) and `GEMINI_API_KEY` to `.env`, then run `cmd/seed -dsn` + `cmd/evalrun -url ... -mode all -out evals/results.json`.
2. Switch `cmd/twiggyd/main.go` to boot with `PostgresStore` + `auth.NewPostgresStore` + `approval.NewPostgresService` automatically when `DATABASE_URL` is non-empty (currently `MemoryStore` in `twiggyd`, while Postgres repos are verified directly via `cmd/seed` + integration tests).
3. Address remaining Medium/Low audit items (`AUD-005`, `AUD-013`, `AUD-015`–`AUD-019`) + pin GitHub Action SHAs (`AUD-002`).
4. Run `go test -race ./...` on Linux CI (Windows `C:\MinGW\bin\gcc.exe` fails CGO DLL relocation).
5. Install `@typescript-eslint/parser` + `eslint-config-expo` for `.ts`/`.tsx` linting and add Jest component tests (`npm test`).
6. Confirm GitHub repo creation timestamp vs unlock & push policy before pushing any commits.
