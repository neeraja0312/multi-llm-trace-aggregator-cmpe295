package causal

import "sort"

// InferParents is the Go port of engine/dag.py:reconstruct_dag from the 273
// system (vendored at engine/oracle/dag.py). It must give the same parent
// lists, in the same order. engine/causal/oracle_test.go checks that.
//
// For each span:
//  1. If parent_span_id points at a span we have, use it.
//  2. If not, use the causal frontier from vector clocks: every span that
//     happened before this one, minus any that another such span sits after.
//     That set is an antichain (no two members are ordered), so more than one
//     member means fan-in.
//  3. Even with an explicit parent, add the frontier members too. That is how
//     fan-in survives when the producer only set one parent.
//
// Cost is O(n^2) per span, O(n^3) per trace. That's fine for the batch oracle.
// The streaming reconstructor (sprint S3) must not call this per span.
//
// One change from the Python: duplicate span ids are dropped first (first one
// wins). The Python kept them in its loop and double-counted children.
func InferParents(spans []Span) map[string]ParentSet {
	spans = dedup(spans)
	byID := make(map[string]*Span, len(spans))
	for i := range spans {
		byID[spans[i].SpanID] = &spans[i]
	}

	out := make(map[string]ParentSet, len(spans))
	for i := range spans {
		s := &spans[i]
		var ps ParentSet
		var parents []string

		explicit := ""
		if s.ParentSpanID != "" {
			if _, ok := byID[s.ParentSpanID]; ok {
				explicit = s.ParentSpanID
			}
		}

		if explicit != "" {
			parents = append(parents, explicit)
			ps.Resolution = ResExplicit
		} else if inferred := frontier(s, spans); len(inferred) > 0 {
			parents = append(parents, inferred...)
			ps.Inferred = true
			ps.Candidates = inferred
			ps.Resolution = ResInferred
		}

		if explicit != "" {
			var extra []string
			for _, pid := range frontier(s, spans) {
				if pid != explicit {
					extra = append(extra, pid)
				}
			}
			if len(extra) > 0 {
				ps.Resolution = ResExplicitPlusFanIn
				ps.Candidates = extra
				parents = append(parents, extra...)
			}
		}

		// Stable de-dup, and a span is never its own parent.
		seen := map[string]bool{}
		for _, pid := range parents {
			if pid != "" && pid != s.SpanID && !seen[pid] {
				seen[pid] = true
				ps.Parents = append(ps.Parents, pid)
			}
		}
		if len(ps.Parents) == 0 && !ps.Inferred {
			ps.Resolution = ResRoot
		}
		out[s.SpanID] = ps
	}
	return out
}

// frontier returns the immediate causal predecessors of cur, ordered:
// deeper clock first, then later start, then span id.
func frontier(cur *Span, spans []Span) []string {
	var preds []*Span
	for i := range spans {
		c := &spans[i]
		if c.SpanID != cur.SpanID && c.Clock.Precedes(cur.Clock) {
			preds = append(preds, c)
		}
	}
	var front []*Span
	for _, c := range preds {
		dominated := false
		for _, o := range preds {
			if o.SpanID == c.SpanID {
				continue
			}
			if c.Clock.Precedes(o.Clock) && o.Clock.Precedes(cur.Clock) {
				dominated = true
				break
			}
		}
		if !dominated {
			front = append(front, c)
		}
	}
	sort.SliceStable(front, func(i, j int) bool {
		a, b := front[i], front[j]
		if as, bs := a.Clock.Size(), b.Clock.Size(); as != bs {
			return as > bs
		}
		// Python compares start_time in whole milliseconds.
		if am, bm := a.StartUnixNano/1e6, b.StartUnixNano/1e6; am != bm {
			return am > bm
		}
		return a.SpanID < b.SpanID
	})
	ids := make([]string, len(front))
	for i, f := range front {
		ids[i] = f.SpanID
	}
	return ids
}

func dedup(spans []Span) []Span {
	seen := make(map[string]bool, len(spans))
	out := spans[:0:0]
	for _, s := range spans {
		if !seen[s.SpanID] {
			seen[s.SpanID] = true
			out = append(out, s)
		}
	}
	return out
}
