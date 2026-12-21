package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/kirankumar-varri/twiggy/internal/commerce"
	"github.com/kirankumar-varri/twiggy/internal/platform"
)

func main() {
	dataDir := flag.String("data", os.Getenv("DATA_DIR"), "path to twiggy_genie_v1 dataset directory")
	dsn := flag.String("dsn", os.Getenv("DATABASE_URL"), "PostgreSQL connection URL (if empty, validates in-memory)")
	migrationsDir := flag.String("migrations", "db/migrations", "path to SQL migrations directory")
	flag.Parse()
	if *dataDir == "" {
		*dataDir = "data/twiggy_genie_v1"
	}

	var (
		rep Report
		err error
	)
	if *dsn != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		pool, dbErr := platform.OpenDB(ctx, *dsn)
		if dbErr != nil {
			fmt.Fprintf(os.Stderr, "open db failed: %v\n", dbErr)
			os.Exit(1)
		}
		defer pool.Close()

		if _, migErr := platform.RunMigrations(ctx, pool, *migrationsDir); migErr != nil {
			fmt.Fprintf(os.Stderr, "migrations failed: %v\n", migErr)
			os.Exit(1)
		}

		pgStore := commerce.NewPostgresStore(pool, nil, 1.0)
		rep, err = LoadDatasetInto(ctx, *dataDir, pgStore)
	} else {
		store := commerce.NewMemoryStore()
		rep, err = LoadDataset(*dataDir, store)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "seed failed: %v\n", err)
		os.Exit(1)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(rep); err != nil {
		fmt.Fprintf(os.Stderr, "encode report failed: %v\n", err)
		os.Exit(1)
	}
}
