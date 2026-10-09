// Package scenarios is the ground-truth library: agent traces with a known
// causal DAG, plus fault injectors that break them the way real pipelines do
// (lost parent ids, shuffled and late arrival, duplicates).
//
// How ground truth stays honest: the Builder tracks "what happened before
// what" as plain sets of span ids. Vector clocks are computed separately from
// the same story. The engine only sees the clocks. If the engine's answer
// matches the sets, the clock logic is right. Nothing is computed twice the
// same way.
package scenarios

import (
	"fmt"
	"sort"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/engine/causal"
)

// ClockKeying picks what a vector clock is keyed by.
type ClockKeying int

const (
	ByInstance  ClockKeying = iota // Clew: one key per agent invocation
	ByAgentName                    // the 273 system: one key per agent name (buggy)
)

type Scenario struct {
	Name  string
	Spans []causal.Span // in creation order, with clocks and parent ids filled in
	// Truth is the true parent set of each span: the explicit parent plus the
	// causal frontier. Order does not matter.
	Truth map[string][]string
	// TruthEdges holds edge types the scenario author asserts. Not every edge is listed.
	TruthEdges []causal.Edge
}

type Builder struct {
	name   string
	keying ClockKeying

	spans []causal.Span
	idx   map[string]int

	anc      map[string]map[string]bool // span -> every span that happened before it
	instSeen map[string]map[string]bool // instance -> every span it has seen so far
	instClk  map[string]causal.VectorClock
	spanInst map[string]string
	spanName map[string]string // span -> agent name
	parentOf map[string]string // span -> explicit parent
	instOf   map[string]string // agent span -> the instance it opened

	edges []causal.Edge
	now   int64
	seq   int
}

func New(name string, keying ClockKeying) *Builder {
	return &Builder{
		name: name, keying: keying,
		idx: map[string]int{}, anc: map[string]map[string]bool{},
		instSeen: map[string]map[string]bool{}, instClk: map[string]causal.VectorClock{},
		spanInst: map[string]string{}, spanName: map[string]string{},
		parentOf: map[string]string{}, instOf: map[string]string{},
		now: 1_700_000_000_000 * 1e6,
	}
}

type opts struct {
	after   []string
	retryOf string
	handoff string
	attempt int
}

type Opt func(*opts)

// After: this span also waited on these spans (explicit data dependency).
func After(ids ...string) Opt { return func(o *opts) { o.after = append(o.after, ids...) } }

// RetryOf: this span is a new attempt at the work in span id.
func RetryOf(id string, attempt int) Opt {
	return func(o *opts) { o.retryOf, o.attempt = id, attempt }
}

// HandoffFrom: control came here from span id.
func HandoffFrom(id string) Opt { return func(o *opts) { o.handoff = id } }

// Agent opens a new agent instance. parent is "" for the root.
func (b *Builder) Agent(parent, agentName string, op ...Opt) string {
	b.seq++
	inst := fmt.Sprintf("%s#%d", agentName, b.seq)
	id := b.add(parent, inst, agentName, op)
	b.instOf[id] = inst
	return id
}

// Step adds a span inside the agent instance opened by agentSpan, as its child.
func (b *Builder) Step(agentSpan string, op ...Opt) string {
	inst := b.instOf[agentSpan]
	if inst == "" {
		panic("Step: " + agentSpan + " is not an agent span")
	}
	return b.add(agentSpan, inst, b.spanName[agentSpan], op)
}

// Return says the agent instance opened by agentSpan has finished and its
// caller has seen the result. The caller's instance now knows everything the
// child knew. This is what the SDK does when an agent context exits.
func (b *Builder) Return(agentSpan string) {
	child := b.instOf[agentSpan]
	caller := b.spanInst[b.parentOf[agentSpan]]
	if child == "" || caller == "" {
		panic("Return: " + agentSpan + " has no caller")
	}
	for s := range b.instSeen[child] {
		b.instSeen[caller][s] = true
	}
	b.instClk[caller] = causal.Merge(b.instClk[caller], b.instClk[child])
}

func (b *Builder) add(parent, inst, agentName string, op []Opt) string {
	var o opts
	for _, f := range op {
		f(&o)
	}
	b.seq++
	id := fmt.Sprintf("%s-%02d", b.name, b.seq)

	// Happened-before, as sets.
	anc := map[string]bool{}
	merge := func(s string) {
		anc[s] = true
		for a := range b.anc[s] {
			anc[a] = true
		}
	}
	caller := ""
	if parent != "" {
		merge(parent)
		// The caller has moved on since it opened the parent span. It may have
		// seen children return. A new span started now knows all of that.
		caller = b.spanInst[parent]
		for s := range b.instSeen[caller] {
			merge(s)
		}
	}
	for _, d := range o.after {
		merge(d)
	}
	if o.retryOf != "" {
		merge(o.retryOf)
	}
	if o.handoff != "" {
		merge(o.handoff)
	}
	for s := range b.instSeen[inst] {
		merge(s)
	}

	// The same story, as vector clocks.
	key := inst
	if b.keying == ByAgentName {
		key = agentName
	}
	in := []causal.VectorClock{b.instClk[inst]}
	if parent != "" {
		in = append(in, b.clock(parent), b.instClk[caller])
	}
	for _, d := range append(append([]string{}, o.after...), o.retryOf, o.handoff) {
		if d != "" {
			in = append(in, b.clock(d))
		}
	}
	// With ByAgentName, two parallel runs of one agent tick the same key and
	// end up with identical clocks. That is the 273 bug, reproduced on purpose.
	clk := causal.Merge(in...).Tick(key)

	b.now += 1e6 // 1 ms per span; tie-breaks in the Python oracle use ms
	sp := causal.Span{
		SpanID: id, ParentSpanID: parent, AgentName: agentName, InstanceID: inst,
		Clock: clk, StartUnixNano: b.now, Attempt: o.attempt,
	}
	if o.retryOf != "" {
		sp.Links = append(sp.Links, causal.Link{SpanID: o.retryOf, Type: causal.Retry})
		b.edges = append(b.edges, causal.Edge{From: o.retryOf, To: id, Type: causal.Retry})
	}
	if o.handoff != "" {
		sp.Links = append(sp.Links, causal.Link{SpanID: o.handoff, Type: causal.Handoff})
		b.edges = append(b.edges, causal.Edge{From: o.handoff, To: id, Type: causal.Handoff})
	}

	b.idx[id] = len(b.spans)
	b.spans = append(b.spans, sp)
	b.anc[id] = anc
	b.spanInst[id] = inst
	b.spanName[id] = agentName
	b.parentOf[id] = parent

	if b.instSeen[inst] == nil {
		b.instSeen[inst] = map[string]bool{}
	}
	for a := range anc {
		b.instSeen[inst][a] = true
	}
	b.instSeen[inst][id] = true
	b.instClk[inst] = causal.Merge(b.instClk[inst], clk)
	return id
}

func (b *Builder) clock(id string) causal.VectorClock { return b.spans[b.idx[id]].Clock }

// ExpectEdge records an edge type the scenario asserts.
func (b *Builder) ExpectEdge(from, to string, t causal.EdgeType) {
	b.edges = append(b.edges, causal.Edge{From: from, To: to, Type: t})
}

// Build computes the true parent sets from the happened-before sets.
func (b *Builder) Build() Scenario {
	truth := map[string][]string{}
	for _, s := range b.spans {
		anc := b.anc[s.SpanID]
		var ps []string
		if s.ParentSpanID != "" {
			ps = append(ps, s.ParentSpanID)
		}
		// Frontier: ancestors that no other ancestor comes after.
		for a := range anc {
			if a == s.ParentSpanID {
				continue
			}
			covered := false
			for other := range anc {
				if other != a && b.anc[other][a] {
					covered = true
					break
				}
			}
			if !covered {
				ps = append(ps, a)
			}
		}
		sort.Strings(ps)
		truth[s.SpanID] = ps
	}
	spans := make([]causal.Span, len(b.spans))
	copy(spans, b.spans)
	return Scenario{Name: b.name, Spans: spans, Truth: truth, TruthEdges: append([]causal.Edge(nil), b.edges...)}
}
