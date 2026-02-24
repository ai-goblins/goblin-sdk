// Package sdk provides helpers for writing WASM goblins.
//
// A goblin reads its input from stdin and writes its output to stdout using
// the JSON envelope defined by the platform. This package handles all
// serialisation so module authors can focus on business logic.
package sdk

import (
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// Input is the envelope the host writes to stdin before invoking the module.
type Input struct {
	GoblinID  string         `json:"goblin_id"`
	RunID     string         `json:"run_id"`
	RunAt     time.Time      `json:"run_at"`
	Arguments map[string]any `json:"arguments"`
	State     map[string]any `json:"state"`
}

// TaskComplexity is an optional hint the module may set to indicate how much
// reasoning the LLM step requires. The platform may use this to select a model.
type TaskComplexity string

const (
	TaskComplexityHigh   TaskComplexity = "high"
	TaskComplexityMedium TaskComplexity = "medium"
	TaskComplexityLow    TaskComplexity = "low"
)

// Output is the envelope the module writes to stdout before exiting.
type Output struct {
	// Data is injected into the Claude prompt as {wasm_data}.
	Data map[string]any `json:"data,omitempty"`
	// State is persisted by the host after a successful (non-error) run.
	State map[string]any `json:"state,omitempty"`
	// ContinueToLLM must be set to true for the pipeline to call the LLM.
	// When false (the default), the run completes cleanly with no LLM call
	// and State is still persisted.
	ContinueToLLM bool `json:"continue_to_llm"`
	// TaskComplexity is an optional hint for model selection.
	TaskComplexity TaskComplexity `json:"task_complexity,omitempty"`
	// Error, if non-empty, causes the pipeline to record an error. State is
	// NOT updated — the previous state is preserved.
	Error string `json:"error,omitempty"`
}

// ReadInput reads and decodes the JSON input envelope from stdin.
func ReadInput() (Input, error) {
	var in Input
	dec := json.NewDecoder(os.Stdin)
	if err := dec.Decode(&in); err != nil {
		return Input{}, fmt.Errorf("decode input: %w", err)
	}
	if in.State == nil {
		in.State = map[string]any{}
	}
	if in.Arguments == nil {
		in.Arguments = map[string]any{}
	}
	return in, nil
}

// WriteOutput encodes out and writes it to stdout.
// If serialisation fails the process exits with code 1.
func WriteOutput(out Output) {
	if err := json.NewEncoder(os.Stdout).Encode(out); err != nil {
		WriteError(fmt.Errorf("encode output: %w", err))
	}
}

// HTTPResult is the return value of HTTPGet.
type HTTPResult struct {
	Status int
	Body   string
	Error  string
}

// WriteError writes an error-flagged output envelope and exits with code 1.
func WriteError(err error) {
	out := Output{Error: err.Error()}
	// Best-effort write; ignore encode error — we are already in a failure path.
	_ = json.NewEncoder(os.Stdout).Encode(out)
	os.Exit(1)
}
