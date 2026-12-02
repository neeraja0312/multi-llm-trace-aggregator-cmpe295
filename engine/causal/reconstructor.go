package causal

import "time"

// Contract 4: the Reconstructor library interface.
// Owner at freeze: Vandan. Changes need two approvals.
//
// Rules for implementations:
//   - Pure. No I/O, no clocks, no goroutines, no globals. Same input, same output.
//   - State in, state out. The processor stores TraceState (in Pebble, sprint S4),
//     so every field must survive a JSON round trip.
//   - Any arrival order of the same spans must end in the same graph.
//     Property tests check this.
type Reconstructor interface {
	// Apply adds one span to a trace. It returns what changed.
	Apply(state *TraceState, span Span) (*TraceState, []Emit)
	// OnTimer is called when the watermark moves. It can emit edges it was
	// holding back, and seal the trace when it has gone quiet.
	OnTimer(state *TraceState, watermark time.Time) (*TraceState, []Emit)
}

// TraceState is everything a Reconstructor keeps for one trace.
type TraceState struct {
	TenantID string          `json:"tenant_id"`
	TraceID  string          `json:"trace_id"`
	Spans    map[string]Span `json:"spans"`
	// Pending holds spans whose parent has not arrived yet, keyed by the missing parent id.
	Pending map[string][]string `json:"pending"`
	// LastArrival is the ingestion time of the newest span. Sealing is based on it.
	LastArrival time.Time `json:"last_arrival"`
	// Arrival is set by the processor before Apply: the envelope's received time.
	Arrival time.Time `json:"-"`
	Sealed  bool      `json:"sealed"`
}

func NewTraceState(tenant, trace string) *TraceState {
	return &TraceState{TenantID: tenant, TraceID: trace, Spans: map[string]Span{}, Pending: map[string][]string{}}
}

type EmitKind string

const (
	EmitNode   EmitKind = "node"   // a span joined the graph
	EmitEdge   EmitKind = "edge"   // a new edge
	EmitSealed EmitKind = "sealed" // no more changes expected for this trace
)

type Emit struct {
	Kind   EmitKind `json:"kind"`
	SpanID string   `json:"span_id,omitempty"`
	Edge   *Edge    `json:"edge,omitempty"`
}

// FakeReconstructor ships with the contract so the processor and query work
// can start before the real one exists. It only follows parent_span_id:
// no clocks, no fan-in, no typed links. Every edge is Invoke.
//
// It does handle out-of-order arrival: a child that shows up before its
// parent waits in Pending until the parent comes.
type FakeReconstructor struct {
	// IdleSeal: seal a trace once the watermark is this far past its last span.
	IdleSeal time.Duration
}

func (f FakeReconstructor) Apply(st *TraceState, s Span) (*TraceState, []Emit) {
	if st.Sealed {
		return st, nil // late span after seal; the late-span repair path is M3+
	}
	if _, dup := st.Spans[s.SpanID]; dup {
		return st, nil
	}
	st.Spans[s.SpanID] = s
	if st.Arrival.After(st.LastArrival) {
		st.LastArrival = st.Arrival
	}
	emits := []Emit{{Kind: EmitNode, SpanID: s.SpanID}}

	if p := s.ParentSpanID; p != "" {
		if _, ok := st.Spans[p]; ok {
			emits = append(emits, edgeEmit(p, s.SpanID))
		} else {
			st.Pending[p] = append(st.Pending[p], s.SpanID)
		}
	}
	// This span may be the parent some earlier children were waiting for.
	for _, child := range st.Pending[s.SpanID] {
		emits = append(emits, edgeEmit(s.SpanID, child))
	}
	delete(st.Pending, s.SpanID)
	return st, emits
}

func (f FakeReconstructor) OnTimer(st *TraceState, wm time.Time) (*TraceState, []Emit) {
	idle := f.IdleSeal
	if idle <= 0 {
		idle = 30 * time.Second
	}
	if st.Sealed || st.LastArrival.IsZero() || wm.Sub(st.LastArrival) < idle {
		return st, nil
	}
	st.Sealed = true
	return st, []Emit{{Kind: EmitSealed}}
}

func edgeEmit(from, to string) Emit {
	return Emit{Kind: EmitEdge, Edge: &Edge{From: from, To: to, Type: Invoke, Provenance: Explicit}}
}
