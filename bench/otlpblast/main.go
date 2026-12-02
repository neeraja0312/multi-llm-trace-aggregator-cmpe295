// Command otlpblast pushes synthetic OTLP spans at the receiver at a fixed
// rate and reports what got acked. Spike 2: "> 10k spans/s ingest-to-log on
// one node". Because the receiver acks only after Redpanda acks (acks=all),
// acked spans/s here IS ingest-to-log throughput.
//
// This is not the workload generator (that's S3: fan-out, depth, skew,
// burst-idle). It's the simplest thing that can produce a number.
//
//	go run ./bench/otlpblast -rate 20000 -duration 30s -out bench/results/blast.json
package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// Result follows contract 10 (benchmark result schema, draft).
type Result struct {
	Schema       string             `json:"schema"`
	Tool         string             `json:"tool"`
	StartedAt    time.Time          `json:"started_at"`
	Params       map[string]any     `json:"params"`
	SpansSent    int64              `json:"spans_sent"`
	SpansAcked   int64              `json:"spans_acked"`
	Requests     int64              `json:"requests"`
	Failed       int64              `json:"failed_requests"`
	AckedPerSec  float64            `json:"acked_spans_per_sec"`
	AckLatencyMs map[string]float64 `json:"ack_latency_ms"`
}

func main() {
	addr := flag.String("addr", "localhost:4317", "receiver OTLP/gRPC address")
	key := flag.String("key", "dev-key", "API key")
	rate := flag.Int("rate", 10000, "target spans per second")
	batch := flag.Int("batch", 500, "spans per request")
	spansPerTrace := flag.Int("spans-per-trace", 20, "spans per trace")
	workers := flag.Int("workers", 16, "concurrent senders")
	dur := flag.Duration("duration", 30*time.Second, "how long to run")
	out := flag.String("out", "", "write JSON result here")
	flag.Parse()

	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		log.Fatal(err)
	}
	defer conn.Close()
	client := coltracepb.NewTraceServiceClient(conn)
	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+*key)

	reqPerSec := float64(*rate) / float64(*batch)
	interval := time.Duration(float64(time.Second) / reqPerSec)
	jobs := make(chan *coltracepb.ExportTraceServiceRequest, *workers*2)

	var sent, acked, reqs, failed atomic.Int64
	var mu sync.Mutex
	var lat []float64
	var wg sync.WaitGroup
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for req := range jobs {
				n := int64(*batch)
				t0 := time.Now()
				_, err := client.Export(ctx, req)
				ms := float64(time.Since(t0).Microseconds()) / 1000
				reqs.Add(1)
				if err != nil {
					failed.Add(1)
					continue
				}
				acked.Add(n)
				mu.Lock()
				lat = append(lat, ms)
				mu.Unlock()
			}
		}()
	}

	start := time.Now()
	tick := time.NewTicker(interval)
	deadline := time.After(*dur)
	gen := &generator{spansPerTrace: *spansPerTrace}
	report := time.NewTicker(5 * time.Second)
loop:
	for {
		select {
		case <-deadline:
			break loop
		case <-report.C:
			fmt.Fprintf(os.Stderr, "%5.0fs  acked %8.0f spans/s  failed reqs %d\n",
				time.Since(start).Seconds(), float64(acked.Load())/time.Since(start).Seconds(), failed.Load())
		case <-tick.C:
			select {
			case jobs <- gen.request(*batch):
				sent.Add(int64(*batch))
			default:
				// Senders are behind. Don't queue: an open-loop test that queues hides latency.
			}
		}
	}
	close(jobs)
	wg.Wait()
	elapsed := time.Since(start).Seconds()

	sort.Float64s(lat)
	res := Result{
		Schema: "clew.bench.v0", Tool: "otlpblast", StartedAt: start,
		Params:    map[string]any{"rate": *rate, "batch": *batch, "spans_per_trace": *spansPerTrace, "workers": *workers, "duration": dur.String()},
		SpansSent: sent.Load(), SpansAcked: acked.Load(), Requests: reqs.Load(), Failed: failed.Load(),
		AckedPerSec:  float64(acked.Load()) / elapsed,
		AckLatencyMs: map[string]float64{"p50": pct(lat, 50), "p95": pct(lat, 95), "p99": pct(lat, 99), "max": pct(lat, 100)},
	}
	b, _ := json.MarshalIndent(res, "", "  ")
	fmt.Println(string(b))
	if *out != "" {
		if err := os.WriteFile(*out, b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func pct(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(float64(len(sorted)-1) * p / 100)
	return sorted[i]
}

// generator makes traces of spansPerTrace spans, spread over requests the
// way a BatchSpanProcessor would: a request holds spans from several traces.
type generator struct {
	spansPerTrace int
	traceID       []byte
	left          int
	parent        []byte
}

func (g *generator) request(n int) *coltracepb.ExportTraceServiceRequest {
	spans := make([]*tracepb.Span, n)
	now := uint64(time.Now().UnixNano())
	for i := range spans {
		if g.left == 0 {
			g.traceID, g.parent, g.left = randBytes(16), nil, g.spansPerTrace
		}
		id := randBytes(8)
		spans[i] = &tracepb.Span{
			TraceId: g.traceID, SpanId: id, ParentSpanId: g.parent,
			Name: "execute_tool search", Kind: tracepb.Span_SPAN_KIND_INTERNAL,
			StartTimeUnixNano: now, EndTimeUnixNano: now + 1_000_000,
			Attributes: []*commonpb.KeyValue{
				{Key: "gen_ai.operation.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "execute_tool"}}},
				{Key: "gen_ai.agent.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "researcher"}}},
			},
		}
		if g.parent == nil {
			g.parent = id
		}
		g.left--
	}
	return &coltracepb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
		Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
			{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "otlpblast"}}},
		}},
		ScopeSpans: []*tracepb.ScopeSpans{{Spans: spans}},
	}}}
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
