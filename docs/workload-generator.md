# Clew Workload Generator

The Clew workload generator produces configurable synthetic OTLP traces for performance and regression testing.

Unlike `bench/otlpblast`, which generates simple fixed-rate traffic for basic ingest testing, `bench/loadgen` generates structured workloads with configurable trace shape and failure characteristics.

## Components

| Package | Purpose |
|---|---|
| `bench/tracegen` | Generates synthetic OTLP traces |
| `bench/loadgen` | Sends generated traces to the Clew receiver |
| `bench/result` | Defines and reads/writes benchmark results |
| `bench/gate` | Checks benchmark results against regression thresholds |
| `contracts/bench` | Contract 10: result schema and thresholds |

## Workload parameters

The generator supports:

- **Depth** — number of levels in a generated trace.
- **Fan-out** — number of child spans created by each non-leaf span.
- **Payload size** — synthetic payload bytes attached to each span.
- **Error rate** — fraction of generated spans marked as errors.
- **Burst/idle periods** — alternate between active traffic and idle periods.
- **Seed** — makes workload decisions reproducible.

For example, depth 3 with fan-out 2 produces:

```text
        root
       /    \
      A      B
     / \    / \
    C   D  E   F