# Clew

A trace backend for multi-agent LLM apps that rebuilds the causal graph **while spans stream in**,
and measures what that costs (the *reconstruction tax*).

CMPE 295A/B · San José State University · Saransh Soni, Vandan Shah, Neeraja Buch, Kavan Thaker
Advisor: Prof. Bhargavi Trivedi

## Run it on your laptop

Needs Docker, Go 1.27, Python 3.10+, Node 20.

```bash
make up                                   # receiver, Redpanda, processor, ClickHouse, query, console
(cd sdk-python && python3 -m venv .venv && .venv/bin/pip install -e '.[dev]')
make demo                                 # one skeleton span + 5 fake multi-agent runs
open http://localhost:5173                # the console
make blast                                # 20k spans/s load test
make down                                 # stop and wipe
```

Dev API keys (local only): `dev-key` → tenant `dev`, `acme-key` → tenant `acme`.

## How it fits together

```
your agent app ── OTLP ──► receiver (Go) ──► Redpanda ──► processor (Go) ──► ClickHouse ──► query (Go) ──► console (React)
  clew SDK                  auth, rate limit,  clew.spans.v1   skeleton: write   clew.spans     /v1/traces
                            backpressure,      keyed by trace  rows, commit      (contract 5)   (contract 6)
                            split by trace                     after write
```

The engine (`engine/causal`) is a pure Go library. The processor will call it in sprint S4.

## Layout

| Folder | What | Language |
|---|---|---|
| `contracts/` | The 10 integration contracts. Changes need two approvals. | proto, OpenAPI, SQL, Markdown |
| `sdk-python/` | Python SDK, conformance kit | Python |
| `receiver/` | OTLP gRPC + HTTP front door | Go |
| `processor/` | Stream processor (skeleton: Redpanda → ClickHouse) | Go |
| `engine/` | Causal model, parent inference, ground-truth scenarios | Go |
| `query/` | Query API | Go |
| `controlplane/` | Control-plane fake + client (real service: S3) | Go |
| `console/` | Web UI | React + TS |
| `bench/` | Load tools | Go |
| `infra/terraform/` | GCP: VPC, GKE, registry, SQL, secrets, budgets | Terraform |
| `deploy/` | k8s manifests, ClickHouse 2×2 test cluster | YAML |
| `docs/` | ADRs, causal model, gap analysis, subsystem handoff docs | Markdown |

## Contracts

| # | Contract | Where | Status |
|---|---|---|---|
| 1 | `clew.causal.*` semconv | `contracts/semconv/` | v0.1 frozen |
| 2 | OTLP ingest | the OTel spec | day 1 |
| 3 | Envelope + topics | `contracts/envelope/` | v1 frozen |
| 4 | Reconstructor interface | `engine/causal/reconstructor.go` | frozen |
| 5 | ClickHouse schema | `contracts/schema/` | v1 |
| 6 | Query API | `contracts/query/openapi.yaml` | draft, freezes end Oct |
| 7 | Control plane | `contracts/controlplane/` | v1 frozen |
| 8 | Policy schema | — | due end Oct |
| 9 | Telemetry | `contracts/telemetry.md` | v1 frozen |
| 10 | Benchmark result | — | draft (`clew.bench.v0` in otlpblast), due end Oct |

## Rules

- PRs only. CI must pass. No direct pushes to `main`.
- Changing anything in `contracts/` needs two approvals.
- Every block ends with an updated `docs/subsystems/<S>.md` and `CONTRIBUTIONS.md`.
