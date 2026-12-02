# ADR 0001: Redpanda as the log backbone

Status: Accepted · Date: 2026-10-02 · Owner: Neeraja (S2 Data Plane) · Reviewers: Kavan (Ops & Cost)

## What we need from the log

| Need | Why |
|---|---|
| Durable, replicated writes (acks=all, RF=3) | The receiver acks the client only after this. It's our "zero loss" claim. |
| Per-key ordering | One trace on one partition, so one processor owns its state. |
| Consumer groups with manual offset commit | Commit only after ClickHouse has the rows. |
| > 150k records/s on a few brokers | 295B target. |
| Runs on GKE, and as one container on a laptop | Dev and demo profile. |

## Options

| | Redpanda | Apache Kafka (Strimzi) | Google Pub/Sub |
|---|---|---|---|
| Per-key ordering | Yes (partitions) | Yes (partitions) | Ordering keys, but no partition ownership. A trace can't pin to one consumer. |
| Ops on GKE | One binary, no ZooKeeper, no JVM | Operator + KRaft; JVM tuning | None (managed) |
| Laptop profile | One container, starts in seconds | Heavier | Emulator only |
| Kafka API | Yes. Same Go client (franz-go) | Yes | No |
| Latency | C++, thread-per-core; low tail latency | Good, more GC tail | Higher, not tunable |
| License | **BSL** (Community Edition) | Apache-2.0 | Proprietary service |
| Cost (3 brokers on GKE) | ≈ $665/month if left on | Similar or more (bigger nodes) | Per-message; cheap idle, costly at 150k/s |

## Decision

**Redpanda.** Simplest to run, Kafka API, best fit for the ordering model.

Pub/Sub is out: we need "this partition belongs to this processor" for per-trace state.

## Things we accept

- **License.** Redpanda Community is BSL, not open source. One sentence in the report says so.
  Swap path: Kafka via Strimzi. The code only uses the Kafka protocol through franz-go,
  so the swap is a deploy change, not a code change.
- **Cost.** The 3-broker cluster runs on a schedule, only for load tests (risk 6).
  Dev uses one broker.

## Revisit if

- The BSL terms change in a way that affects academic or open use.
- franz-go needs a Redpanda-only feature (it shouldn't).
