# Clew

A trace backend for multi-agent LLM apps that rebuilds the causal graph **while spans stream in**,
and measures what that costs (the *reconstruction tax*).

CMPE 295A/B · San José State University · Saransh Soni, Vandan Shah, Neeraja Buch, Kavan Thaker
Advisor: Prof. Bhargavi Trivedi

## Run it on your laptop

Needs Docker, Go 1.27, Python 3.10+, Node 20.

```bash
make up                                   # receiver, Redpanda, processor, ClickHouse, control plane, query, console
(cd sdk-python && python3 -m venv .venv && .venv/bin/pip install -e '.[dev]')
make demo                                 # one skeleton span + 5 fake multi-agent runs
open http://localhost:5173                # the console (DAG, waterfall, critical-path attribution)
make blast                                # 20k spans/s raw ingest test
make load && make gate                    # realistic agent traces, then check Contract 10 thresholds
make down                                 # stop and wipe
```

Dev API keys (local only): `dev-key` → tenant `dev`, `acme-key` → tenant `acme`. Admin root key: `dev-root-key` (control plane on :8090).

```bash
make test-pg                              # Postgres-backed control plane tests
make isolation                            # tenant-isolation fuzz suite against the running stack (Gate 04)
make up-monitoring                        # adds Grafana (:3000) and Prometheus (:9091)
```

## How it fits together

```
your agent app ── OTLP ──► receiver (Go) ──► Redpanda ──► processor (Go) ──► ClickHouse ──► query (Go) ──► console (React)
  clew SDK                  auth, rate limit,  clew.spans.v1   Pebble state,     clew.spans          /v1/traces     DAG, waterfall,
                            policy, split by   keyed by trace  watermark batch   clew.causal_edges   /causal-edges  critical-path
                            trace                              reconstruction    clew.trace_attribution /attribution attribution
```

The engine (`engine/causal` + `engine/attribution`) is a pure Go library. `CLEW_RECONSTRUCT=off make up` runs the pipeline with graph/attribution work off as the baseline for the reconstruction tax.

## Layout

| Folder | What | Language |
|---|---|---|
| `contracts/` | The 10 integration contracts. Changes need two approvals. | proto, OpenAPI, SQL, Markdown |
| `sdk-python/` | Python SDK, conformance kit | Python |
| `receiver/` | OTLP gRPC + HTTP front door | Go |
| `processor/` | Stream processor: Pebble state, watermark batch reconstruction | Go |
| `engine/` | Causal model, antichain inference, critical-path attribution, scenarios | Go |
| `query/` | Query API & tenant-isolation fuzz suite | Go |
| `controlplane/` | Control plane: tenants, hashed keys, quotas, audit log (Postgres); client; fake | Go |
| `policy/` | Policy engine: redaction, head sampling, retention tiers | Go |
| `console/` | Web UI (trace list, causal DAG, waterfall, attribution) | React + TS |
| `bench/` | Workload generator, result contract, CI gate | Go |
| `infra/terraform/` | GCP: VPC, GKE, registry, SQL, secrets, budgets | Terraform |
| `deploy/` | k8s manifests, ClickHouse 2×2 test cluster, Prometheus & Grafana | YAML |
| `docs/` | ADRs, causal model, attribution, gap analysis, subsystem handoff docs | Markdown |

## Contracts

| # | Contract | Where | Status |
|---|---|---|---|
| 1 | `clew.causal.*` semconv | `contracts/semconv/` | v0.1 frozen |
| 2 | OTLP ingest | the OTel spec | day 1 |
| 3 | Envelope + topics | `contracts/envelope/` | v1 frozen |
| 4 | Reconstructor interface | `engine/causal/reconstructor.go` | frozen |
| 5 | ClickHouse schema | `contracts/schema/` | v1, migration 0002 (edges & attribution) |
| 6 | Query API | `contracts/query/openapi.yaml` | v1 |
| 7 | Control plane | `contracts/controlplane/` | v1 frozen; real service in `controlplane/service` |
| 8 | Policy schema | `contracts/policy/` | v1; enforced at ingest |
| 9 | Telemetry | `contracts/telemetry.md` | v1 frozen |
| 10 | Benchmark result | `contracts/bench/` | v1 (`clew.bench.v1`), CI gate in `bench/gate` |

## Rules

- PRs only. CI must pass. No direct pushes to `main`.
- Changing anything in `contracts/` needs two approvals.
- Every block ends with an updated `docs/subsystems/<S>.md` and `CONTRIBUTIONS.md`.
