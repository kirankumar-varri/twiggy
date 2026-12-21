package main

import (
	"os"
	"strings"
	"testing"
)

func TestEvalRunValidatesRepoCorpora(t *testing.T) {
	tmp, err := os.CreateTemp(t.TempDir(), "evalout-*")
	if err != nil {
		t.Fatalf("create temp: %v", err)
	}
	defer tmp.Close()

	err = run("../../evals/cases/intents_eval.json", "../../evals/corpus/adversarial.json", tmp)
	if err != nil {
		t.Fatalf("run failed: %v", err)
	}
	raw, err := os.ReadFile(tmp.Name())
	if err != nil {
		t.Fatalf("read temp: %v", err)
	}
	out := string(raw)
	if !strings.Contains(out, "cases validated:") || !strings.Contains(out, "adversarial corpus validated:") {
		t.Fatalf("unexpected summary output: %s", out)
	}
}

func TestEvalRunRequiresFlags(t *testing.T) {
	if err := run("", "", os.Stdout); err == nil {
		t.Fatal("expected error when no flags supplied")
	}
}
