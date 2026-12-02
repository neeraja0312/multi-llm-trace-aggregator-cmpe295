# The Clew causal model

Sprint S1–S2 deliverable · Owner: Vandan (S3 Engine, Correctness) · Code: `engine/causal`.
If this doc and the code disagree, that's a bug. Fix both in one PR.

## 1. The idea in three lines

- Each span carries a **vector clock** keyed by agent **instance** (ADR 0003).
- Span A **happened before** span B when A's clock ≤ B's clock everywhere and < somewhere.
- B's **causal parents** are the spans right before it: the ones nothing else sits between.

That last set is an *antichain*: none of its members happened before another.
So if it has two or more members, they really ran in parallel. That's fan-in.

## 2. Parent inference (port of the 273 `dag.py`)

For each span S:

1. If `parent_span_id` points at a span we have, take it. Label `explicit`.
2. Otherwise take the clock frontier. Label `inferred`.
3. Even with an explicit parent, add frontier members that aren't it. Label `explicit_plus_fanin`.
4. No parents at all: `root`.

Frontier order (used for tie-breaks and to match the Python): bigger clock first, then later start, then span id.

The Go port must give **the same parent lists, in the same order**, as the Python.
`TestMatchesPythonOracle` checks 3,846 spans across 66 traces, including damaged ones.

One deliberate change: duplicate span ids are dropped first. The Python double-counted them.

## 3. Edge types

Five types. Wire values match `clew.causal.edge_type` (contract 1).

| Type | Means |
|---|---|
| `invoke` | A started B. Normal parent/child. |
| `handoff` | A gave control to B and stopped. |
| `data_dep` | B started after exactly one earlier span's result was visible to it. |
| `retry` | B is another try at A's work. |
| `fan_in` | B waited on two or more parallel branches. One edge per branch. |

How each edge gets its type, first rule that fits wins:

| # | Rule | Type | Provenance |
|---|---|---|---|
| 1 | The producer put a typed link on S pointing at P | the link's type | explicit |
| 2 | P is S's `parent_span_id` | `invoke` | explicit |
| 3 | Two or more clock-inferred parents | `fan_in` each | inferred |
| 4 | One clock-inferred parent, no `parent_span_id`, and S opened its instance (own counter = 1) | `invoke` (the parent id was lost) | inferred |
| 5 | One clock-inferred parent otherwise | `data_dep` | inferred |

Typed links to spans outside the parent set still become edges (e.g. a retry of an attempt
that isn't on the frontier).

Reflection loops are not a separate edge type. Round *k+1* has a `data_dep` edge from round *k*'s
critique, and the spans carry `clew.causal.loop.id` / `.iteration`.

## 4. What the numbers say today

From `go test -v ./engine/scenarios` on the ground-truth library (6 hand-written scenarios + 5 random, 641 spans):

| Input | Exact parent sets | Precision | Recall |
|---|---|---|---|
| Clean | 100% | 1.000 | 1.000 |
| Any arrival order, 20% duplicates | identical graph to clean | — | — |
| 30% of parent ids dropped | 78.6% | **1.000** | 0.879 |

How to read the last row: when a parent id is lost, inference can **miss** the real parent
(if something else sits between them causally). It never **invents** one. That's a test,
not a hope: `TestDroppedParentsNeverInventEdges`.

## 5. The ground-truth library (`engine/scenarios`)

- A `Builder` tells a story: who started whom, which step waited on which, who returned when.
- It records "happened before" as **plain sets of span ids**, and separately computes clocks.
- Truth comes from the sets. The engine only sees clocks. So a passing test means the clock logic is right,
  not that we computed the same thing twice.

Fault injectors: `Shuffle`, `DropParents`, `Duplicate`, `Late` (arrival times for the streaming tests in S3).

## 6. The Reconstructor contract (contract 4)

```go
type Reconstructor interface {
    Apply(state *TraceState, span Span) (*TraceState, []Emit)
    OnTimer(state *TraceState, watermark time.Time) (*TraceState, []Emit)
}
```

- Pure: no I/O, no clock reads, no goroutines.
- `TraceState` must survive a JSON round trip (it goes into Pebble in S4).
- Any arrival order of the same spans ends in the same graph.
- `FakeReconstructor` ships with it: follows `parent_span_id` only, handles children arriving before parents,
  seals a trace after it goes quiet. It lets the processor work start now.

## 7. Next (sprint S3)

- Streaming reconstructor: incremental, so a new span costs O(frontier), not O(trace²).
- The batch `causal.Reconstruct` is its oracle: same spans in, same graph out.
- Watermarks: ingestion-time anchor, event-time order inside a trace, idle-partition tolerance (spike 7).
