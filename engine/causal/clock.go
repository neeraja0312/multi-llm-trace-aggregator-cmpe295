package causal

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// VectorClock maps an agent instance id to a counter.
//
// Keyed by instance, not by agent name. The 273 system keyed by name, so two
// parallel runs of the same agent shared one counter and looked causally
// ordered when they weren't. scenarios.SameAgentParallel shows the bug.
type VectorClock map[string]uint64

// Precedes reports a < b: every component of a <= b, and at least one is smaller.
// Equal clocks do not precede each other.
func (a VectorClock) Precedes(b VectorClock) bool {
	strict := false
	for k, av := range a {
		bv := b[k]
		if av > bv {
			return false
		}
		if av < bv {
			strict = true
		}
	}
	if strict {
		return true
	}
	// a has no key where it is smaller. b may still have keys a lacks.
	for k, bv := range b {
		if _, ok := a[k]; !ok && bv > 0 {
			return true
		}
	}
	return false
}

// Size is the sum of all counters. Bigger means "deeper". Used only to order ties.
func (a VectorClock) Size() uint64 {
	var n uint64
	for _, v := range a {
		n += v
	}
	return n
}

// Merge returns the component-wise max. Neither input changes.
func Merge(clocks ...VectorClock) VectorClock {
	out := VectorClock{}
	for _, c := range clocks {
		for k, v := range c {
			if v > out[k] {
				out[k] = v
			}
		}
	}
	return out
}

// Tick returns a copy with key k bumped by one.
func (a VectorClock) Tick(k string) VectorClock {
	out := make(VectorClock, len(a)+1)
	for kk, v := range a {
		out[kk] = v
	}
	out[k]++
	return out
}

// Format writes the clew.causal.clock wire form: "id:n,id:n", keys sorted.
// Contract 1 v0.1. A bounded encoding replaces this later (M4 tradeoff curve).
func (a VectorClock) Format() string {
	keys := make([]string, 0, len(a))
	for k := range a {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for i, k := range keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(k)
		b.WriteByte(':')
		b.WriteString(strconv.FormatUint(a[k], 10))
	}
	return b.String()
}

// ParseClock reads the wire form. Empty string gives an empty clock.
func ParseClock(s string) (VectorClock, error) {
	out := VectorClock{}
	if s == "" {
		return out, nil
	}
	for _, part := range strings.Split(s, ",") {
		k, v, ok := strings.Cut(part, ":")
		if !ok || k == "" {
			return nil, fmt.Errorf("bad clock entry %q", part)
		}
		n, err := strconv.ParseUint(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("bad clock entry %q: %w", part, err)
		}
		out[k] = n
	}
	return out, nil
}
