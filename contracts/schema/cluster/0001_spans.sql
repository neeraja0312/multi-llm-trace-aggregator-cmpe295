-- Contract 5, migration 0001. Cluster profile: 2 shards x 2 replicas.
-- Same columns as single/0001_spans.sql. Keep the two files in sync.
--
-- spans_local is the real storage on each node.
-- spans is a Distributed table on top; everyone reads and writes through it.
-- Sharding key is the trace, so one trace lives on one shard.

CREATE DATABASE IF NOT EXISTS clew ON CLUSTER clew;

CREATE TABLE IF NOT EXISTS clew.spans_local ON CLUSTER clew
(
    tenant_id          LowCardinality(String),
    trace_id           String,
    span_id            String,
    parent_span_id     String,
    name               String,
    kind               LowCardinality(String),
    service_name       LowCardinality(String),
    agent_name         LowCardinality(String),
    agent_instance_id  String,
    operation          LowCardinality(String),
    start_time         DateTime64(9, 'UTC'),
    end_time           DateTime64(9, 'UTC'),
    duration_ns        UInt64,
    status_code        LowCardinality(String),
    status_message     String,
    attributes         Map(String, String),
    resource           Map(String, String),
    link_trace_ids     Array(String),
    link_span_ids      Array(String),
    link_edge_types    Array(LowCardinality(String)),
    events_json        String,
    received_at        DateTime64(9, 'UTC'),
    batch_id           String,

    INDEX idx_agent agent_name TYPE set(1000) GRANULARITY 4,
    INDEX idx_status status_code TYPE set(3) GRANULARITY 4
)
ENGINE = ReplicatedReplacingMergeTree('/clickhouse/tables/{shard}/clew/spans_local', '{replica}', received_at)
PARTITION BY toDate(start_time)
ORDER BY (tenant_id, trace_id, span_id)
TTL toDateTime(start_time) + INTERVAL 30 DAY;

CREATE TABLE IF NOT EXISTS clew.spans ON CLUSTER clew AS clew.spans_local
ENGINE = Distributed(clew, clew, spans_local, cityHash64(tenant_id, trace_id));
