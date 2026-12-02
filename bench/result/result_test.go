package result

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNew(t *testing.T) {
	start := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

	r := New("loadgen", start)

	if r.Schema != Schema {
		t.Fatalf("Schema = %q, want %q", r.Schema, Schema)
	}

	if r.Tool != "loadgen" {
		t.Fatalf("Tool = %q, want %q", r.Tool, "loadgen")
	}

	if !r.StartedAt.Equal(start) {
		t.Fatalf("StartedAt = %v, want %v", r.StartedAt, start)
	}

	if r.Params == nil {
		t.Fatal("Params should be initialized")
	}
}

func TestWriteAndReadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.json")

	want := Result{
		Schema:    Schema,
		Tool:      "loadgen",
		StartedAt: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC),
		Params: map[string]any{
			"rate": float64(10000),
		},
		SpansSent:   1000,
		SpansAcked:  995,
		Requests:    10,
		Failed:      1,
		AckedPerSec: 9950,
		AckLatencyMs: Latency{
			P50: 10,
			P95: 25,
			P99: 40,
			Max: 55,
		},
	}

	if err := WriteFile(path, want); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	got, err := ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if got.Schema != want.Schema {
		t.Errorf("Schema = %q, want %q", got.Schema, want.Schema)
	}

	if got.Tool != want.Tool {
		t.Errorf("Tool = %q, want %q", got.Tool, want.Tool)
	}

	if got.SpansSent != want.SpansSent {
		t.Errorf("SpansSent = %d, want %d", got.SpansSent, want.SpansSent)
	}

	if got.SpansAcked != want.SpansAcked {
		t.Errorf("SpansAcked = %d, want %d", got.SpansAcked, want.SpansAcked)
	}

	if got.AckLatencyMs.P99 != want.AckLatencyMs.P99 {
		t.Errorf(
			"AckLatencyMs.P99 = %f, want %f",
			got.AckLatencyMs.P99,
			want.AckLatencyMs.P99,
		)
	}

	if _, err := os.Stat(path); err != nil {
		t.Fatalf("result file was not created: %v", err)
	}
}
