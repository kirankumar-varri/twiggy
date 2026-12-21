package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/kirankumar-varri/twiggy/internal/commerce"
)

func main() {
	dataDir := flag.String("data", os.Getenv("DATA_DIR"), "path to twiggy_genie_v1 dataset directory")
	flag.Parse()
	if *dataDir == "" {
		*dataDir = "data/twiggy_genie_v1"
	}

	store := commerce.NewMemoryStore()
	rep, err := LoadDataset(*dataDir, store)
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
