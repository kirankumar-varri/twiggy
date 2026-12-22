package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kirankumar-varri/twiggy/internal/domain"
)

const (
	// DefaultDBMaxConns keeps per-instance pool size bounded for serverless PostgreSQL poolers (e.g. Neon).
	DefaultDBMaxConns = 5
	// DefaultDBMinConns allows pooled connections to scale to zero when idle.
	DefaultDBMinConns = 0
)

// OpenDB opens a Neon/PgBouncer-transaction-pooler-safe pgxpool.Pool and verifies connectivity.
// Callers must pass the DSN from environment configuration (e.g. DATABASE_URL); raw DSNs are never
// included in returned errors.
func OpenDB(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	dsn = strings.TrimSpace(dsn)
	if dsn == "" {
		return nil, errors.New("database URL is required")
	}

	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid database URL configuration")
	}

	// Neon PgBouncer transaction pooling compatibility:
	// - Cap pool size low and let idle connections drop to 0.
	// - Use simple protocol so prepared statement names do not collide across pooled backends.
	// - Never rely on session-level advisory locks or session SET state.
	cfg.MaxConns = DefaultDBMaxConns
	cfg.MinConns = DefaultDBMinConns
	cfg.MaxConnLifetime = 30 * time.Minute
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = 30 * time.Second
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("failed to initialize database pool")
	}

	// Allow one retry so serverless Postgres (e.g. Neon) cold-start wakeups succeed reliably.
	var pingErr error
	for attempt := 0; attempt < 2; attempt++ {
		pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		pingErr = pool.Ping(pingCtx)
		cancel()
		if pingErr == nil {
			return pool, nil
		}
		if attempt == 0 && ctx.Err() == nil {
			select {
			case <-time.After(1 * time.Second):
			case <-ctx.Done():
			}
		}
	}
	pool.Close()
	return nil, fmt.Errorf("database ping failed: %w", sanitizePingErr(pingErr))
}

// RunMigrations idempotently applies all *.sql files in dir in lexical order,
// tracking applied versions in schema_migrations without session advisory locks.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, dir string) ([]string, error) {
	if pool == nil {
		return nil, errors.New("database pool is required")
	}
	if strings.TrimSpace(dir) == "" {
		dir = filepath.Join("db", "migrations")
	}

	const createTableSQL = `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`
	if _, err := pool.Exec(ctx, createTableSQL); err != nil {
		return nil, fmt.Errorf("ensure schema_migrations table: %w", MapPGError(err))
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations directory: %w", err)
	}

	var files []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}
		files = append(files, e.Name())
	}
	sort.Strings(files)

	rows, err := pool.Query(ctx, `SELECT version FROM schema_migrations`)
	if err != nil {
		return nil, fmt.Errorf("query applied migrations: %w", MapPGError(err))
	}
	applied := make(map[string]bool)
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan migration version: %w", MapPGError(err))
		}
		applied[v] = true
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate applied migrations: %w", MapPGError(err))
	}

	var newlyApplied []string
	for _, name := range files {
		if applied[name] {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return newlyApplied, fmt.Errorf("read migration %s: %w", name, err)
		}
		sqlText := strings.TrimSpace(string(raw))
		if sqlText == "" {
			continue
		}

		tx, err := pool.Begin(ctx)
		if err != nil {
			return newlyApplied, fmt.Errorf("begin migration %s: %w", name, MapPGError(err))
		}
		if _, err := tx.Exec(ctx, sqlText); err != nil {
			_ = tx.Rollback(ctx)
			return newlyApplied, fmt.Errorf("execute migration %s: %w", name, MapPGError(err))
		}
		tag, err := tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING`, name)
		if err != nil {
			_ = tx.Rollback(ctx)
			return newlyApplied, fmt.Errorf("record migration %s: %w", name, MapPGError(err))
		}
		if err := tx.Commit(ctx); err != nil {
			return newlyApplied, fmt.Errorf("commit migration %s: %w", name, MapPGError(err))
		}
		if tag.RowsAffected() > 0 {
			newlyApplied = append(newlyApplied, name)
		}
	}
	return newlyApplied, nil
}

// MapPGError translates PostgreSQL / pgx errors into canonical DomainErrors
// without exposing raw SQL, constraint names, table names, or driver internals.
func MapPGError(err error) *domain.DomainError {
	if err == nil {
		return nil
	}
	if de, ok := domain.AsDomainError(err); ok {
		return de
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NewError(domain.ErrNotFound, "resource not found")
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return domain.NewError(domain.ErrInternal, "database request timed out")
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr != nil {
		switch pgErr.Code {
		case "23505": // unique_violation
			return domain.NewError(domain.ErrValidation, "resource already exists")
		case "23503": // foreign_key_violation
			return domain.NewError(domain.ErrNotFound, "referenced resource not found")
		case "23514": // check_violation
			return domain.NewError(domain.ErrValidation, "value violates constraint")
		case "22P02", "22003", "22007", "23502": // invalid text / numeric / timestamp / not_null
			return domain.NewError(domain.ErrValidation, "invalid input value")
		case "40001", "40P01", "57014": // serialization_failure / deadlock / query_canceled
			return domain.NewError(domain.ErrInternal, "database operation conflicted; please retry")
		default:
			return domain.NewError(domain.ErrInternal, "database operation failed")
		}
	}
	return domain.NewError(domain.ErrInternal, "database operation failed")
}

func sanitizePingErr(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr != nil {
		return fmt.Errorf("sqlstate %s", pgErr.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("connection timeout")
	}
	return errors.New("unable to reach database")
}
