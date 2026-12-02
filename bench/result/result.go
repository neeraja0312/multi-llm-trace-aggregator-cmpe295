package result

import (
	"encoding/json"
	"os"
	"time"
)

const Schema = "clew.bench.v1"

// Latency contains acknowledgement latency percentiles in milliseconds.
type Latency struct {
	P50 float64 `json:"p50"`
	P95 float64 `json:"p95"`
	P99 float64 `json:"p99"`
	Max float64 `json:"max"`
}

// Result is the common output format for Clew benchmark tools.
// Its JSON representation follows contracts/bench/result.schema.json.
type Result struct {
	Schema       string         `json:"schema"`
	Tool         string         `json:"tool"`
	StartedAt    time.Time      `json:"started_at"`
	Params       map[string]any `json:"params"`
	SpansSent    int64          `json:"spans_sent"`
	SpansAcked   int64          `json:"spans_acked"`
	Requests     int64          `json:"requests"`
	Failed       int64          `json:"failed_requests"`
	AckedPerSec  float64        `json:"acked_spans_per_sec"`
	AckLatencyMs Latency        `json:"ack_latency_ms"`
}

// New creates a benchmark result with the current contract version.
func New(tool string, startedAt time.Time) Result {
	return Result{
		Schema:    Schema,
		Tool:      tool,
		StartedAt: startedAt,
		Params:    make(map[string]any),
	}
}

// WriteFile writes a benchmark result as indented JSON.
func WriteFile(path string, r Result) error {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}

	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}

// ReadFile reads a benchmark result from a JSON file.
func ReadFile(path string) (Result, error) {
	var r Result

	data, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}

	err = json.Unmarshal(data, &r)
	return r, err
}
