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
