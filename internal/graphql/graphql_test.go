package graphql

import (
	"errors"
	"strings"
	"testing"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func TestSEC_15_SQLiAndGraphQLAbuse(t *testing.T) {
	cfg := DefaultGuardConfig()

	// Valid shallow query passes (with string literal containing braces ignored).
	qOK := `query { searchRestaurants(input: { query: "dosa } { ' OR 1=1 --", limit: 10 }) { id name rating } }`
	if _, err := ValidateQuery(qOK, cfg); err != nil {
		t.Fatalf("expected valid query to pass, got %v", err)
	}

	// Depth 9 exceeds max depth 8.
	qDeep := `query { a { b { c { d { e { f { g { h { i } } } } } } } } }`
	if _, err := ValidateQuery(qDeep, cfg); err == nil {
		t.Fatal("expected depth 9 query to be rejected")
	}

	// Complexity overflow.
	var fields []string
	for i := 0; i < 60; i++ {
		fields = append(fields, "f")
	}
	qComplex := "query { a { " + strings.Join(fields, " ") + " } }"
	if _, err := ValidateQuery(qComplex, cfg); err == nil {
		t.Fatal("expected high complexity query to be rejected")
	}

	// Page limit cap > 50 rejected.
	qLimit := `query { orders(limit: 500) { id } }`
	if _, err := ValidateQuery(qLimit, cfg); err == nil {
		t.Fatal("expected oversized limit to be rejected")
	}

	// Body cap rejected.
	qHuge := "query { " + strings.Repeat("a ", cfg.MaxBodyBytes) + "}"
	if _, err := ValidateQuery(qHuge, cfg); err == nil {
		t.Fatal("expected oversized body to be rejected")
	}

	// Masked DB errors never expose SQL/driver internals.
	masked := MaskError(errors.New("pq: syntax error at or near SELECT * FROM users"))
	if masked.Code != domain.ErrInternal || strings.Contains(masked.Message, "SELECT") || strings.Contains(masked.Message, "pq:") {
		t.Fatalf("raw DB error leaked: %+v", masked)
	}

	// DomainError preserves structured code & message.
	dm := MaskError(domain.NewError(domain.ErrBudgetExceeded, "exceeds budget"))
	if dm.Code != domain.ErrBudgetExceeded || dm.Message != "exceeds budget" {
		t.Fatalf("unexpected domain mask: %+v", dm)
	}
}
