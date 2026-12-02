package pipeline

import (
	"context"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/attribution"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/processor/internal/rows"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/processor/internal/state"
)

type Publish func(context.Context, state.Key, time.Time, []causal.Edge, attribution.Result) error

type Pipeline struct {
	State     state.Store
	Watermark Watermark
	Publish   Publish
}

// Apply persists one trace's changes before the consumer commits its offsets.
// A replayed span cannot reset a trace's idle timer or duplicate a graph node.
func (p *Pipeline) Apply(batch []rows.Row) error {
	grouped := make(map[state.Key][]rows.Row)
	for _, row := range batch {
		key := state.Key{Tenant: row.TenantID, Trace: row.TraceID}
		grouped[key] = append(grouped[key], row)
	}
	for key, group := range grouped {
		trace, err := p.State.Get(key)
		if err != nil {
			return err
		}
		if trace.Nodes == nil {
			trace.Nodes = make(map[string]attribution.Node)
		}
		changed := false
		for _, row := range group {
			if _, seen := trace.Nodes[row.SpanID]; seen {
				continue
			}
			trace.Nodes[row.SpanID] = attribution.Node{
				SpanID: row.SpanID, AgentName: row.AgentName, Start: row.StartTime, End: row.EndTime,
			}
			trace.Spans = append(trace.Spans, row.CausalSpan())
			if row.ReceivedAt.After(trace.LastArrival) {
				trace.LastArrival = row.ReceivedAt
			}
			trace.Published, changed = false, true
		}
		if changed {
			if err := p.State.Put(key, trace); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Pipeline) Flush(ctx context.Context, now time.Time) error {
	watermark := p.Watermark.Advance(now)
	return p.State.Visit(func(key state.Key, trace state.Trace) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if trace.Published || trace.LastArrival.After(watermark) {
			return nil
		}
		// The engine currently exposes batch reconstruction. Rebuild only
		// when a changed trace reaches its idle watermark.
		graph := causal.Reconstruct(trace.Spans)
		nodes := make([]attribution.Node, 0, len(trace.Nodes))
		for _, node := range trace.Nodes {
			nodes = append(nodes, node)
		}
		if err := p.Publish(ctx, key, now, graph.Edges, attribution.CriticalPath(nodes, graph.Edges)); err != nil {
			return err
		}
		trace.Published = true
		return p.State.Put(key, trace)
	})
}
