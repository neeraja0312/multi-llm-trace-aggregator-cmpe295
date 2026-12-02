package rows

import (
	"testing"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
)

func str(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func TestFromEnvelope(t *testing.T) {
	tid := []byte{0xab, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	td := &tracepb.TracesData{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{str("service.name", "demo")}},
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{{
			TraceId: tid, SpanId: []byte{1, 2, 3, 4, 5, 6, 7, 8}, ParentSpanId: []byte{8, 7, 6, 5, 4, 3, 2, 1},
			Name: "invoke_agent researcher", Kind: tracepb.Span_SPAN_KIND_INTERNAL,
			StartTimeUnixNano: 1_000, EndTimeUnixNano: 4_000,
			Attributes: []*commonpb.KeyValue{
				str("gen_ai.agent.name", "researcher"),
				str("clew.agent.instance_id", "inst-1"),
				str("gen_ai.operation.name", "invoke_agent"),
				{Key: "n", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 3}}},
			},
			Links:  []*tracepb.Span_Link{{TraceId: tid, SpanId: []byte{9, 9, 9, 9, 9, 9, 9, 9}, Attributes: []*commonpb.KeyValue{str("clew.causal.edge_type", "retry")}}},
			Events: []*tracepb.Span_Event{{Name: "clew.decision", TimeUnixNano: 2_000, Attributes: []*commonpb.KeyValue{str("clew.decision.type", "route")}}},
			Status: &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR, Message: "boom"},
		}}}},
	}}}
	raw, _ := proto.Marshal(td)
	rows, err := FromEnvelope(&envelopev1.Envelope{SchemaVersion: 1, TenantId: "acme", OtlpTracesData: raw, SpanCount: 1, ReceivedUnixNano: 5_000, BatchId: "b1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("%d rows", len(rows))
	}
	r := rows[0]
	checks := map[string][2]string{
		"tenant":   {r.TenantID, "acme"},
		"trace":    {r.TraceID, "ab0102030405060708090a0b0c0d0e0f"},
		"span":     {r.SpanID, "0102030405060708"},
		"parent":   {r.ParentSpanID, "0807060504030201"},
		"kind":     {r.Kind, "INTERNAL"},
		"service":  {r.ServiceName, "demo"},
		"agent":    {r.AgentName, "researcher"},
		"instance": {r.AgentInstanceID, "inst-1"},
		"op":       {r.Operation, "invoke_agent"},
		"status":   {r.StatusCode, "ERROR"},
		"int attr": {r.Attributes["n"], "3"},
		"edge":     {r.LinkEdgeTypes[0], "retry"},
		"events":   {r.EventsJSON, `[{"name":"clew.decision","time_unix_nano":2000,"attributes":{"clew.decision.type":"route"}}]`},
	}
	for name, c := range checks {
		if c[0] != c[1] {
			t.Errorf("%s = %q, want %q", name, c[0], c[1])
		}
	}
	if r.DurationNs != 3_000 {
		t.Errorf("duration = %d", r.DurationNs)
	}
	if len(r.Values()) != 23 {
		t.Errorf("Values() has %d columns, table has 23", len(r.Values()))
	}
}

func TestRejectsUnknownSchema(t *testing.T) {
	if _, err := FromEnvelope(&envelopev1.Envelope{SchemaVersion: 2}); err == nil {
		t.Fatal("schema v2 accepted")
	}
}

func TestRootHasEmptyParent(t *testing.T) {
	td := &tracepb.TracesData{ResourceSpans: []*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{{TraceId: make([]byte, 16), SpanId: make([]byte, 8)}}}}}}}
	raw, _ := proto.Marshal(td)
	rows, _ := FromEnvelope(&envelopev1.Envelope{SchemaVersion: 1, OtlpTracesData: raw})
	if rows[0].ParentSpanID != "" {
		t.Fatalf("root parent = %q, want empty", rows[0].ParentSpanID)
	}
}
