package tracegen

import "testing"

func TestTraceShape(t *testing.T) {
	gen, err := New(Config{
		Depth:       3,
		FanOut:      2,
		PayloadSize: 16,
		ErrorRate:   0,
	}, 1)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	spans := gen.Trace()

	// depth=3, fanout=2:
	// 1 + 2 + 4 = 7 spans.
	if len(spans) != 7 {
		t.Fatalf("len(spans) = %d, want 7", len(spans))
	}

	traceID := string(spans[0].TraceId)

	for i, span := range spans {
		if string(span.TraceId) != traceID {
			t.Errorf("span %d has a different trace ID", i)
		}

		if len(span.SpanId) != 8 {
			t.Errorf("span %d has span ID length %d, want 8", i, len(span.SpanId))
		}
	}

	if len(spans[0].ParentSpanId) != 0 {
		t.Error("root span should not have a parent")
	}
}

func TestInvalidConfig(t *testing.T) {
	tests := []Config{
		{Depth: 0, FanOut: 1},
		{Depth: 1, FanOut: 0},
		{Depth: 1, FanOut: 1, PayloadSize: -1},
		{Depth: 1, FanOut: 1, ErrorRate: -0.1},
		{Depth: 1, FanOut: 1, ErrorRate: 1.1},
	}

	for _, cfg := range tests {
		if _, err := New(cfg, 1); err == nil {
			t.Errorf("New(%+v) expected an error", cfg)
		}
	}
}

func TestAllErrors(t *testing.T) {
	gen, err := New(Config{
		Depth:     2,
		FanOut:    2,
		ErrorRate: 1,
	}, 1)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	for i, span := range gen.Trace() {
		if span.Status == nil {
			t.Errorf("span %d has no error status", i)
			continue
		}

		if span.Status.Code == 0 {
			t.Errorf("span %d does not have an error status", i)
		}
	}
}
