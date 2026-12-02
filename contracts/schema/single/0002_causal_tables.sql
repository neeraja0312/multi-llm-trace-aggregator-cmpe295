-- Contract 5, migration 0002. Single-node profile (laptop, demo).
-- Derived causal graph edges and critical-path attribution tables written by processor
-- and queried by query service.

CREATE TABLE IF NOT EXISTS clew.causal_edges
(
    tenant_id    LowCardinality(String),
    trace_id     String,
    from_span_id String,
    to_span_id   String,
    edge_type    LowCardinality(String),
    provenance   LowCardinality(String),
    received_at  DateTime64(9, 'UTC')
)
ENGINE = ReplacingMergeTree(received_at)
PARTITION BY toDate(received_at)
ORDER BY (tenant_id, trace_id, to_span_id, from_span_id, edge_type)
TTL toDateTime(received_at) + INTERVAL 30 DAY;

CREATE TABLE IF NOT EXISTS clew.trace_attribution
(
    tenant_id            LowCardinality(String),
    trace_id             String,
    critical_duration_ns UInt64,
    critical_path        Array(String),
    agent_names          Array(LowCardinality(String)),
    agent_duration_ns    Array(UInt64),
    computed_at          DateTime64(9, 'UTC')
)
ENGINE = ReplacingMergeTree(computed_at)
PARTITION BY toDate(computed_at)
ORDER BY (tenant_id, trace_id)
TTL toDateTime(computed_at) + INTERVAL 30 DAY;
