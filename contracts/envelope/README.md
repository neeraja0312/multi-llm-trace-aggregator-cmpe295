# Contract 3 — Internal envelope and topic layout

Status: **v1, frozen** · Owner at freeze: Neeraja · Changes need two approvals.

## Envelope

Schema: [`clew/envelope/v1/envelope.proto`](clew/envelope/v1/envelope.proto).
Generated Go code: `contracts/gen/go/envelopev1` (run `make proto`, never edit by hand).

One envelope holds the spans of **one trace** from **one ingest request**.

## Topics

| Topic | Key | Value | Partitions (dev / load test) | Retention |
|---|---|---|---|---|
| `clew.spans.v1` | trace_id as 32-char lowercase hex | `Envelope` protobuf | 6 / 48 | 24 h |
| `clew.spans.dlq.v1` | same | raw record + error header | 1 / 6 | 7 d |

Why keyed by trace_id:

- All spans of a trace land on one partition.
- So one processor owns a trace's state. No cross-pod coordination.

Known problem: one huge agent loop makes one hot partition.
The fix (sub-key by trace_id + subtree prefix) is planned for M6. Until then,
the load generator measures it so we know how bad it is.

## Record headers

| Header | Value | Why |
|---|---|---|
| `clew-schema` | `envelope.v1` | Lets a consumer reject a record before decoding it |
| `clew-tenant` | tenant id | Lets tools like `rpk` filter by tenant without decoding |

## Producer settings (receiver)

| Setting | Value | Why |
|---|---|---|
| acks | all | Ack to the client only after the replicated write |
| idempotent producer | on | No duplicate records from producer retries |
| compression | zstd (configurable) | OTLP compresses well; less network and disk |
| linger | 5 ms | Batches small requests together |

## Delivery guarantee

At-least-once. A processor can see the same envelope twice after a crash.
The ClickHouse table dedups on `(tenant_id, trace_id, span_id)`, see contract 5.
