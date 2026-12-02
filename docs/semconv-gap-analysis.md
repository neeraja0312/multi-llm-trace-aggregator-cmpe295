# OTel GenAI semconv: what it can't say about agents

Sprint S1 deliverable · Owner: Saransh (S1 Surface, Release & Standards) · Sources: workbook ch. 1, RQ1 and RQ6.

## Short answer

OTel GenAI can describe an agent run as a **tree**. Real agent runs are not trees.
Four things are missing: fan-in, retry lineage, reflection loops, decision events.
Plus one identity problem: nothing names a single **run** of an agent.

## What OTel GenAI already has

Pinned to `open-telemetry/semantic-conventions-genai` by commit hash. The repo has no tags yet
(moved there in v1.42.0, June 2026). Everything below is at **Development** stability.

| Have | Attribute or span |
|---|---|
| Agent spans | `create_agent`, `invoke_agent` (split into CLIENT and INTERNAL in v1.41), `invoke_workflow` |
| Planning | `plan` |
| Tools | `execute_tool`, `gen_ai.tool.name` |
| Model calls | `chat`, token counts (`gen_ai.usage.input_tokens`, renamed from `prompt_tokens` in v1.27) |
| Agent identity | `gen_ai.agent.name`, `gen_ai.agent.id` |
| Provider | `gen_ai.provider.name` (renamed from `gen_ai.system` in v1.37) |

The churn matters: three renames in a year. Our extension must not depend on any
GenAI attribute staying put. It only reads `gen_ai.operation.name` and `gen_ai.agent.name`.

## What's missing

| Gap | Real example | Why a parent id can't carry it | Our fix (contract 1) |
|---|---|---|---|
| **Fan-in** | Planner waits on three researchers, then summarizes | A span has one parent. The summary has three causes. | `fan_in` link per branch |
| **Retry lineage** | Tool call times out, gets retried twice | Retries are siblings. Nothing says "B is another try of A". | `retry` link + `clew.causal.attempt` |
| **Reflection loops** | Writer → critic → writer, three rounds | Each round is a new span. Nothing ties round 3 to round 2's critique. | `data_dep` link + `clew.causal.loop.id` / `.iteration` |
| **Decision events** | Router picks "billing" over "tech" with 0.92 confidence | No standard place for what was picked, from what, how sure | `clew.decision` span event |
| **Handoff** | Triage hands the user to billing and stops | Billing isn't triage's child; triage is done | `handoff` link |
| **Run identity** | Same agent runs twice in parallel | `gen_ai.agent.id` names the agent, not the run. Both runs look the same. | `clew.agent.instance_id` |

## Why span links, not new span kinds

- Links already exist in every OTel SDK and every OTLP backend. No new proto fields.
- A backend that ignores `clew.*` still shows a valid tree. Nothing breaks.
- Links can point at any span in the trace, so one span can have many causes.

## A claim to push back on

Some vendor docs say "OTel traces are DAGs by definition" (Comet, 2026).
True only in a weak sense. Parent and link edges exist, but they carry:

- no edge type (is this link a retry? a merge? unrelated?),
- no ordering (which of two siblings came first, causally?),
- no completeness signal (is this trace done?).

So the graph is there, but you can't reason about it. That's the gap.

## What we deliberately left out of v0.1

| Left out | Why |
|---|---|
| Completeness / "trace done" signal | Needs the watermark design (Vandan, sprint S2–S3) first |
| Cross-trace causality | Links across traces stay plain links. Rare in agent runs; revisit in v0.2 |
| Bounded clock encoding | `clew.causal.clock` is a plain list for now. The bounded form comes from the M4 tradeoff curve |
| Human-in-the-loop gates | Could be a `decision` with `type=human_approval`. Waiting for a real use case |

## Plan for the SIG

| When | What |
|---|---|
| Oct | v0.1 frozen (this), SDK emitting it, conformance kit v0 |
| Nov | Proposal filed with the OTel GenAI SIG. Not January: review takes 5–6 months |
| Jan | Answer SIG feedback, v0.2 |
| Feb | Reference prototype (TS SDK 0.1 + Python SDK) carries it through formal review |
