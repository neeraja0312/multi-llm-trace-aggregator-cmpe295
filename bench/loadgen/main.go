package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/bench/result"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/bench/tracegen"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

type config struct {
	addr        string
	key         string
	rate        int
	duration    time.Duration
	workers     int
	depth       int
	fanOut      int
	payloadSize int
	errorRate   float64
	burst       time.Duration
	idle        time.Duration
	seed        int64
	out         string
}

func main() {
	cfg := parseFlags()

	if err := run(cfg); err != nil {
		log.Fatal(err)
	}
}

func parseFlags() config {
	var cfg config

	flag.StringVar(&cfg.addr, "addr", "localhost:4317", "receiver OTLP/gRPC address")
	flag.StringVar(&cfg.key, "key", "dev-key", "API key")
	flag.IntVar(&cfg.rate, "rate", 10000, "target spans per second")
	flag.DurationVar(&cfg.duration, "duration", 30*time.Second, "benchmark duration")
	flag.IntVar(&cfg.workers, "workers", 16, "concurrent OTLP senders")

	flag.IntVar(&cfg.depth, "depth", 3, "trace depth")
	flag.IntVar(&cfg.fanOut, "fanout", 2, "children per non-leaf span")
	flag.IntVar(&cfg.payloadSize, "payload-size", 0, "synthetic payload bytes per span")
	flag.Float64Var(&cfg.errorRate, "error-rate", 0, "share of spans marked as errors")

	flag.DurationVar(&cfg.burst, "burst", 0, "active duration in each burst cycle; 0 disables burst mode")
	flag.DurationVar(&cfg.idle, "idle", 0, "idle duration following each burst")
	flag.Int64Var(&cfg.seed, "seed", 1, "workload random seed")

	flag.StringVar(&cfg.out, "out", "", "write benchmark JSON result to this file")

	flag.Parse()
	return cfg
}

func run(cfg config) error {
	if cfg.rate <= 0 {
		return fmt.Errorf("rate must be greater than zero")
	}
	if cfg.duration <= 0 {
		return fmt.Errorf("duration must be greater than zero")
	}
	if cfg.workers <= 0 {
		return fmt.Errorf("workers must be greater than zero")
	}
	if cfg.burst < 0 || cfg.idle < 0 {
		return fmt.Errorf("burst and idle durations cannot be negative")
	}
	if cfg.burst == 0 && cfg.idle > 0 {
		return fmt.Errorf("idle requires burst mode")
	}

	gen, err := tracegen.New(tracegen.Config{
		Depth:       cfg.depth,
		FanOut:      cfg.fanOut,
		PayloadSize: cfg.payloadSize,
		ErrorRate:   cfg.errorRate,
	}, cfg.seed)
	if err != nil {
		return err
	}

	conn, err := grpc.NewClient(
		cfg.addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		return err
	}
	defer conn.Close()

	client := coltracepb.NewTraceServiceClient(conn)

	ctx := metadata.AppendToOutgoingContext(
		context.Background(),
		"authorization",
		"Bearer "+cfg.key,
	)

	type job struct {
		req   *coltracepb.ExportTraceServiceRequest
		spans int64
	}

	jobs := make(chan job, cfg.workers*2)

	var sent atomic.Int64
	var acked atomic.Int64
	var requests atomic.Int64
	var failed atomic.Int64

	var latencyMu sync.Mutex
	var latencies []float64

	var wg sync.WaitGroup
	for i := 0; i < cfg.workers; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			for j := range jobs {
				start := time.Now()

				_, err := client.Export(ctx, j.req)

				elapsedMS := float64(time.Since(start).Microseconds()) / 1000

				requests.Add(1)

				latencyMu.Lock()
				latencies = append(latencies, elapsedMS)
				latencyMu.Unlock()

				if err != nil {
					failed.Add(1)
					continue
				}

				acked.Add(j.spans)
			}
		}()
	}

	startedAt := time.Now()
	nextSend := startedAt
	deadline := time.NewTimer(cfg.duration)
	defer deadline.Stop()

	var cycleStart time.Time
	if cfg.burst > 0 {
		cycleStart = startedAt
	}

	for {
		select {
		case <-deadline.C:
			close(jobs)
			wg.Wait()

			elapsed := time.Since(startedAt).Seconds()
			sort.Float64s(latencies)

			res := result.New("loadgen", startedAt)
			res.Params = map[string]any{
				"rate":         cfg.rate,
				"duration":     cfg.duration.String(),
				"workers":      cfg.workers,
				"depth":        cfg.depth,
				"fanout":       cfg.fanOut,
				"payload_size": cfg.payloadSize,
				"error_rate":   cfg.errorRate,
				"burst":        cfg.burst.String(),
				"idle":         cfg.idle.String(),
				"seed":         cfg.seed,
			}
			res.SpansSent = sent.Load()
			res.SpansAcked = acked.Load()
			res.Requests = requests.Load()
			res.Failed = failed.Load()

			if elapsed > 0 {
				res.AckedPerSec = float64(res.SpansAcked) / elapsed
			}

			res.AckLatencyMs = result.Latency{
				P50: percentile(latencies, 50),
				P95: percentile(latencies, 95),
				P99: percentile(latencies, 99),
				Max: percentile(latencies, 100),
			}

			if cfg.out != "" {
				if err := result.WriteFile(cfg.out, res); err != nil {
					return err
				}
			}

			fmt.Printf(
				"acked=%d sent=%d rate=%.2f spans/s p95=%.2fms failed=%d\n",
				res.SpansAcked,
				res.SpansSent,
				res.AckedPerSec,
				res.AckLatencyMs.P95,
				res.Failed,
			)

			return nil

		default:
		}

		if cfg.burst > 0 && !burstActive(time.Now(), cycleStart, cfg.burst, cfg.idle) {
			time.Sleep(time.Millisecond)
			nextSend = time.Now()
			continue
		}

		spans := gen.Trace()
		if len(spans) == 0 {
			continue
		}

		req := request(spans)

		select {
		case jobs <- job{req: req, spans: int64(len(spans))}:
			sent.Add(int64(len(spans)))
		default:
			// Open-loop benchmark: if workers cannot keep up, drop work
			// instead of hiding backpressure in an unbounded queue.
		}

		delay := time.Duration(
			float64(time.Second) * float64(len(spans)) / float64(cfg.rate),
		)

		if delay > 0 {
			nextSend = nextSend.Add(delay)
			if wait := time.Until(nextSend); wait > 0 {
				time.Sleep(wait)
			}
		}
	}
}

func request(spans []*tracepb.Span) *coltracepb.ExportTraceServiceRequest {
	return &coltracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{
			{
				ScopeSpans: []*tracepb.ScopeSpans{
					{Spans: spans},
				},
			},
		},
	}
}

func burstActive(now, start time.Time, burst, idle time.Duration) bool {
	if burst <= 0 {
		return true
	}

	cycle := burst + idle
	if cycle <= 0 {
		return true
	}

	position := now.Sub(start) % cycle
	return position < burst
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}

	i := int(float64(len(sorted)-1) * p / 100)
	return sorted[i]
}
