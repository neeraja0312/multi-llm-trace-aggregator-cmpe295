package tracegen

import (
	"crypto/rand"
	"fmt"
	mathrand "math/rand"
	"strings"
	"time"

	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

// Config controls the shape of generated traces.
type Config struct {
	Depth       int
	FanOut      int
	PayloadSize int
	ErrorRate   float64
}

// Generator produces synthetic OTLP traces for Clew benchmarks.
type Generator struct {
	cfg Config
	rng *mathrand.Rand
}

// New creates a trace generator.
func New(cfg Config, seed int64) (*Generator, error) {
	if cfg.Depth < 1 {
		return nil, fmt.Errorf("depth must be at least 1")
	}
	if cfg.FanOut < 1 {
		return nil, fmt.Errorf("fan-out must be at least 1")
	}
	if cfg.PayloadSize < 0 {
		return nil, fmt.Errorf("payload size cannot be negative")
	}
	if cfg.ErrorRate < 0 || cfg.ErrorRate > 1 {
		return nil, fmt.Errorf("error rate must be between 0 and 1")
	}

	return &Generator{
		cfg: cfg,
		rng: mathrand.New(mathrand.NewSource(seed)),
	}, nil
}

// Trace generates one synthetic trace.
//
// Each non-leaf span creates FanOut children until Depth is reached.
func (g *Generator) Trace() []*tracepb.Span {
	traceID := randomBytes(16)
	now := time.Now()

	var spans []*tracepb.Span

	var build func(parentID []byte, depth int)
	build = func(parentID []byte, depth int) {
		spanID := randomBytes(8)

		span := &tracepb.Span{
			TraceId:           traceID,
			SpanId:            spanID,
			ParentSpanId:      parentID,
			Name:              fmt.Sprintf("synthetic-depth-%d", depth),
			Kind:              tracepb.Span_SPAN_KIND_INTERNAL,
			StartTimeUnixNano: uint64(now.UnixNano()),
			EndTimeUnixNano:   uint64(now.Add(time.Millisecond).UnixNano()),
			Attributes: []*commonpb.KeyValue{
				stringAttribute("gen_ai.operation.name", "execute_tool"),
				stringAttribute("gen_ai.agent.name", fmt.Sprintf("agent-%d", depth)),
			},
		}

		if g.cfg.PayloadSize > 0 {
			span.Attributes = append(
				span.Attributes,
				stringAttribute(
					"clew.bench.payload",
					strings.Repeat("x", g.cfg.PayloadSize),
				),
			)
		}

		if g.rng.Float64() < g.cfg.ErrorRate {
			span.Status = &tracepb.Status{
				Code:    tracepb.Status_STATUS_CODE_ERROR,
				Message: "synthetic benchmark error",
			}
		}

		spans = append(spans, span)

		if depth >= g.cfg.Depth {
			return
		}

		for i := 0; i < g.cfg.FanOut; i++ {
			build(spanID, depth+1)
		}
	}

	build(nil, 1)

	return spans
}

func stringAttribute(key, value string) *commonpb.KeyValue {
	return &commonpb.KeyValue{
		Key: key,
		Value: &commonpb.AnyValue{
			Value: &commonpb.AnyValue_StringValue{
				StringValue: value,
			},
		},
	}
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}
