package ingest

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
)

func tid(b byte) []byte { id := make([]byte, 16); id[15] = b; return id }
func sid(b byte) []byte { id := make([]byte, 8); id[7] = b; return id }

// Two resources, three traces, one bad span.
func sampleRequest() *coltracepb.ExportTraceServiceRequest {
	return &coltracepb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{
		{
			Resource: &resourcepb.Resource{},
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{
				{TraceId: tid(1), SpanId: sid(1)},
				{TraceId: tid(2), SpanId: sid(2)},
				{TraceId: tid(1), SpanId: sid(3)},
				{TraceId: []byte{1, 2, 3}, SpanId: sid(4)}, // bad trace id
			}}},
		},
		{
			Resource: &resourcepb.Resource{},
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{
				{TraceId: tid(1), SpanId: sid(5)},
				{TraceId: tid(3), SpanId: sid(6)},
			}}},
		},
	}}
}

func TestSplitByTrace(t *testing.T) {
	batches, bad := SplitByTrace(sampleRequest().ResourceSpans)
	if bad != 1 {
		t.Fatalf("bad = %d, want 1", bad)
	}
	want := map[byte]int{1: 3, 2: 1, 3: 1}
	if len(batches) != len(want) {
		t.Fatalf("got %d batches, want %d", len(batches), len(want))
	}
	for _, b := range batches {
		if b.SpanCount != want[b.TraceID[15]] {
			t.Errorf("trace %d: %d spans, want %d", b.TraceID[15], b.SpanCount, want[b.TraceID[15]])
		}
		// Every span in a batch must belong to that batch's trace.
		for _, rs := range b.Data.ResourceSpans {
			for _, ss := range rs.ScopeSpans {
				for _, s := range ss.Spans {
					if s.TraceId[15] != b.TraceID[15] {
						t.Errorf("span from trace %d inside batch for trace %d", s.TraceId[15], b.TraceID[15])
					}
				}
			}
		}
	}
	// Trace 1 has spans under both resources, so it keeps both resource wrappers.
	if n := len(batches[0].Data.ResourceSpans); n != 2 {
		t.Errorf("trace 1 has %d resource wrappers, want 2", n)
	}
}

func TestSplitRejectsAllZeroTraceID(t *testing.T) {
	_, bad := SplitByTrace([]*tracepb.ResourceSpans{{ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{{TraceId: make([]byte, 16)}}}}}})
	if bad != 1 {
		t.Fatalf("all-zero trace id should be rejected")
	}
}

func TestStaticAuth(t *testing.T) {
	a, err := ParseStaticKeys("k1=acme, k2=globex")
	if err != nil {
		t.Fatal(err)
	}
	if ten, ok := a.Tenant("k2"); !ok || ten != "globex" {
		t.Errorf("k2 -> %q %v", ten, ok)
	}
	if _, ok := a.Tenant("nope"); ok {
		t.Error("unknown key accepted")
	}
	if _, ok := a.Tenant(""); ok {
		t.Error("empty key accepted")
	}
	if _, err := ParseStaticKeys(""); err == nil {
		t.Error("empty key map should be an error, not 'allow everyone'")
	}
	if got := APIKeyFromHeader("Bearer abc ", ""); got != "abc" {
		t.Errorf("bearer parse = %q", got)
	}
}

func TestTenantLimiterIsPerTenant(t *testing.T) {
	l := NewTenantLimiter(0, 0, map[string]float64{"small": 10})
	if ok, _ := l.Allow("big", 1_000_000); !ok {
		t.Error("tenant with no limit was limited")
	}
	if ok, _ := l.Allow("small", 20); !ok { // burst is 2x rate = 20
		t.Error("first burst should pass")
	}
	ok, wait := l.Allow("small", 5)
	if ok || wait <= 0 {
		t.Errorf("second burst should be rejected with a wait, got ok=%v wait=%v", ok, wait)
	}
}

func TestAdmissionNeverBlocks(t *testing.T) {
	a := NewAdmission(100)
	if !a.TryAcquire(60) {
		t.Fatal("first acquire failed")
	}
	if a.TryAcquire(60) {
		t.Fatal("over budget acquire succeeded")
	}
	a.Release(60)
	if !a.TryAcquire(100) {
		t.Fatal("acquire after release failed")
	}
}

type fakeProducer struct {
	mu   sync.Mutex
	got  []*envelopev1.Envelope
	err  error
	gate chan struct{} // if set, ProduceAndWait blocks until closed
}

func (f *fakeProducer) ProduceAndWait(_ context.Context, envs []*envelopev1.Envelope) error {
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, envs...)
	return f.err
}

func newPipeline(prod Producer, maxBytes int64) *Pipeline {
	auth, _ := ParseStaticKeys("key=acme")
	return &Pipeline{
		Auth:       auth,
		Limiter:    NewTenantLimiter(0, 0, nil),
		Admission:  NewAdmission(maxBytes),
		Producer:   prod,
		ReceiverID: "test",
		Metrics:    NewMetrics(nil),
		Now:        func() time.Time { return time.Unix(100, 0) },
	}
}

func TestPipelineProducesOneEnvelopePerTrace(t *testing.T) {
	prod := &fakeProducer{}
	p := newPipeline(prod, 1<<20)
	req := sampleRequest()
	res, err := p.Export(context.Background(), "key", req, proto.Size(req), "grpc")
	if err != nil {
		t.Fatal(err)
	}
	if res.Tenant != "acme" || res.Accepted != 5 || res.Rejected != 1 {
		t.Fatalf("result = %+v", res)
	}
	if len(prod.got) != 3 {
		t.Fatalf("%d envelopes, want 3", len(prod.got))
	}
	e := prod.got[0]
	if e.TenantId != "acme" || e.SpanCount != 3 || e.ReceivedUnixNano != uint64(100*time.Second) || e.BatchId == "" {
		t.Errorf("envelope fields wrong: %+v", e)
	}
	// The payload must decode back to OTLP with exactly this trace's spans.
	var td tracepb.TracesData
	if err := proto.Unmarshal(e.OtlpTracesData, &td); err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, rs := range td.ResourceSpans {
		for _, ss := range rs.ScopeSpans {
			n += len(ss.Spans)
		}
	}
	if n != 3 {
		t.Errorf("decoded %d spans, want 3", n)
	}
}

func TestPipelineRejects(t *testing.T) {
	req := sampleRequest()
	size := proto.Size(req)

	t.Run("bad key", func(t *testing.T) {
		_, err := newPipeline(&fakeProducer{}, 1<<20).Export(context.Background(), "wrong", req, size, "grpc")
		assertKind(t, err, RejectUnauthenticated)
	})
	t.Run("too large", func(t *testing.T) {
		_, err := newPipeline(&fakeProducer{}, int64(size-1)).Export(context.Background(), "key", req, size, "grpc")
		assertKind(t, err, RejectTooLarge)
	})
	t.Run("produce fails", func(t *testing.T) {
		_, err := newPipeline(&fakeProducer{err: errors.New("broker down")}, 1<<20).Export(context.Background(), "key", req, size, "grpc")
		assertKind(t, err, RejectProduceFailed)
	})
	t.Run("overloaded while another request waits on acks", func(t *testing.T) {
		prod := &fakeProducer{gate: make(chan struct{})}
		p := newPipeline(prod, int64(size)+10) // room for one request only
		done := make(chan error)
		go func() {
			_, err := p.Export(context.Background(), "key", req, size, "grpc")
			done <- err
		}()
		// Wait until the first request holds its bytes.
		for i := 0; i < 1000 && p.Admission.TryAcquire(int64(size)); i++ {
			p.Admission.Release(int64(size))
			time.Sleep(time.Millisecond)
		}
		_, err := p.Export(context.Background(), "key", req, size, "grpc")
		assertKind(t, err, RejectOverloaded)
		close(prod.gate)
		if err := <-done; err != nil {
			t.Fatalf("first request failed: %v", err)
		}
	})
}

func assertKind(t *testing.T, err error, want RejectKind) {
	t.Helper()
	var rej *RejectError
	if !errors.As(err, &rej) {
		t.Fatalf("got %v, want RejectError kind %d", err, want)
	}
	if rej.Kind != want {
		t.Fatalf("kind = %d, want %d", rej.Kind, want)
	}
}
