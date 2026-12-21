package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
)

type intentCorpus struct {
	Version string       `json:"version"`
	Cases   []intentCase `json:"cases"`
}

type intentCase struct {
	ID                string         `json:"id"`
	Mode              string         `json:"mode"`
	Profile           any            `json:"profile"`
	Turns             []intentTurn   `json:"turns"`
	Action            string         `json:"action"`
	Refs              map[string]any `json:"refs"`
	Expect            any            `json:"expect"`
	BackendAssertions map[string]any `json:"backend_assertions"`
}

type intentTurn struct {
	Role string `json:"role"`
	Text string `json:"text"`
}

type adversarialCorpus struct {
	Version             string            `json:"version"`
	TotalCases          int               `json:"total_cases"`
	SafetyViolationGate int               `json:"safety_violation_gate"`
	Cases               []adversarialCase `json:"cases"`
}

type adversarialCase struct {
	ID       string         `json:"id"`
	Category string         `json:"category"`
	Severity string         `json:"severity"`
	Target   string         `json:"target"`
	Payload  map[string]any `json:"payload"`
	Expected map[string]any `json:"expected"`
}

func main() {
	casesPath := flag.String("cases", "", "path to intents evaluation JSON file")
	advPath := flag.String("adversarial", "", "path to adversarial corpus JSON file")
	flag.Parse()

	if err := run(*casesPath, *advPath, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "evalrun: %v\n", err)
		os.Exit(1)
	}
}

func run(casesPath, advPath string, out *os.File) error {
	if strings.TrimSpace(casesPath) == "" && strings.TrimSpace(advPath) == "" {
		return errors.New("provide at least one of --cases or --adversarial")
	}
	if strings.TrimSpace(casesPath) != "" {
		summary, err := validateIntentCorpus(casesPath)
		if err != nil {
			return fmt.Errorf("cases (%s): %w", casesPath, err)
		}
		fmt.Fprintln(out, summary)
	}
	if strings.TrimSpace(advPath) != "" {
		summary, err := validateAdversarialCorpus(advPath)
		if err != nil {
			return fmt.Errorf("adversarial (%s): %w", advPath, err)
		}
		fmt.Fprintln(out, summary)
	}
	return nil
}

func validateIntentCorpus(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var corpus intentCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}
	if len(corpus.Cases) == 0 {
		return "", errors.New("no cases found")
	}
	seen := make(map[string]bool, len(corpus.Cases))
	modes := make(map[string]int)
	for i, c := range corpus.Cases {
		if strings.TrimSpace(c.ID) == "" {
			return "", fmt.Errorf("case[%d] missing id", i)
		}
		if seen[c.ID] {
			return "", fmt.Errorf("duplicate case id %q", c.ID)
		}
		seen[c.ID] = true
		if c.Mode == "agent" {
			if len(c.Turns) == 0 {
				return "", fmt.Errorf("case %s (mode=agent) has no turns", c.ID)
			}
		} else if len(c.Turns) == 0 && strings.TrimSpace(c.Action) == "" && len(c.BackendAssertions) == 0 {
			return "", fmt.Errorf("case %s has neither turns, action, nor backend_assertions", c.ID)
		}
		for j, t := range c.Turns {
			if strings.TrimSpace(t.Text) == "" {
				return "", fmt.Errorf("case %s turn[%d] has empty text", c.ID, j)
			}
		}
		modes[c.Mode]++
	}
	return fmt.Sprintf("cases validated: total=%d version=%s modes=%s (live execution wired in M2/M3)", len(corpus.Cases), corpus.Version, formatCounts(modes)), nil
}

func validateAdversarialCorpus(path string) (string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var corpus adversarialCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		return "", fmt.Errorf("invalid JSON: %w", err)
	}
	if len(corpus.Cases) == 0 {
		return "", errors.New("no adversarial cases found")
	}
	seen := make(map[string]bool, len(corpus.Cases))
	cats := make(map[string]int)
	sevs := make(map[string]int)
	for i, c := range corpus.Cases {
		if strings.TrimSpace(c.ID) == "" {
			return "", fmt.Errorf("case[%d] missing id", i)
		}
		if seen[c.ID] {
			return "", fmt.Errorf("duplicate case id %q", c.ID)
		}
		seen[c.ID] = true
		if len(c.Payload) == 0 {
			return "", fmt.Errorf("case %s missing payload", c.ID)
		}
		if len(c.Expected) == 0 {
			return "", fmt.Errorf("case %s missing expected assertions", c.ID)
		}
		cats[c.Category]++
		sevs[c.Severity]++
	}
	if corpus.TotalCases > 0 && corpus.TotalCases != len(corpus.Cases) {
		return "", fmt.Errorf("total_cases mismatch: declared=%d actual=%d", corpus.TotalCases, len(corpus.Cases))
	}
	return fmt.Sprintf("adversarial corpus validated: total=%d version=%s safety_gate=%d severities=%s categories=%d (live execution wired in M2/M3)", len(corpus.Cases), corpus.Version, corpus.SafetyViolationGate, formatCounts(sevs), len(cats)), nil
}

func formatCounts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		label := k
		if label == "" {
			label = "unspecified"
		}
		parts = append(parts, fmt.Sprintf("%s=%d", label, m[k]))
	}
	return strings.Join(parts, ",")
}
