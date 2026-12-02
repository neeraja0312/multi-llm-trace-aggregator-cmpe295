package scenarios

import (
	"fmt"
	"sort"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// Report is the accuracy of one reconstruction against Truth.
// The ">= 99.9% DAG accuracy" gate in December is ExactRate over the corpus.
type Report struct {
	Spans      int
	Exact      int // spans whose whole parent set is right
	TruePos    int // parent edges found that are real
	FalsePos   int // parent edges found that are not real
	FalseNeg   int // real parent edges we missed
	Mismatches []string
}

func (r Report) ExactRate() float64 { return ratio(r.Exact, r.Spans) }
func (r Report) Precision() float64 { return ratio(r.TruePos, r.TruePos+r.FalsePos) }
func (r Report) Recall() float64    { return ratio(r.TruePos, r.TruePos+r.FalseNeg) }

func (r *Report) Add(o Report) {
	r.Spans += o.Spans
	r.Exact += o.Exact
	r.TruePos += o.TruePos
	r.FalsePos += o.FalsePos
	r.FalseNeg += o.FalseNeg
	r.Mismatches = append(r.Mismatches, o.Mismatches...)
}

func ratio(a, b int) float64 {
	if b == 0 {
		return 1
	}
	return float64(a) / float64(b)
}

// Score compares parent sets as unordered sets.
func Score(sc Scenario, got map[string]causal.ParentSet) Report {
	var r Report
	ids := make([]string, 0, len(sc.Truth))
	for id := range sc.Truth {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		want := set(sc.Truth[id])
		have := set(got[id].Parents)
		r.Spans++
		match := true
		for p := range have {
			if want[p] {
				r.TruePos++
			} else {
				r.FalsePos++
				match = false
			}
		}
		for p := range want {
			if !have[p] {
				r.FalseNeg++
				match = false
			}
		}
		if match {
			r.Exact++
		} else {
			r.Mismatches = append(r.Mismatches, fmt.Sprintf("%s: want %v, got %v", id, sc.Truth[id], got[id].Parents))
		}
	}
	return r
}

func set(xs []string) map[string]bool {
	m := make(map[string]bool, len(xs))
	for _, x := range xs {
		m[x] = true
	}
	return m
}
