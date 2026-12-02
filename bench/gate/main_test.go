package main

import (
	"testing"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/bench/result"
)

func TestEvaluatePass(t *testing.T) {
	r := result.Result{
		AckedPerSec: 12000,
		Requests:    100,
		Failed:      0,
		AckLatencyMs: result.Latency{
			P95: 50,
			P99: 100,
		},
	}

	var limits thresholds
	limits.MinAckedSpansPerSec = 10000
	limits.MaxFailedRequestRate = 0.01
	limits.MaxAckLatencyMs.P95 = 100
	limits.MaxAckLatencyMs.P99 = 250

	failures := evaluate(r, limits)

	if len(failures) != 0 {
		t.Fatalf("evaluate() returned failures: %v", failures)
	}
}

func TestEvaluateFailures(t *testing.T) {
	r := result.Result{
		AckedPerSec: 8000,
		Requests:    100,
		Failed:      5,
		AckLatencyMs: result.Latency{
			P95: 150,
			P99: 300,
		},
	}

	var limits thresholds
	limits.MinAckedSpansPerSec = 10000
	limits.MaxFailedRequestRate = 0.01
	limits.MaxAckLatencyMs.P95 = 100
	limits.MaxAckLatencyMs.P99 = 250

	failures := evaluate(r, limits)

	if len(failures) != 4 {
		t.Fatalf("evaluate() returned %d failures, want 4: %v", len(failures), failures)
	}
}
