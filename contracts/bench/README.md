# Contract 10 — Benchmark result

Status: **v1, proposed** · Owner: Kavan (S2 Data Plane, Block 2) · Changes need two approvals.

| File | What |
|---|---|
| `result.schema.json` | JSON Schema for benchmark result files |
| `thresholds.json` | Regression thresholds used by the benchmark gate |
| `bench/result/` | Go types and helpers for reading and writing results |
| `bench/gate/` | Checks benchmark results against the configured thresholds |

## Purpose

Clew benchmarks produce a common result format so throughput, request failures, and acknowledgement latency can be compared consistently across runs.

The benchmark gate reads a result and the configured thresholds and returns a failure when a required performance threshold is not met.

## Result metrics

| Field | Meaning |
|---|---|
| `tool` | Benchmark tool that produced the result |
| `started_at` | Time the benchmark started |
| `params` | Parameters used for the benchmark run |
| `spans_sent` | Number of spans submitted by the generator |
| `spans_acked` | Number of spans acknowledged by the receiver |
| `requests` | Number of OTLP export requests |
| `failed_requests` | Requests that returned an error |
| `acked_spans_per_sec` | Sustained acknowledged span throughput |
| `ack_latency_ms` | p50, p95, p99, and maximum acknowledgement latency |

## Regression thresholds

`thresholds.json` defines the minimum throughput and maximum failure/latency values accepted by the regression gate.

The initial thresholds are intended as a regression floor. They are not the final Clew performance targets and can be tightened as benchmark evidence is collected.

## Versioning

`clew.bench.v1` is the first stable shape of the benchmark result contract.

Changes to required fields or their meaning require a contract version change and two approvals.