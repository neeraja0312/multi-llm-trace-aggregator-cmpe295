package scenarios

import (
	"math/rand"
	"sort"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// Faults never change Truth. They only damage what the engine gets to see.

// Shuffle returns the spans in a random arrival order.
func Shuffle(spans []causal.Span, rng *rand.Rand) []causal.Span {
	out := append([]causal.Span(nil), spans...)
	rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// DropParents clears parent_span_id on a fraction of non-root spans.
// This is the "span landed under the wrong trace / exporter dropped it" case.
func DropParents(spans []causal.Span, frac float64, rng *rand.Rand) []causal.Span {
	out := append([]causal.Span(nil), spans...)
	for i := range out {
		if out[i].ParentSpanID != "" && rng.Float64() < frac {
			out[i].ParentSpanID = ""
		}
	}
	return out
}

// Duplicate repeats a fraction of spans. At-least-once delivery does this.
func Duplicate(spans []causal.Span, frac float64, rng *rand.Rand) []causal.Span {
	out := append([]causal.Span(nil), spans...)
	for _, s := range spans {
		if rng.Float64() < frac {
			out = append(out, s)
		}
	}
	return out
}

// Arrival is a span plus when the processor sees it.
type Arrival struct {
	Span causal.Span
	At   time.Time
}

// Late gives each span an arrival time. Most arrive with small jitter after
// they start; a fraction arrive `delay` late. Sorted by arrival.
// The streaming reconstructor (sprint S3) is tested on this.
func Late(spans []causal.Span, frac float64, delay time.Duration, rng *rand.Rand) []Arrival {
	out := make([]Arrival, len(spans))
	for i, s := range spans {
		at := time.Unix(0, s.StartUnixNano).Add(time.Duration(rng.Intn(50)) * time.Millisecond)
		if rng.Float64() < frac {
			at = at.Add(delay)
		}
		out[i] = Arrival{Span: s, At: at}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
