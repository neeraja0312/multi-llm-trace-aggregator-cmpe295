-- Contract 5, migration 0001. Single-node profile (laptop, demo).
-- Owner at freeze: Neeraja. Never edit an applied migration; add a new one.

CREATE DATABASE IF NOT EXISTS clew;

CREATE TABLE IF NOT EXISTS clew.spans
(
    tenant_id          LowCardinality(String),
    trace_id           String,                    -- 32-char lowercase hex
    span_id            String,                    -- 16-char lowercase hex
    parent_span_id     String,                    -- '' for roots
    name               String,
    kind               LowCardinality(String),    -- OTLP SpanKind without the prefix
    service_name       LowCardinality(String),
    agent_name         LowCardinality(String),    -- gen_ai.agent.name, '' if absent
    agent_instance_id  String,                    -- clew.agent.instance_id, '' if absent
    operation          LowCardinality(String),    -- gen_ai.operation.name, '' if absent
    start_time         DateTime64(9, 'UTC'),
    end_time           DateTime64(9, 'UTC'),
    duration_ns        UInt64,
    status_code        LowCardinality(String),    -- UNSET | OK | ERROR
    status_message     String,
    attributes         Map(String, String),       -- every span attribute, stringified
    resource           Map(String, String),
    link_trace_ids     Array(String),
    link_span_ids      Array(String),
    link_edge_types    Array(LowCardinality(String)), -- clew.causal.edge_type, '' if absent
    events_json        String,                    -- span events (decisions live here), JSON array
    received_at        DateTime64(9, 'UTC'),      -- from the envelope
    batch_id           String,

    INDEX idx_agent agent_name TYPE set(1000) GRANULARITY 4,
    INDEX idx_status status_code TYPE set(3) GRANULARITY 4
)
ENGINE = ReplacingMergeTree(received_at)
PARTITION BY toDate(start_time)
ORDER BY (tenant_id, trace_id, span_id)
TTL toDateTime(start_time) + INTERVAL 30 DAY;
