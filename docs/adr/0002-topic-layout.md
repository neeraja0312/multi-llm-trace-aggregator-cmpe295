# ADR 0002: One topic per kind of data, one small envelope per record

Status: Accepted · Date: 2026-10-02 · Owner: Neeraja (S2) · Contract: 3

## Choice we made

Topic-based layout, not one mixed topic.

- `clew.spans.v1` holds spans. Later topics (reconstructed edges, sampling decisions) get their own.
- We do **not** put everything in one topic with a "type" field in a wrapper.

Each record still has a small envelope (`contracts/envelope`) for tenant, receive time and batch id.
The envelope is framing, not a type switch.

## Why

| Topic per kind | One mixed topic |
|---|---|
| Each consumer reads only what it needs | Every consumer decodes and skips |
| Retention and partition count set per kind | One setting for everything |
| Schema change touches one topic | Every consumer must handle every version |

## Record key and partitioning

- Key = trace_id as 32 hex chars. All spans of a trace land on one partition.
- The receiver splits each OTLP request by trace before producing. One record = one trace's spans from one request.

## Known problem: hot traces

One giant agent loop = one hot partition. Usual fix (salting the key) breaks per-trace order, which we need.
Plan (M6): sub-shard by trace_id + subtree prefix so independent branches can spread out.
Until then: the load generator includes hot-trace skew, and we report a per-trace throughput ceiling as its own number.

Detection signals we'll alert on (Kavan's dashboards): `records-lag-max` vs `records-lag-avg` gap, and
per-partition max/avg byte rate > 2.0.
