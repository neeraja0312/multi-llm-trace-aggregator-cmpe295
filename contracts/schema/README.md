# Contract 5 — ClickHouse schema

Status: **v1** (versioned migrations from here on) · Owner at freeze: Neeraja.

| Folder | Used by |
|---|---|
| `single/` | Laptop and demo profile. One ClickHouse node. |
| `cluster/` | Dev cluster and load tests. 2 shards × 2 replicas. |

Rules:

- Never edit a migration that has been applied. Add `0002_...sql`.
- Change both folders in the same PR. Same columns in both.
- Writers and readers always use the table `clew.spans`. In cluster mode that is
  the Distributed table, so code never has to know which profile it runs on.

## Dedup

Delivery from Redpanda is at-least-once, so the same span can be inserted twice.

- `ReplacingMergeTree(received_at)` keeps one row per `(tenant_id, trace_id, span_id)`.
- Merges happen later, so reads can still see a duplicate for a while.
- Ingest-time dedup in the processor (sprint S3) removes most of them before they get here.
- Until then, the query service adds `FINAL` on single-trace reads, which are small.

## Why trace_id is the sharding key

One trace on one shard means "get this trace" hits one shard, not all of them.
`cityHash64(tenant_id, trace_id)` spreads tenants and traces evenly.
