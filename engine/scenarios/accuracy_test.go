package scenarios

import (
	"math/rand"
	"reflect"
	"testing"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// Clean input, per-instance clocks: every parent set must be exactly right.
func TestCleanCorpusIsExact(t *testing.T) {
	var total Report
	for _, sc := range Library(ByInstance) {
		r := Score(sc, causal.InferParents(sc.Spans))
		if r.Exact != r.Spans {
			t.Errorf("%s: %d/%d exact\n%v", sc.Name, r.Exact, r.Spans, r.Mismatches)
		}
		total.Add(r)
	}
	t.Logf("clean corpus: %d spans, exact %.4f", total.Spans, total.ExactRate())
}

// Any arrival order and any duplicates must give the same graph.
func TestArrivalOrderAndDuplicatesDoNotMatter(t *testing.T) {
	for _, sc := range Library(ByInstance) {
		want := causal.Reconstruct(sc.Spans)
		for seed := int64(0); seed < 20; seed++ {
			rng := rand.New(rand.NewSource(seed))
			in := Shuffle(Duplicate(sc.Spans, 0.2, rng), rng)
			got := causal.Reconstruct(in)
			if !reflect.DeepEqual(got.Parents, want.Parents) {
				t.Fatalf("%s seed %d: parents changed with arrival order", sc.Name, seed)
			}
			if !sameEdges(got.Edges, want.Edges) {
				t.Fatalf("%s seed %d: edges changed with arrival order", sc.Name, seed)
			}
		}
	}
}

// The edge types each scenario asserts must come out of DeriveEdges.
func TestEdgeTypes(t *testing.T) {
	for _, sc := range Library(ByInstance)[:6] { // the hand-written ones
		g := causal.Reconstruct(sc.Spans)
		have := map[[2]string]causal.EdgeType{}
		for _, e := range g.Edges {
			have[[2]string{e.From, e.To}] = e.Type
		}
		for _, want := range sc.TruthEdges {
			if got := have[[2]string{want.From, want.To}]; got != want.Type {
				t.Errorf("%s: edge %s -> %s is %q, want %q", sc.Name, want.From, want.To, got, want.Type)
			}
		}
	}
}

// When parent ids are lost, clock inference may MISS a parent (the explicit
// one, when something else sits between it and the span). It must never
// INVENT one. With per-instance clocks: zero false positives.
func TestDroppedParentsNeverInventEdges(t *testing.T) {
	var total Report
	for _, sc := range Library(ByInstance) {
		rng := rand.New(rand.NewSource(7))
		damaged := DropParents(sc.Spans, 0.3, rng)
		r := Score(sc, causal.InferParents(damaged))
		if r.FalsePos != 0 {
			t.Errorf("%s: %d invented parent edges\n%v", sc.Name, r.FalsePos, r.Mismatches)
		}
		total.Add(r)
	}
	t.Logf("30%% parent ids dropped: exact %.4f, precision %.4f, recall %.4f",
		total.ExactRate(), total.Precision(), total.Recall())
}

// The 273 bug: clocks keyed by agent name. Two parallel runs of the same
// agent collide, and inference invents cross-branch parents. Per-instance
// keys fix it. This test is the evidence for the report.
func TestPerNameClocksInventEdgesPerInstanceDoNot(t *testing.T) {
	byName := SameAgentParallel(ByAgentName)
	byInst := SameAgentParallel(ByInstance)
	rng := func() *rand.Rand { return rand.New(rand.NewSource(1)) }

	rName := Score(byName, causal.InferParents(DropParents(byName.Spans, 1, rng())))
	rInst := Score(byInst, causal.InferParents(DropParents(byInst.Spans, 1, rng())))

	if rName.FalsePos == 0 {
		t.Fatal("expected per-name clocks to invent edges; the scenario no longer shows the bug")
	}
	if rInst.FalsePos != 0 {
		t.Fatalf("per-instance clocks invented %d edges: %v", rInst.FalsePos, rInst.Mismatches)
	}
	t.Logf("all parent ids dropped: per-name precision %.3f, per-instance precision %.3f",
		rName.Precision(), rInst.Precision())
}

func sameEdges(a, b []causal.Edge) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[causal.Edge]int{}
	for _, e := range a {
		m[e]++
	}
	for _, e := range b {
		m[e]--
	}
	for _, v := range m {
		if v != 0 {
			return false
		}
	}
	return true
}
