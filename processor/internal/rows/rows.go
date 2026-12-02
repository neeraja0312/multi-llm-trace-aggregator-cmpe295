// Package rows flattens an envelope into clew.spans rows (contract 5).
package rows

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// Attribute keys we lift into their own columns. Contract 1 and OTel GenAI.
const (
	AttrAgentName  = "gen_ai.agent.name"
	AttrInstanceID = "clew.agent.instance_id"
	AttrOperation  = "gen_ai.operation.name"
	AttrEdgeType   = "clew.causal.edge_type"
	AttrService    = "service.name"
)

// Row is one clew.spans row. Field order = column order in the table.
type Row struct {
	TenantID        string
	TraceID         string
	SpanID          string
	ParentSpanID    string
	Name            string
	Kind            string
	ServiceName     string
	AgentName       string
	AgentInstanceID string
	Operation       string
	StartTime       time.Time
	EndTime         time.Time
	DurationNs      uint64
	StatusCode      string
	StatusMessage   string
	Attributes      map[string]string
	Resource        map[string]string
	LinkTraceIDs    []string
	LinkSpanIDs     []string
	LinkEdgeTypes   []string
	EventsJSON      string
	ReceivedAt      time.Time
	BatchID         string
}

// CausalSpan extracts the graph projection of a stored span.
func (r Row) CausalSpan() causal.Span {
	clock, _ := causal.ParseClock(r.Attributes["clew.causal.clock"])
	attempt, _ := strconv.Atoi(r.Attributes["clew.causal.attempt"])
	s := causal.Span{
		SpanID: r.SpanID, ParentSpanID: r.ParentSpanID, AgentName: r.AgentName,
		InstanceID: r.AgentInstanceID, Clock: clock, Attempt: attempt, StartUnixNano: r.StartTime.UnixNano(),
	}
	for i, traceID := range r.LinkTraceIDs {
		if traceID == r.TraceID && i < len(r.LinkSpanIDs) && i < len(r.LinkEdgeTypes) {
			s.Links = append(s.Links, causal.Link{SpanID: r.LinkSpanIDs[i], Type: causal.EdgeType(r.LinkEdgeTypes[i])})
		}
	}
	return s
}

// Values returns the row in column order, for a ClickHouse batch Append.
func (r *Row) Values() []any {
	return []any{
		r.TenantID, r.TraceID, r.SpanID, r.ParentSpanID, r.Name, r.Kind, r.ServiceName,
		r.AgentName, r.AgentInstanceID, r.Operation, r.StartTime, r.EndTime, r.DurationNs,
		r.StatusCode, r.StatusMessage, r.Attributes, r.Resource,
		r.LinkTraceIDs, r.LinkSpanIDs, r.LinkEdgeTypes, r.EventsJSON, r.ReceivedAt, r.BatchID,
	}
}

// FromEnvelope decodes one envelope into rows.
func FromEnvelope(env *envelopev1.Envelope) ([]Row, error) {
	if env.GetSchemaVersion() != 1 {
		return nil, fmt.Errorf("unknown envelope schema_version %d", env.GetSchemaVersion())
	}
	var td tracepb.TracesData
	if err := proto.Unmarshal(env.GetOtlpTracesData(), &td); err != nil {
		return nil, fmt.Errorf("decode OTLP: %w", err)
	}
	received := time.Unix(0, int64(env.GetReceivedUnixNano())).UTC()

	out := make([]Row, 0, env.GetSpanCount())
	for _, rs := range td.GetResourceSpans() {
		res := attrMap(rs.GetResource().GetAttributes())
		for _, ss := range rs.GetScopeSpans() {
			for _, sp := range ss.GetSpans() {
				out = append(out, fromSpan(env, sp, res, received))
			}
		}
	}
	return out, nil
}

func fromSpan(env *envelopev1.Envelope, sp *tracepb.Span, res map[string]string, received time.Time) Row {
	attrs := attrMap(sp.GetAttributes())
	start := time.Unix(0, int64(sp.GetStartTimeUnixNano())).UTC()
	end := time.Unix(0, int64(sp.GetEndTimeUnixNano())).UTC()
	var dur uint64
	if sp.GetEndTimeUnixNano() > sp.GetStartTimeUnixNano() {
		dur = sp.GetEndTimeUnixNano() - sp.GetStartTimeUnixNano()
	}

	r := Row{
		TenantID:        env.GetTenantId(),
		TraceID:         hex.EncodeToString(sp.GetTraceId()),
		SpanID:          hex.EncodeToString(sp.GetSpanId()),
		ParentSpanID:    hex.EncodeToString(sp.GetParentSpanId()),
		Name:            sp.GetName(),
		Kind:            strings.TrimPrefix(sp.GetKind().String(), "SPAN_KIND_"),
		ServiceName:     res[AttrService],
		AgentName:       attrs[AttrAgentName],
		AgentInstanceID: attrs[AttrInstanceID],
		Operation:       attrs[AttrOperation],
		StartTime:       start,
		EndTime:         end,
		DurationNs:      dur,
		StatusCode:      strings.TrimPrefix(sp.GetStatus().GetCode().String(), "STATUS_CODE_"),
		StatusMessage:   sp.GetStatus().GetMessage(),
		Attributes:      attrs,
		Resource:        res,
		LinkTraceIDs:    []string{},
		LinkSpanIDs:     []string{},
		LinkEdgeTypes:   []string{},
		ReceivedAt:      received,
		BatchID:         env.GetBatchId(),
	}
	for _, l := range sp.GetLinks() {
		r.LinkTraceIDs = append(r.LinkTraceIDs, hex.EncodeToString(l.GetTraceId()))
		r.LinkSpanIDs = append(r.LinkSpanIDs, hex.EncodeToString(l.GetSpanId()))
		r.LinkEdgeTypes = append(r.LinkEdgeTypes, attrMap(l.GetAttributes())[AttrEdgeType])
	}
	r.EventsJSON = eventsJSON(sp.GetEvents())
	return r
}

type event struct {
	Name         string            `json:"name"`
	TimeUnixNano uint64            `json:"time_unix_nano"`
	Attributes   map[string]string `json:"attributes,omitempty"`
}

func eventsJSON(evs []*tracepb.Span_Event) string {
	if len(evs) == 0 {
		return "[]"
	}
	out := make([]event, len(evs))
	for i, e := range evs {
		out[i] = event{Name: e.GetName(), TimeUnixNano: e.GetTimeUnixNano(), Attributes: attrMap(e.GetAttributes())}
	}
	b, _ := json.Marshal(out)
	return string(b)
}

func attrMap(kvs []*commonpb.KeyValue) map[string]string {
	m := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		m[kv.GetKey()] = Stringify(kv.GetValue())
	}
	return m
}

// Stringify turns any OTLP value into a string. Arrays and maps become JSON.
func Stringify(v *commonpb.AnyValue) string {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_StringValue:
		return x.StringValue
	case *commonpb.AnyValue_BoolValue:
		return strconv.FormatBool(x.BoolValue)
	case *commonpb.AnyValue_IntValue:
		return strconv.FormatInt(x.IntValue, 10)
	case *commonpb.AnyValue_DoubleValue:
		return strconv.FormatFloat(x.DoubleValue, 'g', -1, 64)
	case *commonpb.AnyValue_BytesValue:
		return base64.StdEncoding.EncodeToString(x.BytesValue)
	case *commonpb.AnyValue_ArrayValue, *commonpb.AnyValue_KvlistValue:
		b, _ := json.Marshal(toJSON(v))
		return string(b)
	}
	return ""
}

func toJSON(v *commonpb.AnyValue) any {
	switch x := v.GetValue().(type) {
	case *commonpb.AnyValue_ArrayValue:
		out := make([]any, len(x.ArrayValue.GetValues()))
		for i, e := range x.ArrayValue.GetValues() {
			out[i] = toJSON(e)
		}
		return out
	case *commonpb.AnyValue_KvlistValue:
		out := map[string]any{}
		for _, kv := range x.KvlistValue.GetValues() {
			out[kv.GetKey()] = toJSON(kv.GetValue())
		}
		return out
	case *commonpb.AnyValue_BoolValue:
		return x.BoolValue
	case *commonpb.AnyValue_IntValue:
		return x.IntValue
	case *commonpb.AnyValue_DoubleValue:
		return x.DoubleValue
	}
	return Stringify(v)
}
