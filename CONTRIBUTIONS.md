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

### Shared

Repo layout, `go.mod`, `docker-compose.yml`, `Makefile`, `build/go.Dockerfile`, README.
