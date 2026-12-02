package main

import (
	"testing"
	"time"
)

func TestPercentile(t *testing.T) {
	values := []float64{1, 2, 3, 4, 5}

	tests := []struct {
		p    float64
		want float64
	}{
		{0, 1},
		{50, 3},
		{100, 5},
	}

	for _, tt := range tests {
		if got := percentile(values, tt.p); got != tt.want {
			t.Errorf("percentile(%v, %v) = %v, want %v", values, tt.p, got, tt.want)
		}
	}
}

func TestPercentileEmpty(t *testing.T) {
	if got := percentile(nil, 95); got != 0 {
		t.Errorf("percentile(nil, 95) = %v, want 0", got)
	}
}

func TestBurstActive(t *testing.T) {
	start := time.Unix(0, 0)
	burst := 2 * time.Second
	idle := time.Second

	if !burstActive(start.Add(time.Second), start, burst, idle) {
		t.Error("expected workload to be active during burst")
	}

	if burstActive(start.Add(2500*time.Millisecond), start, burst, idle) {
		t.Error("expected workload to be idle after burst")
	}

	if !burstActive(start.Add(3500*time.Millisecond), start, burst, idle) {
		t.Error("expected next burst cycle to be active")
	}
}

func TestBurstDisabled(t *testing.T) {
	now := time.Now()

	if !burstActive(now, now, 0, 0) {
		t.Error("burst disabled should always be active")
	}
}
