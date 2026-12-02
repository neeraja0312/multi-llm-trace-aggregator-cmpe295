package attribution

import (
	"testing"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

func TestCriticalPathDoesNotDoubleCountParallelBranches(t *testing.T) {
	base := time.Unix(0, 0)
	nodes := []Node{
		{SpanID: "root", AgentName: "planner", Start: base, End: base.Add(10 * time.Millisecond)},
		{SpanID: "a", AgentName: "researcher", Start: base, End: base.Add(100 * time.Millisecond)},
		{SpanID: "b", AgentName: "researcher", Start: base, End: base.Add(30 * time.Millisecond)},
		{SpanID: "join", AgentName: "planner", Start: base, End: base.Add(5 * time.Millisecond)},
	}
	edges := []causal.Edge{
		{From: "root", To: "a"}, {From: "root", To: "b"},
		{From: "a", To: "join"}, {From: "b", To: "join"},
	}

	got := CriticalPath(nodes, edges)
	if got.Duration != 115*time.Millisecond {
		t.Fatalf("critical duration = %s, want 115ms", got.Duration)
	}
	wantPath := []string{"root", "a", "join"}
	if len(got.CriticalPath) != len(wantPath) {
		t.Fatalf("path = %v, want %v", got.CriticalPath, wantPath)
	}
	for i := range wantPath {
		if got.CriticalPath[i] != wantPath[i] {
			t.Fatalf("path = %v, want %v", got.CriticalPath, wantPath)
		}
	}
	if got.ByAgent["researcher"] != 100*time.Millisecond {
		t.Fatalf("researcher attribution = %s, want 100ms", got.ByAgent["researcher"])
	}
}

func TestCriticalPathIsStableOnTies(t *testing.T) {
	base := time.Unix(0, 0)
	nodes := []Node{
		{SpanID: "root", Start: base, End: base.Add(time.Millisecond)},
		{SpanID: "z", Start: base, End: base.Add(2 * time.Millisecond)},
		{SpanID: "a", Start: base, End: base.Add(2 * time.Millisecond)},
	}
	edges := []causal.Edge{{From: "root", To: "z"}, {From: "root", To: "a"}}
	got := CriticalPath(nodes, edges)
	if got.CriticalPath[1] != "a" {
		t.Fatalf("tie path = %v, want path through a", got.CriticalPath)
	}
}
