package platform

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

func TestMapPGErrorNoRawLeak(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want domain.ErrorCode
	}{
		{"no rows", pgx.ErrNoRows, domain.ErrNotFound},
		{"unique violation", &pgconn.PgError{Code: "23505", ConstraintName: "users_email_key", Detail: "secret@example.com"}, domain.ErrValidation},
		{"fk violation", &pgconn.PgError{Code: "23503", ConstraintName: "dishes_restaurant_id_fkey"}, domain.ErrNotFound},
		{"check violation", &pgconn.PgError{Code: "23514", ConstraintName: "dishes_price_paise_check"}, domain.ErrValidation},
		{"invalid input", &pgconn.PgError{Code: "22P02", Message: "invalid input syntax"}, domain.ErrValidation},
		{"unknown pg error", &pgconn.PgError{Code: "42P01", Message: "relation secret_table does not exist"}, domain.ErrInternal},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			de := MapPGError(tc.err)
			if de == nil || de.Code != tc.want {
				t.Fatalf("expected code %s, got %+v", tc.want, de)
			}
			for _, forbidden := range []string{"users_email_key", "secret@example.com", "secret_table", "42P01", "23505"} {
				if strings.Contains(de.Message, forbidden) {
					t.Fatalf("mapped error leaked %q: %q", forbidden, de.Message)
				}
			}
		})
	}
}

func TestOpenDBAndRunMigrationsIdempotent(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	pool, err := OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenDB failed: %v", err)
	}
	defer pool.Close()

	cfg := pool.Config()
	if cfg.MaxConns != DefaultDBMaxConns || cfg.MinConns != DefaultDBMinConns {
		t.Fatalf("unexpected pool bounds: max=%d min=%d", cfg.MaxConns, cfg.MinConns)
	}
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeSimpleProtocol {
		t.Fatalf("expected simple protocol mode for pooler safety, got %v", cfg.ConnConfig.DefaultQueryExecMode)
	}

	migDir := filepath.Join("..", "..", "db", "migrations")
	first, err := RunMigrations(ctx, pool, migDir)
	if err != nil {
		t.Fatalf("first RunMigrations failed: %v", err)
	}
	second, err := RunMigrations(ctx, pool, migDir)
	if err != nil {
		t.Fatalf("second RunMigrations failed: %v", err)
	}
	if len(second) != 0 {
		t.Fatalf("expected 0 migrations on second run (idempotent), got %v (first=%v)", second, first)
	}
}
