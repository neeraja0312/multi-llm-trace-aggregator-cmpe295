# Contributions

Updated at the end of every block. This file feeds the per-person contribution matrix in May.

## Block 1 (Sep–Oct 2026), sprints S0–S2

### Saransh — S1 Surface · Release & Standards

| Sprint | Work | Files |
|---|---|---|
| S0 | Python SDK emits a hardcoded OTLP span; console page renders the queried rows | `sdk-python/examples/skeleton_span.py`, `console/` |
| S1 | OTel GenAI gap analysis; `clew.causal.*` v0.1 on span links; contract 1 frozen; conformance kit v0 | `docs/semconv-gap-analysis.md`, `contracts/semconv/`, `sdk-python/clew/conformance.py` |
| S2 | SDK emitting real OTLP; causal identity per agent instance (fixes the 273 per-name clock bug); decision events | `sdk-python/clew/`, `docs/adr/0003-*` |

### Vandan — S3 Engine · Correctness

| Sprint | Work | Files |
|---|---|---|
| S0 | Stub processor (Redpanda → ClickHouse, commit after write); query endpoint | `processor/`, `query/` |
| S1 | Edge types formalized (invoke, handoff, data_dep, retry, fan_in); contract 4 frozen with a fake | `docs/causal-model.md`, `engine/causal/reconstructor.go` |
| S2 | Antichain parent inference ported to Go, matched against the 273 Python oracle; ground-truth fault-injection library; Query API draft (contract 6) | `engine/`, `contracts/query/` |

### Neeraja — S2 Data Plane · Build & Quality

| Sprint | Work | Files |
|---|---|---|
| S0 | Go OTLP receiver produces to Redpanda keyed by trace_id | `receiver/` |
| S1 | Redpanda vs Kafka vs Pub/Sub ADR; envelope + topic layout (contract 3) | `docs/adr/0001-*`, `docs/adr/0002-*`, `contracts/envelope/` |
| S2 | Batching, zstd compression, backpressure, per-tenant rate limits; ClickHouse schema (contract 5) and 2×2 cluster; ingest load tool | `receiver/internal/ingest/`, `contracts/schema/`, `deploy/clickhouse-cluster/`, `bench/otlpblast/` |

### Kavan — S4 Platform · Ops & Cost

| Sprint | Work | Files |
|---|---|---|
| S0 | CI pipeline building and deploying the skeleton | `.github/workflows/ci.yml` |
| S1 | Full CI (lint → test → build → push → deploy); control-plane contract 7 with fake and client; telemetry contract 9 | `.github/workflows/`, `contracts/controlplane/`, `controlplane/`, `contracts/telemetry.md` |
| S2 | Terraform: VPC, GKE Standard + Local SSD pool, Artifact Registry, Secret Manager, GCS, Cloud SQL, WIF, budget alerts; k8s manifests | `infra/terraform/`, `deploy/k8s/`, `docs/adr/0004-*` |

## Block 2 (Nov–Dec 2026), sprints S3–S5

### Saransh — S4 Platform (handoff from Kavan)

| Sprint | Work | Files |
|---|---|---|
| S3 | Policy schema (contract 8), Go redaction/sampling/retention policy engine, default policy | `contracts/policy/`, `policy/`, `deploy/policy/` |
| S4 | Postgres-backed control plane service (hashed keys, grace rotation, quotas, audit log); Prometheus & Grafana monitoring stack; S1 handoff doc | `controlplane/service/`, `controlplane/cmd/controlplane/`, `deploy/monitoring/`, `docs/subsystems/S1.md` |
| S5 | `TenantQuota` client support, k8s & Terraform secrets wiring for real control plane and policy ConfigMaps | `controlplane/client/`, `deploy/k8s/`, `infra/terraform/services.tf`, `contracts/telemetry.md` |

### Vandan — S1 Surface (handoff from Saransh)

| Sprint | Work | Files |
|---|---|---|
| S3–S5 | Dependency-free causal DAG, trace layout engine, and event-time waterfall components; S3 Engine handoff doc | `console/src/trace/`, `docs/subsystems/S3.md` |

### Kavan — S2 Data Plane (handoff from Neeraja)

| Sprint | Work | Files |
|---|---|---|
| S3–S5 | Workload generator (`tracegen`, `loadgen`), benchmark result contract (contract 10) & CI gate (`bench/gate`); CI GCP guard; S4 Platform handoff doc | `bench/`, `contracts/bench/`, `docs/workload-generator.md`, `docs/subsystems/S4.md`, `.github/workflows/ci.yml` |

### Neeraja — S3 Engine & Pipeline Completion (handoff from Vandan)

| Sprint | Work | Files |
|---|---|---|
| S3–S5 | Receiver auth/quota/policy enforcement; Pebble state & watermark-driven batch reconstruction in processor; critical-path attribution; tenant-scoped Query API edges/attribution; S2 Data Plane handoff doc | `receiver/`, `processor/`, `engine/attribution/`, `query/`, `contracts/query/`, `docs/attribution.md`, `docs/reconstruction-tax.md`, `docs/subsystems/S2.md` |

### Shared

Full-stack integration (`docker-compose.yml`, `Makefile`, ClickHouse `0002_causal_tables.sql`, `console/` Bearer auth + DAG/Waterfall/Attribution UI, `query/isolation/` Gate 04 fuzz suite, CI `stack` job, `README.md`, `docs/tracker/`).
