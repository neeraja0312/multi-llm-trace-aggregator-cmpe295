# Reconstruction tax

The reconstruction tax measures the throughput cost of maintaining causal
graphs during ingestion.

## Definition

Run the same workload and hardware twice:

```text
tax = 1 - (throughput with reconstruction enabled /
           throughput with reconstruction disabled)
```

Report both throughput values, p95 ingest-to-store latency, p99 client
acknowledgement latency, CPU, memory, and Redpanda consumer lag. A negative
value is valid: it means the enabled run was faster within measurement noise.

## Required controls

The comparison must keep constant:

- workload seed and trace mix;
- receiver count and processor count;
- Redpanda partitions, replication, and retention;
- ClickHouse schema and batch size;
- message compression and network path; and
- warm-up, duration, and number of repetitions.

The disabled run still writes spans and commits offsets. It only skips causal
edge and attribution computation. Otherwise the comparison measures two
different pipelines.

## Reporting

Each result should include the command line, git revision, configuration,
hardware, sample count, median, p95, p99, and confidence interval across
repetitions. Do not report only the peak rate: the first sustained overload
point and the hot-trace per-partition ceiling are also important results.

The current repository contains the load generator and receiver benchmark
scaffold, but no validated reconstruction-tax result yet. A benchmark result
should not be described as complete until the enabled and disabled runs are
both captured in `bench/results/`.

`CLEW_RECONSTRUCT=batch` reconstructs a changed trace at its idle watermark
using the existing batch engine. The legacy `streaming` setting uses the same
path until incremental reconstruction lands. Label any measurements from
this version as batch reconstruction.

## Measured GCP Baseline (`e2-standard-8`, batch vs. off)

Measured on a clean `e2-standard-8` (8 vCPU / 32 GB RAM, `us-central1-a`) VM running the full Docker Compose stack with `go run ./bench/loadgen -rate 20000 -workers 48 -duration 15s` (fresh stack per run, timing until `clew_processor_spans_written_total` stabilized):

| Mode | Ingest Acked | Ingest p95 | Processor ClickHouse Drain | Measured Processor Tax |
|---|---|---|---|---|
| `CLEW_RECONSTRUCT=off` | `19,454.7 spans/s` (`291,956` spans, `0` failed) | `8.27 ms` | **`19,236.9 spans/s`** (`291,956` in `15.18s`) | — (baseline) |
| `CLEW_RECONSTRUCT=batch` | `17,968.1 spans/s` (`269,612` spans) | `7.72 ms` | **`1,377.5 spans/s`** (`49,371` in `35.84s`) | **`92.84%`** |

![GCP Controlled Reconstruction Tax](images/gcp-reconstruction-tax.png)

### Why the batch tax is `92.84%` (and 295B optimization targets)
1. **Per-trace `fsync` in Pebble (`processor/internal/state/pebble.go`):** `Pebble.Put` writes with `pebble.Sync`, forcing a disk sync on every trace update.
2. **Full-store `Visit` scan every 1s (`processor/internal/pipeline/pipeline.go`):** `Pipeline.Flush` iterates over every key in Pebble on each tick and issues individual `clew.causal_edges` / `clew.trace_attribution` inserts per sealed trace.

Moving to `pebble.NoSync` (relying on Redpanda offset commits after ClickHouse write for durability), maintaining an in-memory watermark heap instead of scanning all Pebble keys, and implementing incremental streaming reconstruction in `engine/causal` directly address this tax in CMPE 295B.
