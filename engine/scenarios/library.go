package scenarios

import (
	"fmt"
	"math/rand"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// Chain: one agent doing three steps in a row.
func Chain(k ClockKeying) Scenario {
	b := New("chain", k)
	o := b.Agent("", "planner")
	s1 := b.Step(o)
	s2 := b.Step(o)
	s3 := b.Step(o)
	b.ExpectEdge(o, s1, causal.Invoke)
	b.ExpectEdge(s1, s2, causal.DataDep)
	b.ExpectEdge(s2, s3, causal.DataDep)
	return b.Build()
}

// FanOutFanIn: an orchestrator runs two different agents in parallel, then joins.
func FanOutFanIn(k ClockKeying) Scenario {
	b := New("fanin", k)
	o := b.Agent("", "orchestrator")
	r := b.Agent(o, "researcher")
	r1 := b.Step(r)
	c := b.Agent(o, "coder")
	c1 := b.Step(c)
	c2 := b.Step(c)
	b.Return(r)
	b.Return(c)
	j := b.Step(o) // the join: sees both branches through Return
	b.ExpectEdge(o, j, causal.Invoke)
	b.ExpectEdge(r1, j, causal.FanIn)
	b.ExpectEdge(c2, j, causal.FanIn)
	_ = c1
	return b.Build()
}

// SameAgentParallel: two runs of the SAME agent in parallel. With
// ByAgentName keying their clocks collide; with ByInstance they don't.
func SameAgentParallel(k ClockKeying) Scenario {
	b := New("sameagent", k)
	o := b.Agent("", "orchestrator")
	a := b.Agent(o, "researcher")
	a1 := b.Step(a)
	a2 := b.Step(a)
	c := b.Agent(o, "researcher")
	c1 := b.Step(c)
	c2 := b.Step(c)
	b.Return(a)
	b.Return(c)
	j := b.Step(o)
	b.ExpectEdge(a2, j, causal.FanIn)
	b.ExpectEdge(c2, j, causal.FanIn)
	_, _ = a1, c1
	return b.Build()
}

// RetryAfterError: a tool call fails and is retried twice.
func RetryAfterError(k ClockKeying) Scenario {
	b := New("retry", k)
	o := b.Agent("", "agent")
	t0 := b.Step(o)
	t1 := b.Step(o, RetryOf(t0, 1))
	t2 := b.Step(o, RetryOf(t1, 2))
	b.ExpectEdge(t0, t1, causal.Retry)
	b.ExpectEdge(t1, t2, causal.Retry)
	return b.Build()
}

// Reflection: writer drafts, critic reviews, writer revises. Three rounds.
// Each round depends on the critic's output from the round before.
func Reflection(k ClockKeying) Scenario {
	b := New("reflect", k)
	o := b.Agent("", "orchestrator")
	prev := ""
	for i := 0; i < 3; i++ {
		var w string
		if prev == "" {
			w = b.Agent(o, "writer")
		} else {
			w = b.Agent(o, "writer", After(prev))
			b.ExpectEdge(prev, w, causal.DataDep)
		}
		d := b.Step(w)
		b.Return(w)
		c := b.Agent(o, "critic", After(d))
		prev = b.Step(c)
		b.Return(c)
	}
	return b.Build()
}

// Handoff: triage hands the conversation to billing and stops.
func Handoff(k ClockKeying) Scenario {
	b := New("handoff", k)
	run := b.Agent("", "runner")
	tr := b.Agent(run, "triage")
	t1 := b.Step(tr)
	bl := b.Agent(run, "billing", HandoffFrom(t1))
	b.Step(bl)
	b.ExpectEdge(t1, bl, causal.Handoff)
	b.ExpectEdge(run, bl, causal.Invoke)
	return b.Build()
}

// Random builds a bigger trace from a seed: nested fan-outs, joins, retries.
// About n spans. Same seed, same trace.
func Random(k ClockKeying, seed int64, n int) Scenario {
	rng := rand.New(rand.NewSource(seed))
	b := New(fmt.Sprintf("rand%d", seed), k)
	root := b.Agent("", "orchestrator")
	names := []string{"researcher", "coder", "critic", "planner", "tool_user"}

	var grow func(agent string, depth int)
	grow = func(agent string, depth int) {
		if len(b.spans) >= n {
			return
		}
		var last string
		for i := 0; i < 1+rng.Intn(3) && len(b.spans) < n; i++ {
			if rng.Float64() < 0.2 && last != "" {
				last = b.Step(agent, RetryOf(last, 1))
			} else {
				last = b.Step(agent)
			}
		}
		if depth >= 4 {
			return
		}
		var kids []string
		for i := 0; i < rng.Intn(4) && len(b.spans) < n; i++ {
			// Same name on purpose sometimes, to exercise same-agent fan-out.
			kid := b.Agent(agent, names[rng.Intn(len(names))])
			grow(kid, depth+1)
			kids = append(kids, kid)
		}
		for _, kid := range kids {
			b.Return(kid)
		}
		if len(kids) > 0 && len(b.spans) < n {
			b.Step(agent) // join
		}
	}
	for len(b.spans) < n {
		grow(root, 0)
	}
	return b.Build()
}

// Library is every named scenario. Used by the accuracy harness and the oracle test.
func Library(k ClockKeying) []Scenario {
	out := []Scenario{Chain(k), FanOutFanIn(k), SameAgentParallel(k), RetryAfterError(k), Reflection(k), Handoff(k)}
	for seed := int64(1); seed <= 5; seed++ {
		out = append(out, Random(k, seed, 120))
	}
	return out
}
