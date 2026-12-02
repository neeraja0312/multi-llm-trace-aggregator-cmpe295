package ingest

import (
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// TraceBatch is the spans of one trace from one request, with their
// resource and scope wrappers kept intact.
type TraceBatch struct {
	TraceID   []byte
	Data      *tracepb.TracesData
	SpanCount int
}

// SplitByTrace groups every span in the request by trace_id.
// Spans with a bad trace_id (not 16 bytes, or all zero) are counted as
// rejected and dropped. Output order follows first appearance, so tests are stable.
func SplitByTrace(rss []*tracepb.ResourceSpans) (batches []*TraceBatch, rejected int) {
	index := map[[16]byte]*TraceBatch{}

	for _, rs := range rss {
		// Per trace, the ResourceSpans copy we are filling for this rs.
		rsCopy := map[[16]byte]*tracepb.ResourceSpans{}
		for _, ss := range rs.GetScopeSpans() {
			ssCopy := map[[16]byte]*tracepb.ScopeSpans{}
			for _, sp := range ss.GetSpans() {
				key, ok := traceKey(sp.GetTraceId())
				if !ok {
					rejected++
					continue
				}
				tb := index[key]
				if tb == nil {
					tb = &TraceBatch{TraceID: append([]byte(nil), sp.GetTraceId()...), Data: &tracepb.TracesData{}}
					index[key] = tb
					batches = append(batches, tb)
				}
				r := rsCopy[key]
				if r == nil {
					r = &tracepb.ResourceSpans{Resource: rs.GetResource(), SchemaUrl: rs.GetSchemaUrl()}
					rsCopy[key] = r
					tb.Data.ResourceSpans = append(tb.Data.ResourceSpans, r)
				}
				s := ssCopy[key]
				if s == nil {
					s = &tracepb.ScopeSpans{Scope: ss.GetScope(), SchemaUrl: ss.GetSchemaUrl()}
					ssCopy[key] = s
					r.ScopeSpans = append(r.ScopeSpans, s)
				}
				s.Spans = append(s.Spans, sp)
				tb.SpanCount++
			}
		}
	}
	return batches, rejected
}

func traceKey(id []byte) ([16]byte, bool) {
	var k [16]byte
	if len(id) != 16 {
		return k, false
	}
	copy(k[:], id)
	return k, k != [16]byte{}
}

// CountSpans counts spans without allocating. Used before admission.
func CountSpans(rss []*tracepb.ResourceSpans) int {
	n := 0
	for _, rs := range rss {
		for _, ss := range rs.GetScopeSpans() {
			n += len(ss.GetSpans())
		}
	}
	return n
}
