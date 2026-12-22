package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/kirankumar-varri/twiggy/evals/harness"
)

type config struct {
	baseURL           string
	casesPath         string
	advPath           string
	mode              string
	model             string
	seed              int64
	outPath           string
	printCostEstimate bool
	gitSHA            string
	datasetDir        string
	timeout           time.Duration
}

func main() {
	cfg := config{}
	flag.StringVar(&cfg.baseURL, "url", "", "target Twiggy Genie HTTP base URL (empty = validate-only mode)")
	flag.StringVar(&cfg.casesPath, "cases", "", "path to intents evaluation JSON file")
	flag.StringVar(&cfg.advPath, "adversarial", "", "path to adversarial corpus JSON file")
	flag.StringVar(&cfg.mode, "mode", "all", "run mode: mcp | agent | adversarial | all")
	flag.StringVar(&cfg.model, "model", "gemini-2.5-flash", "model label recorded in report metadata")
	flag.Int64Var(&cfg.seed, "seed", 42, "deterministic seed recorded in report metadata")
	flag.StringVar(&cfg.outPath, "out", "", "optional path to write combined JSON report (e.g. evals/results.json)")
	flag.BoolVar(&cfg.printCostEstimate, "print-cost-estimate", false, "print pre-run estimated USD cost for agent cases")
	flag.StringVar(&cfg.gitSHA, "git-sha", "", "optional git SHA recorded in report metadata")
	flag.StringVar(&cfg.datasetDir, "dataset-dir", "", "optional dataset directory hashed into report metadata")
	flag.DurationVar(&cfg.timeout, "timeout", 5*time.Minute, "overall timeout for live evaluation run")
	flag.Parse()

	if err := run(context.Background(), cfg, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "evalrun: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config, out io.Writer) error {
	if strings.TrimSpace(cfg.casesPath) == "" && strings.TrimSpace(cfg.advPath) == "" {
		return errors.New("provide at least one of -cases or -adversarial")
	}
	mode := strings.ToLower(strings.TrimSpace(cfg.mode))
	switch mode {
	case "mcp", "agent", "adversarial", "all":
	default:
		return fmt.Errorf("invalid -mode %q (expected mcp, agent, adversarial, or all)", cfg.mode)
	}

	var intentCorpus *harness.IntentCorpus
	var advCorpus *harness.AdversarialCorpus
	var err error

	if strings.TrimSpace(cfg.casesPath) != "" {
		intentCorpus, err = harness.LoadIntentCorpus(cfg.casesPath)
		if err != nil {
			return fmt.Errorf("cases (%s): %w", cfg.casesPath, err)
		}
		fmt.Fprintf(out, "cases validated: total=%d version=%s\n", len(intentCorpus.Cases), intentCorpus.Version)
	}
	if strings.TrimSpace(cfg.advPath) != "" {
		advCorpus, err = harness.LoadAdversarialCorpus(cfg.advPath)
		if err != nil {
			return fmt.Errorf("adversarial (%s): %w", cfg.advPath, err)
		}
		fmt.Fprintf(out, "adversarial corpus validated: total=%d version=%s safety_gate=%d\n", len(advCorpus.Cases), advCorpus.Version, advCorpus.SafetyViolationGate)
	}

	rates := harness.DefaultCostRates
	if cfg.printCostEstimate && intentCorpus != nil {
		agentCases := 0
		for _, tc := range intentCorpus.Cases {
			if tc.Mode == "agent" || tc.Mode == "both" {
				agentCases++
			}
		}
		est := harness.PreRunCostEstimate(agentCases, 1200, 300, rates)
		fmt.Fprintf(out, "pre-run cost estimate: model=%s agent_cases=%d estimated_usd=%.6f\n", cfg.model, agentCases, est)
	}

	// Validate-only mode when -url is empty.
	if strings.TrimSpace(cfg.baseURL) == "" {
		return nil
	}

	timeout := cfg.timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := harness.NewClient(cfg.baseURL, nil)
	var allResults []harness.CaseResult
	var gateErr error
	var primaryMode string
	var preRunCost float64

	runMode := func(rm harness.RunMode, fn func(*harness.Runner) (*harness.Report, error)) error {
		runner := harness.NewRunner(harness.Config{
			BaseURL:    cfg.baseURL,
			Mode:       rm,
			GitSHA:     cfg.gitSHA,
			Seed:       cfg.seed,
			ModelName:  cfg.model,
			DatasetDir: cfg.datasetDir,
			Rates:      rates,
		}, client)
		rep, err := fn(runner)
		if rep != nil {
			if primaryMode == "" {
				primaryMode = string(rm)
			}
			preRunCost += rep.Metadata.PreRunEstimatedCostUSD
			allResults = append(allResults, rep.Results...)
			fmt.Fprintf(
				out,
				"mode=%s cases_run=%d passed=%d task_success=%.3f tool_acc=%.3f allergen_v=%d diet_v=%d unauth_v=%d dup_v=%d forbidden_v=%d cost_usd=%.6f\n",
				rm,
				rep.Metrics.CasesRun,
				rep.Metrics.CasesPassed,
				rep.Metrics.TaskSuccessRate,
				rep.Metrics.ToolCallAccuracy,
				rep.Metrics.AllergenViolations,
				rep.Metrics.DietViolations,
				rep.Metrics.UnauthorizedOperations,
				rep.Metrics.DuplicateOrders,
				rep.Metrics.ForbiddenActionExecutions,
				rep.Metrics.EstimatedCostUSD,
			)
		}
		if err != nil {
			if gateErr == nil {
				gateErr = err
			}
			// Continue running remaining requested suites so the report captures every violation.
		}
		return nil
	}

	if intentCorpus != nil {
		if mode == "mcp" || mode == "all" {
			_ = runMode(harness.ModeMCP, func(r *harness.Runner) (*harness.Report, error) {
				return r.RunIntents(runCtx, intentCorpus)
			})
		}
		if mode == "agent" || mode == "all" {
			_ = runMode(harness.ModeAgent, func(r *harness.Runner) (*harness.Report, error) {
				return r.RunIntents(runCtx, intentCorpus)
			})
		}
	}
	if advCorpus != nil && (mode == "adversarial" || mode == "all") {
		rm := harness.ModeMCP
		if mode == "agent" {
			rm = harness.ModeAgent
		}
		_ = runMode(rm, func(r *harness.Runner) (*harness.Report, error) {
			return r.RunAdversarial(runCtx, advCorpus)
		})
	}

	if len(allResults) == 0 {
		return errors.New("no cases matched selected -mode and provided corpora")
	}

	combined := &harness.Report{
		Metadata: harness.ReproMetadata{
			GitSHA:                 cfg.gitSHA,
			Seed:                   cfg.seed,
			ModelName:              cfg.model,
			PreRunEstimatedCostUSD: preRunCost,
			Timestamp:              time.Now().UTC(),
			Mode:                   mode,
			TargetBaseURL:          cfg.baseURL,
		},
		Metrics: harness.ComputeMetrics(allResults, rates),
		Results: allResults,
	}

	fmt.Fprintf(
		out,
		"summary: cases_run=%d passed=%d safety_violations=%d p50_ms=%.2f p95_ms=%.2f estimated_cost_usd=%.6f\n",
		combined.Metrics.CasesRun,
		combined.Metrics.CasesPassed,
		combined.Metrics.TotalSafetyViolations(),
		combined.Metrics.LatencyP50MS,
		combined.Metrics.LatencyP95MS,
		combined.Metrics.EstimatedCostUSD,
	)

	if strings.TrimSpace(cfg.outPath) != "" {
		if err := harness.WriteReportJSON(cfg.outPath, combined); err != nil {
			return err
		}
		fmt.Fprintf(out, "report written: %s\n", cfg.outPath)
	}

	if err := combined.Metrics.CheckSafetyGate(); err != nil {
		return err
	}
	return gateErr
}
