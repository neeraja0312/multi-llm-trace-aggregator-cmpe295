# ADR 0003: Key causal identity by agent instance, not agent name

Status: Accepted · Date: 2026-10-14 · Owner: Saransh (S1) · Reviewers: Vandan (S3)

## Problem

The 273 SDK keyed the vector clock by agent name (`sdk/core.py:334`).
Run the same agent twice in parallel and both runs tick the same counter.
Their clocks come out identical, so the engine can't tell them apart.

When a parent id is missing, the engine then picks parents from the **wrong branch**.

## Decision

- Every `agent()` call gets a new random `clew.agent.instance_id` (16 hex chars).
- Vector clocks are keyed by instance id.
- `gen_ai.agent.name` stays as the human-readable name. It is no longer used for causality.
- When work is handed to another thread, the SDK records the caller's clock **at hand-off**,
  not when the thread starts. Otherwise two parallel children can look sequential.

## Evidence

`engine/scenarios` `TestPerNameClocksInventEdgesPerInstanceDoNot`, same-agent fan-out, all parent ids dropped:

| Keying | Precision of inferred parents |
|---|---|
| By agent name (273) | 0.667 — one in three inferred parents is wrong |
| By instance (Clew) | 1.000 |

`sdk-python/tests/test_causal.py::test_same_agent_in_parallel_gets_different_instances`
forces the hand-off case (one-thread pool) and checks the two runs stay concurrent.

## Cost

- Clocks grow with the number of instances in a trace, not the number of agent names.
  A 50-way fan-out means 50+ entries. The bounded encoding (M1 design, M4 tradeoff curve) is the fix.
- asyncio: tasks copy context at creation, but we can't hook that moment.
  A child task reads the caller's clock when it first opens an agent. Known gap; fix in S3.
