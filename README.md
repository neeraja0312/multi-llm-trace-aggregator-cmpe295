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

## Verified Results (GCP `e2-standard-8`, `us-central1-a`)

Measured on a single 8-vCPU / 32 GB GCP Compute Engine VM running the full Docker Compose stack (`main` / PR #6):

| Check / Benchmark | Result |
|---|---|
| **Postgres Control Plane (`make test-pg`)** | Passed (`0.413s`) |
| **Gate 04 Tenant Isolation (`isolation-check`)** | `2` tenants, `2,066` requests, `0` violations, `0` unanswered |
| **Contract 10 CI Gate (`-rate 12000 -workers 32`)** | `359,996` acked, **`11,997.6 spans/s`**, `p95=7.75 ms`, `p99=9.43 ms`, `0` failed (`PASS`) |
| **Sustained Ingest (`-rate 50000 -workers 96`, `CLEW_RECONSTRUCT=batch`)** | `1,486,611` acked, **`49,544.6 spans/s`**, `p50=6.46 ms`, `p95=11.75 ms`, `p99=15.11 ms`, `0` failed |
| **Sustained Ingest (`-rate 50000 -workers 96`, `CLEW_RECONSTRUCT=off`)** | `1,499,974` acked, **`49,990.6 spans/s`**, `p50=7.29 ms`, `p95=13.25 ms`, `p99=16.64 ms`, `0` failed (`42,657 spans/s` ClickHouse drain) |
| **Controlled Processor A/B Tax (`-rate 20000 -duration 15s`)** | Processor drain: `19,236.9 spans/s` (`off`) vs. `1,377.5 spans/s` (`batch`) = **`92.8%` tax** ([details](docs/reconstruction-tax.md)) |

### Console Causal DAG & Critical-Path Attribution
![Clew Console Causal DAG and Critical-Path Attribution](docs/images/clew-console-dag.png)

### GCP Sustained Ingest & Ack Latency
![GCP Sustained Ingest Throughput](docs/images/gcp-throughput.png)
![GCP Ack Latency Percentiles](docs/images/gcp-latency.png)

### Controlled Processor Reconstruction Tax (A/B)
![GCP Controlled Reconstruction Tax](docs/images/gcp-reconstruction-tax.png)

### Live Grafana & Prometheus Monitoring
![Grafana Clew Overview Dashboard](docs/images/grafana-overview.png)
![Prometheus Alert Rules](docs/images/prometheus-alerts.png)

## Rules

- PRs only. CI must pass. No direct pushes to `main`.
- Changing anything in `contracts/` needs two approvals.
- Every block ends with an updated `docs/subsystems/<S>.md` and `CONTRIBUTIONS.md`.
