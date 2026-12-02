package otlp

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/receiver/internal/ingest"
)

type nopProducer struct{ n int }

func (p *nopProducer) ProduceAndWait(_ context.Context, envs []*envelopev1.Envelope) error {
	p.n += len(envs)
	return nil
}

func handler(rate float64) (*HTTPHandler, *nopProducer) {
	auth, _ := ingest.ParseStaticKeys("key=acme")
	prod := &nopProducer{}
	return &HTTPHandler{P: &ingest.Pipeline{
		Auth:      auth,
		Limiter:   ingest.NewTenantLimiter(rate, 0, nil),
		Admission: ingest.NewAdmission(1 << 20),
		Producer:  prod,
		Metrics:   ingest.NewMetrics(nil),
	}}, prod
}

func oneSpan() *coltracepb.ExportTraceServiceRequest {
	tid := bytes.Repeat([]byte{7}, 16)
	return &coltracepb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: []*tracepb.Span{{TraceId: tid, SpanId: []byte{1, 2, 3, 4, 5, 6, 7, 8}, Name: "hello"}}}},
	}}}
}

func post(h http.Handler, body []byte, ctype, key string, gz bool) *httptest.ResponseRecorder {
	if gz {
		var buf bytes.Buffer
		w := gzip.NewWriter(&buf)
		_, _ = w.Write(body)
		_ = w.Close()
		body = buf.Bytes()
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/traces", bytes.NewReader(body))
	r.Header.Set("Content-Type", ctype)
	if gz {
		r.Header.Set("Content-Encoding", "gzip")
	}
	if key != "" {
		r.Header.Set("Authorization", "Bearer "+key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestHTTPProtobufAndJSON(t *testing.T) {
	h, prod := handler(0)
	pb, _ := proto.Marshal(oneSpan())
	if rec := post(h, pb, "application/x-protobuf", "key", false); rec.Code != 200 {
		t.Fatalf("protobuf: %d %s", rec.Code, rec.Body)
	}
	js, _ := protojson.Marshal(oneSpan())
	if rec := post(h, js, "application/json", "key", false); rec.Code != 200 {
		t.Fatalf("json: %d %s", rec.Code, rec.Body)
	}
	if rec := post(h, pb, "application/x-protobuf", "key", true); rec.Code != 200 {
		t.Fatalf("gzip: %d %s", rec.Code, rec.Body)
	}
	if prod.n != 3 {
		t.Fatalf("produced %d envelopes, want 3", prod.n)
	}
}

func TestHTTPStatusCodes(t *testing.T) {
	pb, _ := proto.Marshal(oneSpan())

	h, _ := handler(0)
	if rec := post(h, pb, "application/x-protobuf", "", false); rec.Code != http.StatusUnauthorized {
		t.Errorf("no key: %d, want 401", rec.Code)
	}
	if rec := post(h, []byte("junk"), "application/x-protobuf", "key", false); rec.Code != http.StatusBadRequest {
		t.Errorf("junk body: %d, want 400", rec.Code)
	}
	if rec := post(h, pb, "text/plain", "key", false); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("bad content type: %d, want 415", rec.Code)
	}

	// Rate 0.5 span/s -> burst of 1. Second request must get 429 + Retry-After.
	limited, _ := handler(0.5)
	post(limited, pb, "application/x-protobuf", "key", false)
	rec := post(limited, pb, "application/x-protobuf", "key", false)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("rate limited: %d retry-after=%q, want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
	}
}
