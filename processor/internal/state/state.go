package state

import (
	"encoding/json"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/attribution"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

type Key struct{ Tenant, Trace string }

type Trace struct {
	Spans       []causal.Span
	Nodes       map[string]attribution.Node
	LastArrival time.Time
	Published   bool
}

type Store interface {
	Get(Key) (Trace, error)
	Put(Key, Trace) error
	Visit(func(Key, Trace) error) error
	Delete(Key) error
}

func encodeKey(key Key) []byte {
	raw, _ := json.Marshal(key)
	return raw
}
