# Fresh Public Repository Push Checklist

Use this checklist when creating a brand-new public GitHub repository (do **not** push to the old `origin` repository).

## 1. Pre-Push Verification (Already Checked on Local `main`)
- [ ] On branch `main`, working tree clean (`git status -s` empty).
- [ ] Single git identity across all local branches:
  ```powershell
  git log --branches --format='%an|%ae|%cn|%ce' | sort -u
  ```
  Expected: `kirankumar-varri|kiranvarri96@gmail.com|kirankumar-varri|kiranvarri96@gmail.com`
- [ ] Zero leaks in commit history:
  ```powershell
  gitleaks git --no-banner --redact
  ```
- [ ] Trace audit clean (zero unexpected hits):
  ```powershell
  git log --branches --format='%s%n%b' | Select-String -Pattern "agent ?[0-9]|orchestrat|claude|codex|openai|co-authored|generated|signed-off"
  git grep -niE "agent ?[0-9]|orchestrator|co-authored|ai-generated|signed-off-by"
  ```
- [ ] No LAN IP or local secrets tracked:
  ```powershell
  git grep -n "192\.168\.43\.233"
  git ls-files .env mobile/.env.local
  ```
  Expected: empty output for both.
- [ ] Verification suites green on `main`:
  - `node scripts/validate_contracts.mjs`
  - `go vet ./...`
  - `go test -count=1 ./internal/... ./graph/... ./cmd/... ./evals/... ./tests/...`
  - `npm --prefix mobile run typecheck`
  - `npm --prefix mobile run test:unit`

## 2. Create the Fresh Public GitHub Repository
1. On GitHub, create a **new empty public repository** (no README, no `.gitignore`, no license).
2. Confirm its URL (e.g. `https://github.com/kirankumar-varri/<new-repo>.git`).

## 3. Switch Remote Safely (Only After Confirming New Repo URL)
```powershell
# Inspect current remotes
git remote -v

# Remove the old remote ONLY after confirming the new repo URL
git remote remove origin

# Add the fresh public repo as origin
git remote add origin https://github.com/kirankumar-varri/<new-repo>.git

# Push clean local main (and develop if desired)
git push -u origin main
```

## 4. Post-Push Verification
- [ ] Confirm GitHub Actions CI passes on the new repository (`.github/workflows/ci.yml`).
- [ ] Confirm `git log` on GitHub shows only the neutral rebuilt history and single author identity.
- [ ] Confirm `.env`, `mobile/.env.local`, `.coord/`, `data/`, and keystores are **not** present on GitHub.
- [ ] Keep `D:\twiggy-backup-20261222.bundle` safely outside the repo as an archive.
