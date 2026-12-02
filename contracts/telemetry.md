# Contract 9 — Telemetry conventions

Status: **v1, frozen** · Owner at freeze: Kavan (Ops & Cost) · Changes need two approvals.

Every Clew service exposes Prometheus metrics on its ops port at `/metrics`, plus `/healthz` (alive) and `/readyz` (dependencies reachable).

## Names

`clew_<service>_<thing>_<unit>`

- `<service>`: `receiver`, `processor`, `query`, `controlplane`, `controlplane_client`.
- Units in the name: `_seconds`, `_bytes`, `_total` for counters. Never milliseconds.
- Histograms for latency. Never pre-computed percentiles.

## Labels

| Label | When | Rule |
|---|---|---|
| `tenant_id` | Any per-tenant count | Required on per-tenant metrics. This is what cost and quota dashboards group by. |
| `protocol` | Receiver | `grpc` or `http` |
| `reason` | Rejections and drops | Short snake_case word, fixed list in code |
| `code` | Request counts | gRPC code name or HTTP status |

Never put trace ids, span ids, or API keys in a label. Unbounded labels kill Prometheus.

## Metrics that exist today

| Metric | Type | Labels |
|---|---|---|
| `clew_receiver_spans_accepted_total` | counter | tenant_id, protocol |
| `clew_receiver_spans_rejected_total` | counter | tenant_id, reason (`unauthenticated`, `rate_limited`, `overloaded`, `too_large`, `bad_trace_id`, `produce_failed`) |
| `clew_receiver_spans_sampled_out_total` | counter | tenant_id |
| `clew_receiver_redactions_total` | counter | tenant_id, rule (`drop`, `mask`, `hash`, or a pattern name) |
| `clew_receiver_inflight_bytes` | gauge | — |
| `clew_receiver_ack_latency_seconds` | histogram | protocol |
| `clew_receiver_requests_total` | counter | protocol, code |
| `clew_processor_info` | gauge (always 1) | reconstruct (`streaming`, `off`) |
| `clew_processor_spans_read_total` | counter | — |
| `clew_processor_spans_written_total` | counter | — |
| `clew_processor_spans_deduped_total` | counter | — |
| `clew_processor_edge_rows_written_total` | counter | — |
| `clew_processor_edge_rewrites_total` | counter | — |
| `clew_processor_traces_sealed_total` | counter | — |
| `clew_processor_late_spans_total` | counter | — |
| `clew_processor_traces_restored_total` | counter | — |
| `clew_processor_traces_forgotten_total` | counter | — |
| `clew_processor_forced_seals_total` | counter | — |
| `clew_processor_clock_errors_total` | counter | — |
| `clew_processor_irregular_traces_total` | counter | — |
| `clew_processor_overflow_spans_total` | counter | — |
| `clew_processor_reconstruct_seconds_total` | counter | — (time inside the reconstructor; divide by spans read for cost per span) |
| `clew_processor_open_traces` | gauge | — |
| `clew_processor_retained_traces` | gauge | — |
| `clew_processor_records_dropped_total` | counter | reason |
| `clew_processor_insert_duration_seconds` | histogram | — |
| `clew_processor_ingest_to_store_seconds` | histogram | — |
| `clew_processor_reconstruction_lag_seconds` | histogram | — (span accepted → its edges written; gate: p95 < 2 s) |
| `clew_query_request_duration_seconds` | histogram | route (`list`, `get`, `graph`), code |
| `clew_controlplane_verify_total` | counter | result (`valid`, `invalid`, `error`) |
| `clew_controlplane_verify_duration_seconds` | histogram | — |
| `clew_controlplane_admin_requests_total` | counter | code |
| `clew_controlplane_client_stale_hits_total` | counter | — |
| `clew_controlplane_client_errors_total` | counter | — |

## Logs

JSON to stdout (`log/slog` JSON handler). Required keys: `time`, `level`, `msg`. Add `tenant_id` and `trace_id` when known. Loki picks them up.

## Self-tracing (M8 dogfooding)

Clew's own spans use `service.name = clew-<service>` and are sent to a separate tenant, `clew-self`. They never mix with customer data.

## Dashboards and alerts

- `deploy/monitoring/grafana/dashboards/clew-overview.json`: one dashboard, built only from the metrics above.
- `deploy/monitoring/alerts.yml`: alert rules. Thresholds match `contracts/bench/thresholds.json`.
- Laptop: `make up-monitoring`, then Grafana on :3000 and Prometheus on :9091.

A metric renamed here must be renamed in both files in the same PR.
