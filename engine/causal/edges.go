package causal

// DeriveEdges turns parent sets and typed links into typed edges.
// The rules, in order (docs/causal-model.md §3):
//
//  1. A typed link from the producer always wins. Its type is used as-is.
//  2. The explicit parent (parent_span_id) is Invoke.
//  3. Clock-inferred parents that are not the explicit parent:
//     - two or more of them: FanIn, one edge each (they are an antichain,
//     so they really were concurrent);
//     - exactly one, no parent_span_id, and this span is the first span of
//     its agent instance: Invoke (someone started it; the parent id was lost);
//     - exactly one otherwise: DataDep.
//
// Edges come out in span order, then parent order. No duplicates.
func DeriveEdges(spans []Span, parents map[string]ParentSet) []Edge {
	var edges []Edge
	for _, s := range dedup(spans) {
		ps, ok := parents[s.SpanID]
		if !ok {
			continue
		}
		linkType := map[string]EdgeType{}
		for _, l := range s.Links {
			if l.Type.Valid() && l.SpanID != s.SpanID {
				linkType[l.SpanID] = l.Type
			}
		}
		emitted := map[string]bool{}

		explicit := ""
		if ps.Resolution == ResExplicit || ps.Resolution == ResExplicitPlusFanIn {
			explicit = ps.Parents[0]
		}
		var inferred []string
		for _, p := range ps.Parents {
			if p != explicit {
				inferred = append(inferred, p)
			}
		}

		for _, p := range ps.Parents {
			e := Edge{From: p, To: s.SpanID}
			switch t, typed := linkType[p]; {
			case typed:
				e.Type, e.Provenance = t, Explicit
			case p == explicit:
				e.Type, e.Provenance = Invoke, Explicit
			case len(inferred) >= 2:
				e.Type, e.Provenance = FanIn, Inferred
			case explicit == "" && s.firstInInstance():
				e.Type, e.Provenance = Invoke, Inferred
			default:
				e.Type, e.Provenance = DataDep, Inferred
			}
			edges = append(edges, e)
			emitted[p] = true
		}

		// Typed links to spans that are not in the parent set still count.
		// Example: a retry of an attempt that is not on the clock frontier.
		for _, l := range s.Links {
			if t, ok := linkType[l.SpanID]; ok && !emitted[l.SpanID] {
				if _, known := parents[l.SpanID]; known {
					edges = append(edges, Edge{From: l.SpanID, To: s.SpanID, Type: t, Provenance: Explicit})
					emitted[l.SpanID] = true
				}
			}
		}
	}
	return edges
}

// firstInInstance is true for the span that opened its agent instance: its
// own counter is 1.
func (s Span) firstInInstance() bool {
	return s.InstanceID != "" && s.Clock[s.InstanceID] == 1
}

// Graph is a whole reconstructed trace.
type Graph struct {
	Parents map[string]ParentSet
	Edges   []Edge
}

// Reconstruct is the batch path: all spans in, whole graph out. It is the
// reference the streaming Reconstructor gets tested against.
func Reconstruct(spans []Span) Graph {
	ps := InferParents(spans)
	return Graph{Parents: ps, Edges: DeriveEdges(spans, ps)}
}
