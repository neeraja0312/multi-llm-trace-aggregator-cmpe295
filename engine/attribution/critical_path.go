// Package attribution computes explainable latency attribution from a
// reconstructed causal graph.
//
// The default attribution is the critical causal path. Summing every span in
// a trace is incorrect for fan-out because parallel work gets counted more
// than once. A critical path counts one causally connected chain instead.
package attribution

import (
	"sort"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// Node is the timing and identity information needed for attribution. It is
// deliberately separate from causal.Span because the causal engine does not
// need end times or storage-specific fields.
type Node struct {
	SpanID    string
	AgentName string
	Start     time.Time
	End       time.Time
}

// Result is deterministic for a fixed set of nodes and edges.
type Result struct {
	Duration     time.Duration
	CriticalPath []string
	ByAgent      map[string]time.Duration
	BySpan       map[string]time.Duration
}

type score struct {
	duration time.Duration
	path     []string
}

// CriticalPath returns the longest weighted causal path. Span duration is the
// weight; malformed or negative intervals contribute zero. Edges that refer
// to missing spans are ignored. If multiple paths have the same weight, the
// lexicographically smaller span-id path wins so results remain stable.
func CriticalPath(nodes []Node, edges []causal.Edge) Result {
	byID := make(map[string]Node, len(nodes))
	for _, n := range nodes {
		if n.SpanID == "" {
			continue
		}
		if _, exists := byID[n.SpanID]; !exists {
			byID[n.SpanID] = n
		}
	}

	children := make(map[string][]string, len(byID))
	indegree := make(map[string]int, len(byID))
	for id := range byID {
		indegree[id] = 0
	}
	seenEdges := map[string]bool{}
	for _, e := range edges {
		if _, ok := byID[e.From]; !ok {
			continue
		}
		if _, ok := byID[e.To]; !ok || e.From == e.To {
			continue
		}
		key := e.From + "\x00" + e.To
		if seenEdges[key] {
			continue
		}
		seenEdges[key] = true
		children[e.From] = append(children[e.From], e.To)
		indegree[e.To]++
	}
	for parent := range children {
		sort.Strings(children[parent])
	}

	// Kahn's algorithm gives a deterministic topological order. A malformed
	// graph can contain a cycle; remaining nodes are handled as roots below.
	queue := make([]string, 0, len(byID))
	for id, degree := range indegree {
		if degree == 0 {
			queue = append(queue, id)
		}
	}
	sort.Strings(queue)
	order := make([]string, 0, len(byID))
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		order = append(order, id)
		for _, child := range children[id] {
			indegree[child]--
			if indegree[child] == 0 {
				queue = append(queue, child)
				sort.Strings(queue)
			}
		}
	}
	if len(order) != len(byID) {
		remaining := make([]string, 0, len(byID)-len(order))
		seen := make(map[string]bool, len(order))
		for _, id := range order {
			seen[id] = true
		}
		for id := range byID {
			if !seen[id] {
				remaining = append(remaining, id)
			}
		}
		sort.Strings(remaining)
		order = append(order, remaining...)
	}

	parents := make(map[string][]string, len(byID))
	for parent, childIDs := range children {
		for _, child := range childIDs {
			parents[child] = append(parents[child], parent)
		}
	}
	for child := range parents {
		sort.Strings(parents[child])
	}

	scores := make(map[string]score, len(byID))
	for _, id := range order {
		n := byID[id]
		best := score{duration: spanDuration(n), path: []string{id}}
		for _, parent := range parents[id] {
			candidate := scores[parent]
			candidate.duration += bestOwnDuration(n)
			candidate.path = append(append([]string{}, candidate.path...), id)
			if better(candidate, best) {
				best = candidate
			}
		}
		scores[id] = best
	}

	result := Result{ByAgent: map[string]time.Duration{}, BySpan: map[string]time.Duration{}}
	for _, id := range order {
		if len(result.CriticalPath) == 0 || better(scores[id], score{duration: result.Duration, path: result.CriticalPath}) {
			result.Duration = scores[id].duration
			result.CriticalPath = append([]string{}, scores[id].path...)
		}
	}
	for _, id := range result.CriticalPath {
		n := byID[id]
		d := spanDuration(n)
		result.BySpan[id] = d
		result.ByAgent[n.AgentName] += d
	}
	return result
}

func spanDuration(n Node) time.Duration {
	if n.End.Before(n.Start) {
		return 0
	}
	return n.End.Sub(n.Start)
}

func bestOwnDuration(n Node) time.Duration { return spanDuration(n) }

func better(a, b score) bool {
	if a.duration != b.duration {
		return a.duration > b.duration
	}
	return pathLess(a.path, b.path)
}

func pathLess(a, b []string) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}
