# Contract 1 — `clew.causal.*` semantic conventions

Status: **v0.1, frozen** · Owner: Saransh (Release & Standards) · Changes need two approvals.
Machine-readable form: [`attributes.json`](attributes.json).
Examples: [`golden/`](golden/). Checked by the conformance kit (`python -m clew.conformance`).

## What this is

An add-on to the OpenTelemetry GenAI conventions. It does not replace anything.

- OTel GenAI already says how to name agent spans: `invoke_agent`, `execute_tool`, `create_agent`, `plan`.
- OTel GenAI already gives every span one parent.
- What it can't say: a span with **more than one** cause. Fan-in, retries,
  reflection loops, handoffs, and the decisions behind them.
  See [docs/semconv-gap-analysis.md](../../docs/semconv-gap-analysis.md).

Rule of thumb: everything here rides on **span attributes, span links and span
events**. A backend that ignores `clew.*` still gets a valid OTel GenAI trace.

## Span attributes

| Attribute | Type | Required | Meaning |
|---|---|---|---|
| `clew.agent.instance_id` | string | Yes, on every span inside an agent | One id per agent **invocation**. Two parallel runs of the same agent get different ids. |
| `clew.causal.clock` | string | Recommended | Vector clock when the span started. Format `id:n,id:n`, keys are instance ids, sorted. |
| `clew.causal.attempt` | int ≥ 0 | When retrying | 0 for the first try, 1 for the first retry, and so on. |
| `clew.causal.loop.id` | string | In a loop | Same value for every iteration of one reflection loop. |
| `clew.causal.loop.iteration` | int ≥ 0 | In a loop | Which round of the loop this span belongs to. |

Why `instance_id` and not `gen_ai.agent.id`:
`gen_ai.agent.id` names the agent **definition** (same for every run).
We need the **run**. The 273 system keyed causality by agent name, so two parallel
runs of one agent collided. This attribute is the fix.

## Link attributes

A span link with this attribute is a causal edge from the linked span to this span.

| Attribute | Type | Values |
|---|---|---|
| `clew.causal.edge_type` | string enum | `invoke`, `handoff`, `data_dep`, `retry`, `fan_in` |

| Value | Use it when |
|---|---|
| `invoke` | A started B and waits for it. Normally you don't need a link; the parent id says it. |
| `handoff` | A passed control to B and stopped. B is not A's child. |
| `data_dep` | B used the output of exactly one earlier span that is not its parent. |
| `retry` | B is another attempt at the work A failed at. Link B → the attempt before it. |
| `fan_in` | B waited on two or more parallel branches. One link per branch. |

Only links inside the same trace are causal edges. Cross-trace links are left alone.

## Span event: `clew.decision`

Record a decision on the span that made it.

| Attribute | Type | Required | Meaning |
|---|---|---|---|
| `clew.decision.type` | string | Yes | What kind: `route`, `tool_choice`, `plan`, `stop`, `handoff`, or your own |
| `clew.decision.selected` | string | Yes | What was picked |
| `clew.decision.candidates` | string[] | No | What it picked from |
| `clew.decision.confidence` | double 0–1 | No | How sure it was |
| `clew.decision.rationale` | string | No | Why. Can contain model output, so it is **opt-in** in the SDK |

## Versioning

- `0.x`: may change between minor versions. Golden payloads updated in the same PR.
- `1.0`: planned for February (Contract 1 table, workbook §8.8).
- The SIG proposal (November) is written from this file.
