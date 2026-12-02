package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/bench/result"
)

type thresholds struct {
	Version              int     `json:"version"`
	MinAckedSpansPerSec  float64 `json:"min_acked_spans_per_sec"`
	MaxFailedRequestRate float64 `json:"max_failed_request_rate"`
	MaxAckLatencyMs      struct {
		P95 float64 `json:"p95"`
		P99 float64 `json:"p99"`
	} `json:"max_ack_latency_ms"`
}

func main() {
	resultPath := flag.String("result", "", "benchmark result JSON file")
	thresholdPath := flag.String(
		"thresholds",
		"contracts/bench/thresholds.json",
		"benchmark threshold JSON file",
	)
	flag.Parse()

	if *resultPath == "" {
		log.Fatal("-result is required")
	}

	r, err := result.ReadFile(*resultPath)
	if err != nil {
		log.Fatalf("read result: %v", err)
	}

	t, err := readThresholds(*thresholdPath)
	if err != nil {
		log.Fatalf("read thresholds: %v", err)
	}

	failures := evaluate(r, t)

	if len(failures) == 0 {
		fmt.Println("PASS: benchmark meets all thresholds")
		return
	}

	for _, failure := range failures {
		fmt.Printf("FAIL: %s\n", failure)
	}

	os.Exit(1)
}

func readThresholds(path string) (thresholds, error) {
	var t thresholds

	data, err := os.ReadFile(path)
	if err != nil {
		return t, err
	}

	if err := json.Unmarshal(data, &t); err != nil {
		return t, err
	}

	return t, nil
}

func evaluate(r result.Result, t thresholds) []string {
	var failures []string

	if r.AckedPerSec < t.MinAckedSpansPerSec {
		failures = append(
			failures,
			fmt.Sprintf(
				"throughput %.2f spans/s is below minimum %.2f",
				r.AckedPerSec,
				t.MinAckedSpansPerSec,
			),
		)
	}

	var failureRate float64
	if r.Requests > 0 {
		failureRate = float64(r.Failed) / float64(r.Requests)
	}

	if failureRate > t.MaxFailedRequestRate {
		failures = append(
			failures,
			fmt.Sprintf(
				"failed request rate %.4f exceeds maximum %.4f",
				failureRate,
				t.MaxFailedRequestRate,
			),
		)
	}

	if r.AckLatencyMs.P95 > t.MaxAckLatencyMs.P95 {
		failures = append(
			failures,
			fmt.Sprintf(
				"p95 acknowledgement latency %.2fms exceeds maximum %.2fms",
				r.AckLatencyMs.P95,
				t.MaxAckLatencyMs.P95,
			),
		)
	}

	if r.AckLatencyMs.P99 > t.MaxAckLatencyMs.P99 {
		failures = append(
			failures,
			fmt.Sprintf(
				"p99 acknowledgement latency %.2fms exceeds maximum %.2fms",
				r.AckLatencyMs.P99,
				t.MaxAckLatencyMs.P99,
			),
		)
	}

	return failures
}
