# Critical-path attribution

Clew's default latency attribution is the critical causal path, not the sum of
all span durations. Summing spans double-counts parallel fan-out and can make a
trace appear slower than its wall-clock duration.

## Inputs

The attribution stage consumes:

- span start and end times;
- the reconstructed `causal.Edge` list; and
- the agent name associated with each span.

The causal engine remains responsible for parent inference. Attribution only
weights the resulting DAG and therefore can be tested independently of OTLP,
Redpanda, and ClickHouse.

## Algorithm

For each span, its weight is `max(0, end - start)`. A dynamic-programming pass
over the causal DAG computes the maximum-weight path ending at each span. The
largest result is the trace critical path. Ties are resolved by span ID so the
result is reproducible across retries and arrival order.

The output contains:

- ordered `critical_path` span IDs;
- total `critical_duration_ns`;
- `BySpan` duration for each selected span; and
- `ByAgent` duration aggregated over the selected path.

Parallel branches are not added together unless they are actually on one
causal chain. Counterfactual Shapley attribution is deliberately out of scope
for this version; it belongs behind a later feature flag and requires a larger
ground-truth evaluation.

## Storage contract

Migration `0002_causal_edges.sql` stores reconstructed edges, including their
provenance. Migration `0003_trace_attribution.sql` stores the latest trace
critical-path result. Both are tenant-scoped and use a replacing table so a
late-span recomputation can safely replace an earlier result.
