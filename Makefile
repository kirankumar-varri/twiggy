GO ?= go
GOLANGCI_LINT ?= golangci-lint
GOVULNCHECK ?= govulncheck
GITLEAKS ?= gitleaks
GQLGEN ?= gqlgen
NODE ?= node

.PHONY: setup gen lint test vuln secrets contracts eval

setup:
	$(GO) mod download
	$(NODE) scripts/validate_contracts.mjs

contracts:
	$(NODE) scripts/validate_contracts.mjs

gen:
	$(GQLGEN) generate

lint:
	@gofmt -l . | tee /tmp/gofmt.out; test ! -s /tmp/gofmt.out
	$(GO) vet ./...
	$(GOLANGCI_LINT) run ./...

test:
	$(GO) test -race -count=1 ./...

vuln:
	$(GOVULNCHECK) ./...

secrets:
	$(GITLEAKS) dir --no-banner --redact .

eval:
	$(GO) run ./cmd/evalrun --cases evals/cases/intents_eval.json --adversarial evals/corpus/adversarial.json
