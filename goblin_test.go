package sdk_test

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	sdk "github.com/ai-goblins/goblin-sdk"
)

// ── ReadInput ─────────────────────────────────────────────────────────────────

func TestReadInput_ValidEnvelope(t *testing.T) {
	runAt := time.Date(2026, 2, 22, 10, 0, 0, 0, time.UTC)
	envelope := sdk.Input{
		GoblinID:  "01JXXXXXXXXXXXXXXXXX",
		RunID:     "01JYYYYYYYYYYYYYYYYY",
		RunAt:     runAt,
		Arguments: map[string]any{"feed_url": "https://example.com/rss"},
		State:     map[string]any{"last_seen_id": "abc123"},
	}

	data, err := json.Marshal(envelope)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	if _, err := w.Write(data); err != nil {
		t.Fatalf("pipe write: %v", err)
	}
	w.Close()

	got, err := sdk.ReadInput()
	if err != nil {
		t.Fatalf("ReadInput() error: %v", err)
	}

	if got.GoblinID != envelope.GoblinID {
		t.Errorf("GoblinID = %q, want %q", got.GoblinID, envelope.GoblinID)
	}
	if got.RunID != envelope.RunID {
		t.Errorf("RunID = %q, want %q", got.RunID, envelope.RunID)
	}
	if !got.RunAt.Equal(runAt) {
		t.Errorf("RunAt = %v, want %v", got.RunAt, runAt)
	}
	if got.Arguments["feed_url"] != "https://example.com/rss" {
		t.Errorf("Arguments[feed_url] = %v", got.Arguments["feed_url"])
	}
	if got.State["last_seen_id"] != "abc123" {
		t.Errorf("State[last_seen_id] = %v", got.State["last_seen_id"])
	}
}

func TestReadInput_NilMapsDefaultToEmpty(t *testing.T) {
	// When arguments and state are omitted from JSON, ReadInput must return
	// non-nil maps so callers don't need nil guards.
	raw := `{"goblin_id":"g1","run_id":"r1","run_at":"2026-01-01T00:00:00Z"}`

	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	if _, err := w.WriteString(raw); err != nil {
		t.Fatalf("pipe write: %v", err)
	}
	w.Close()

	got, err := sdk.ReadInput()
	if err != nil {
		t.Fatalf("ReadInput() error: %v", err)
	}

	if got.Arguments == nil {
		t.Error("Arguments should be non-nil when absent from JSON")
	}
	if got.State == nil {
		t.Error("State should be non-nil when absent from JSON")
	}
}

func TestReadInput_InvalidJSON_ReturnsError(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	origStdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = origStdin }()

	if _, err := w.WriteString("not json"); err != nil {
		t.Fatalf("pipe write: %v", err)
	}
	w.Close()

	_, err = sdk.ReadInput()
	if err == nil {
		t.Fatal("ReadInput() expected error for invalid JSON, got nil")
	}
}

// ── WriteOutput ───────────────────────────────────────────────────────────────

func TestWriteOutput_JSONEnvelope(t *testing.T) {
	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = origStdout }()

	out := sdk.Output{
		Data:          map[string]any{"posts": []any{"post1"}},
		State:         map[string]any{"cursor": "xyz"},
		ContinueToLLM: true,
	}
	sdk.WriteOutput(out)
	w.Close()

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatalf("read from pipe: %v", err)
	}

	var got sdk.Output
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("json.Unmarshal output: %v", err)
	}
	if !got.ContinueToLLM {
		t.Errorf("ContinueToLLM = %v, want true", got.ContinueToLLM)
	}
	if got.State["cursor"] != "xyz" {
		t.Errorf("State[cursor] = %v, want xyz", got.State["cursor"])
	}
}

func TestWriteOutput_ContinueToLLMFalse(t *testing.T) {
	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	os.Stdout = w
	defer func() { os.Stdout = origStdout }()

	sdk.WriteOutput(sdk.Output{ContinueToLLM: false, State: map[string]any{"cursor": "abc"}})
	w.Close()

	var buf bytes.Buffer
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatalf("read from pipe: %v", err)
	}

	var got sdk.Output
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatalf("json.Unmarshal: %v", err)
	}
	if got.ContinueToLLM {
		t.Error("ContinueToLLM should be false")
	}
}

// ── HTTPGet stub (non-WASM) ───────────────────────────────────────────────────

func TestHTTPGet_StubReturnsError(t *testing.T) {
	// On non-WASM targets the stub must return an error, not panic.
	_, err := sdk.HTTPGet("https://example.com/feed")
	if err == nil {
		t.Fatal("HTTPGet stub expected error, got nil")
	}
}
