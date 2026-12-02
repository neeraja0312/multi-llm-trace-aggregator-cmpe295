-- Contract 5, migration 0002. Cluster profile: 2 shards x 2 replicas.
-- Same columns as single/0002_causal_tables.sql. Keep the two files in sync.

CREATE TABLE IF NOT EXISTS clew.causal_edges_local ON CLUSTER clew
(
    tenant_id    LowCardinality(String),
    trace_id     String,
    from_span_id String,
    to_span_id   String,
    edge_type    LowCardinality(String),
    provenance   LowCardinality(String),
    received_at  DateTime64(9, 'UTC')
)
ENGINE = ReplicatedReplacingMergeTree('/clickhouse/tables/{shard}/clew/causal_edges_local', '{replica}', received_at)
PARTITION BY toDate(received_at)
ORDER BY (tenant_id, trace_id, to_span_id, from_span_id, edge_type)
TTL toDateTime(received_at) + INTERVAL 30 DAY;

CREATE TABLE IF NOT EXISTS clew.causal_edges ON CLUSTER clew AS clew.causal_edges_local
ENGINE = Distributed(clew, clew, causal_edges_local, cityHash64(tenant_id, trace_id));

CREATE TABLE IF NOT EXISTS clew.trace_attribution_local ON CLUSTER clew
(
    tenant_id            LowCardinality(String),
    trace_id             String,
    critical_duration_ns UInt64,
    critical_path        Array(String),
    agent_names          Array(LowCardinality(String)),
    agent_duration_ns    Array(UInt64),
    computed_at          DateTime64(9, 'UTC')
)
ENGINE = ReplicatedReplacingMergeTree('/clickhouse/tables/{shard}/clew/trace_attribution_local', '{replica}', computed_at)
PARTITION BY toDate(computed_at)
ORDER BY (tenant_id, trace_id)
TTL toDateTime(computed_at) + INTERVAL 30 DAY;

CREATE TABLE IF NOT EXISTS clew.trace_attribution ON CLUSTER clew AS clew.trace_attribution_local
ENGINE = Distributed(clew, clew, trace_attribution_local, cityHash64(tenant_id, trace_id));
