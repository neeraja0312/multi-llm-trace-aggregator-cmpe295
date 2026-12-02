package causal_test

import (
	"encoding/json"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/scenarios"
)

// pySpan matches the fields of dag.Span in engine/oracle/dag.py.
type pySpan struct {
	SpanID       string            `json:"span_id"`
	ParentSpanID string            `json:"parent_span_id"`
	AgentID      string            `json:"agent_id"`
	VectorClock  map[string]uint64 `json:"vector_clock"`
	EventType    string            `json:"event_type"`
	InputTokens  int               `json:"input_tokens"`
	OutputTokens int               `json:"output_tokens"`
	LatencyMs    int               `json:"latency_ms"`
	StartTimeMs  int64             `json:"start_time_ms"`
}

// TestMatchesPythonOracle runs the same corpus through the Go port and the
// 273 Python code and requires identical parent lists, order included.
// Set CLEW_REQUIRE_ORACLE=1 (CI does) to fail instead of skip when python3 is missing.
func TestMatchesPythonOracle(t *testing.T) {
	py, err := exec.LookPath("python3")
	if err != nil {
		if os.Getenv("CLEW_REQUIRE_ORACLE") == "1" {
			t.Fatal("python3 not found and CLEW_REQUIRE_ORACLE=1")
		}
		t.Skip("python3 not found")
	}

	corpus := map[string][]causal.Span{}
	rng := rand.New(rand.NewSource(42))
	for _, k := range []scenarios.ClockKeying{scenarios.ByInstance, scenarios.ByAgentName} {
		for _, sc := range scenarios.Library(k) {
			tag := sc.Name + map[scenarios.ClockKeying]string{scenarios.ByInstance: "/inst", scenarios.ByAgentName: "/name"}[k]
			corpus[tag+"/clean"] = sc.Spans
			corpus[tag+"/drop30"] = scenarios.DropParents(sc.Spans, 0.3, rng)
			corpus[tag+"/dropall"] = scenarios.DropParents(sc.Spans, 1, rng)
		}
	}

	in := map[string][]pySpan{}
	for name, spans := range corpus {
		for _, s := range spans {
			in[name] = append(in[name], pySpan{
				SpanID: s.SpanID, ParentSpanID: s.ParentSpanID, AgentID: s.AgentName,
				VectorClock: s.Clock, EventType: "span", StartTimeMs: s.StartUnixNano / 1e6,
			})
		}
	}
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "in.json"), filepath.Join(dir, "out.json")
	raw, _ := json.Marshal(in)
	if err := os.WriteFile(src, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py, "../oracle/run_oracle.py", src, dst)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("oracle failed: %v\n%s", err, out)
	}
	var want map[string]map[string][]string
	raw, _ = os.ReadFile(dst)
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}

	checked := 0
	for name, spans := range corpus {
		got := causal.InferParents(spans)
		for id, wantParents := range want[name] {
			gotParents := got[id].Parents
			if len(gotParents) == 0 && len(wantParents) == 0 {
				checked++
				continue
			}
			if !reflect.DeepEqual(gotParents, wantParents) {
				t.Errorf("%s span %s: go %v, python %v", name, id, gotParents, wantParents)
			}
			checked++
		}
	}
	t.Logf("compared %d spans across %d traces", checked, len(corpus))
}
