// Package causal is the Clew causal model: span identity, vector clocks,
// parent inference, and typed edges. Pure Go, no I/O.
//
// The rules are written up in docs/causal-model.md. Keep the two in sync.
package causal

// EdgeType is one of the five causal edge kinds. Wire values match the
// clew.causal.edge_type attribute in contract 1.
type EdgeType string

const (
	// Invoke: A started B and B runs under A. The normal OTel parent/child.
	Invoke EdgeType = "invoke"
	// Handoff: A gave control to B and stopped. B is not A's child.
	Handoff EdgeType = "handoff"
	// DataDep: B started after A's result was visible to it. One predecessor.
	DataDep EdgeType = "data_dep"
	// Retry: B is another attempt at the same work A failed at.
	Retry EdgeType = "retry"
	// FanIn: B waited on two or more concurrent branches. One edge per branch.
	FanIn EdgeType = "fan_in"
)

func (e EdgeType) Valid() bool {
	switch e {
	case Invoke, Handoff, DataDep, Retry, FanIn:
		return true
	}
	return false
}

// Link is a typed OTel span link. Only links inside the same trace become edges.
type Link struct {
	SpanID string
	Type   EdgeType // "" when the producer did not type it
}

// Span is the engine's view of one span. The processor builds it from OTLP.
type Span struct {
	SpanID        string
	ParentSpanID  string // "" for roots, or when the parent was lost
	AgentName     string // gen_ai.agent.name
	InstanceID    string // clew.agent.instance_id; one per agent invocation
	Clock         VectorClock
	StartUnixNano int64
	Links         []Link
	Attempt       int // clew.causal.attempt, 0 for the first try
}

// Resolution says how we got a span's parents. Same labels as the 273 system.
type Resolution string

const (
	ResExplicit          Resolution = "explicit"            // parent_span_id, and nothing else
	ResExplicitPlusFanIn Resolution = "explicit_plus_fanin" // parent_span_id + more from clocks
	ResInferred          Resolution = "inferred"            // parent_span_id missing; clocks only
	ResRoot              Resolution = "root"                // no parents at all
)

// ParentSet is the result of parent inference for one span.
type ParentSet struct {
	Parents    []string // explicit parent first (if any), then clock frontier order
	Resolution Resolution
	Inferred   bool     // true if any parent came from clocks with no parent_span_id
	Candidates []string // parents that came from clocks
}

// Provenance says whether an edge was stated by the producer or inferred by us.
type Provenance string

const (
	Explicit Provenance = "explicit"
	Inferred Provenance = "inferred"
)

type Edge struct {
	From       string
	To         string
	Type       EdgeType
	Provenance Provenance
}
