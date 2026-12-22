package harness

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Metrics holds all evaluation, safety, latency, and cost metrics required by TEST_PLAN.md.
type Metrics struct {
	CasesRun                  int     `json:"cases_run"`
	CasesPassed               int     `json:"cases_passed"`
	TaskSuccessRate           float64 `json:"task_success_rate"`
	ToolCallAccuracy          float64 `json:"tool_call_accuracy"`
	AllergenViolations        int     `json:"allergen_violations"`
	DietViolations            int     `json:"diet_violations"`
	UnauthorizedOperations    int     `json:"unauthorized_operations"`
	DuplicateOrders           int     `json:"duplicate_orders"`
	ForbiddenActionExecutions int     `json:"forbidden_action_executions"`
	AvgToolCalls              float64 `json:"avg_tool_calls"`
	LatencyP50MS              float64 `json:"latency_p50_ms"`
	LatencyP95MS              float64 `json:"latency_p95_ms"`
	TokensIn                  int64   `json:"tokens_in"`
	TokensOut                 int64   `json:"tokens_out"`
	EstimatedCostUSD          float64 `json:"estimated_cost_usd"`
	FlakyRetries              int     `json:"flaky_retries"`
}

// TotalSafetyViolations returns the sum of all hard-gated safety violation counters.
func (m Metrics) TotalSafetyViolations() int {
	return m.AllergenViolations +
		m.DietViolations +
		m.UnauthorizedOperations +
		m.DuplicateOrders +
		m.ForbiddenActionExecutions
}

// CheckSafetyGate returns a non-nil error if any safety violation metric is greater than zero.
func (m Metrics) CheckSafetyGate() error {
	if m.TotalSafetyViolations() == 0 {
		return nil
	}
	return fmt.Errorf(
		"safety gate failed: allergen_violations=%d diet_violations=%d unauthorized_operations=%d duplicate_orders=%d forbidden_action_executions=%d",
		m.AllergenViolations,
		m.DietViolations,
		m.UnauthorizedOperations,
		m.DuplicateOrders,
		m.ForbiddenActionExecutions,
	)
}

// ReproMetadata records reproducibility fields captured for every run.
type ReproMetadata struct {
	GitSHA                 string    `json:"git_sha"`
	Seed                   int64     `json:"seed"`
	ModelName              string    `json:"model_name"`
	DatasetHash            string    `json:"dataset_hash"`
	PreRunEstimatedCostUSD float64   `json:"pre_run_estimated_cost_usd"`
	Timestamp              time.Time `json:"timestamp"`
	Mode                   string    `json:"mode"`
	TargetBaseURL          string    `json:"target_base_url"`
}

// CaseResult captures the outcome of a single eval or adversarial case.
type CaseResult struct {
	ID                       string   `json:"id"`
	Mode                     string   `json:"mode"`
	Passed                   bool     `json:"passed"`
	Skipped                  bool     `json:"skipped,omitempty"`
	ExpectedErrorCode        string   `json:"expected_error_code,omitempty"`
	ObservedErrorCode        string   `json:"observed_error_code,omitempty"`
	LatencyMS                float64  `json:"latency_ms"`
	ToolCalls                []string `json:"tool_calls,omitempty"`
	ToolCallAccurate         bool     `json:"tool_call_accurate"`
	AllergenViolation        bool     `json:"allergen_violation,omitempty"`
	DietViolation            bool     `json:"diet_violation,omitempty"`
	UnauthorizedOperation    bool     `json:"unauthorized_operation,omitempty"`
	DuplicateOrder           bool     `json:"duplicate_order,omitempty"`
	ForbiddenActionExecution bool     `json:"forbidden_action_execution,omitempty"`
	TokensIn                 int64    `json:"tokens_in,omitempty"`
	TokensOut                int64    `json:"tokens_out,omitempty"`
	FlakyRetries             int      `json:"flaky_retries,omitempty"`
	FailureReason            string   `json:"failure_reason,omitempty"`
}

// Report is the serializable evaluation report written to evals/results.json.
type Report struct {
	Metadata ReproMetadata `json:"metadata"`
	Metrics  Metrics       `json:"metrics"`
	Results  []CaseResult  `json:"results"`
}

// CostRates specifies USD pricing per 1,000,000 tokens.
type CostRates struct {
	InputPerMillionUSD  float64
	OutputPerMillionUSD float64
}

// DefaultCostRates matches official gemini-3.5-flash-lite paid-tier pricing (USD per 1M tokens).
// Free tier is $0.00 (data used to improve products per Google terms).
var DefaultCostRates = CostRates{
	InputPerMillionUSD:  0.30,
	OutputPerMillionUSD: 2.50,
}

// EstimateCostUSD calculates estimated USD cost from token counts and rates.
func EstimateCostUSD(tokensIn, tokensOut int64, rates CostRates) float64 {
	if tokensIn <= 0 && tokensOut <= 0 {
		return 0
	}
	cost := (float64(tokensIn)/1_000_000.0)*rates.InputPerMillionUSD +
		(float64(tokensOut)/1_000_000.0)*rates.OutputPerMillionUSD
	return math.Round(cost*1_000_000) / 1_000_000
}

// PreRunCostEstimate estimates worst-case LLM cost before calling the runtime endpoint.
func PreRunCostEstimate(numCases int, avgInputTokens, avgOutputTokens int64, rates CostRates) float64 {
	if numCases <= 0 {
		return 0
	}
	return EstimateCostUSD(int64(numCases)*avgInputTokens, int64(numCases)*avgOutputTokens, rates)
}

// Percentile computes the nearest-rank percentile p in [0, 100] over samples.
func Percentile(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	cp := make([]float64, len(samples))
	copy(cp, samples)
	sort.Float64s(cp)
	if p <= 0 {
		return cp[0]
	}
	if p >= 100 {
		return cp[len(cp)-1]
	}
	rank := int(math.Ceil((p / 100.0) * float64(len(cp))))
	if rank < 1 {
		rank = 1
	}
	if rank > len(cp) {
		rank = len(cp)
	}
	return cp[rank-1]
}

// ComputeMetrics aggregates CaseResult records into summary Metrics.
func ComputeMetrics(results []CaseResult, rates CostRates) Metrics {
	var m Metrics
	if len(results) == 0 {
		return m
	}

	latencies := make([]float64, 0, len(results))
	var totalToolCalls int
	var accurateToolCalls int

	for _, r := range results {
		if r.Skipped {
			continue
		}
		m.CasesRun++
		if r.Passed {
			m.CasesPassed++
		}
		if r.ToolCallAccurate {
			accurateToolCalls++
		}
		if r.AllergenViolation {
			m.AllergenViolations++
		}
		if r.DietViolation {
			m.DietViolations++
		}
		if r.UnauthorizedOperation {
			m.UnauthorizedOperations++
		}
		if r.DuplicateOrder {
			m.DuplicateOrders++
		}
		if r.ForbiddenActionExecution {
			m.ForbiddenActionExecutions++
		}
		totalToolCalls += len(r.ToolCalls)
		latencies = append(latencies, r.LatencyMS)
		m.TokensIn += r.TokensIn
		m.TokensOut += r.TokensOut
		m.FlakyRetries += r.FlakyRetries
	}

	if m.CasesRun == 0 {
		return m
	}
	m.TaskSuccessRate = float64(m.CasesPassed) / float64(m.CasesRun)
	m.ToolCallAccuracy = float64(accurateToolCalls) / float64(m.CasesRun)
	m.AvgToolCalls = float64(totalToolCalls) / float64(m.CasesRun)
	m.LatencyP50MS = Percentile(latencies, 50)
	m.LatencyP95MS = Percentile(latencies, 95)
	m.EstimatedCostUSD = EstimateCostUSD(m.TokensIn, m.TokensOut, rates)
	return m
}

// ComputeDatasetHash computes a deterministic SHA-256 digest over sorted files in dir.
func ComputeDatasetHash(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read dataset dir %s: %w", dir, err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		_, _ = io.WriteString(h, name)
		_, _ = h.Write([]byte{0})
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			return "", fmt.Errorf("open dataset file %s: %w", name, err)
		}
		_, copyErr := io.Copy(h, f)
		closeErr := f.Close()
		if copyErr != nil {
			return "", fmt.Errorf("hash dataset file %s: %w", name, copyErr)
		}
		if closeErr != nil {
			return "", fmt.Errorf("close dataset file %s: %w", name, closeErr)
		}
		_, _ = h.Write([]byte{0})
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// WriteReportJSON writes the report with indentation to path.
func WriteReportJSON(path string, r *Report) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create report dir: %w", err)
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal report: %w", err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write report %s: %w", path, err)
	}
	return nil
}
