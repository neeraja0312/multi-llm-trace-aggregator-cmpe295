package pipeline

import (
	"context"
	"testing"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/attribution"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/processor/internal/rows"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/processor/internal/state"
)

func TestFlushReconstructsPersistedSpans(t *testing.T) {
	path := t.TempDir()
	db, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1, 0)
	root := rows.Row{TenantID: "tenant", TraceID: "trace", SpanID: "root", ReceivedAt: now}
	child := root
	child.SpanID, child.ParentSpanID = "child", "root"
	p := Pipeline{State: db, Watermark: Watermark{Idle: time.Second}}
	if err := p.Apply([]rows.Row{child, root, child}); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p.State = db
	calls := 0
	p.Publish = func(_ context.Context, key state.Key, _ time.Time, edges []causal.Edge, _ attribution.Result) error {
		calls++
		want := causal.Edge{From: "root", To: "child", Type: causal.Invoke, Provenance: causal.Explicit}
		if key != (state.Key{Tenant: "tenant", Trace: "trace"}) || len(edges) != 1 || edges[0] != want {
			t.Errorf("published key %v and edges %v", key, edges)
		}
		return nil
	}
	for _, tick := range []time.Time{now, now.Add(time.Second), now.Add(2 * time.Second)} {
		if err := p.Flush(context.Background(), tick); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("published %d times, want once", calls)
	}
}
