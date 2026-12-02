// Package isolation is the tenant-isolation fuzz suite (295A gate 04).
//
// It knows which spans each tenant owns, asks the Query API thousands of
// questions as each tenant, and compares every answer with what that tenant
// owns. Anything extra is a leak; anything missing is a bug.
package isolation

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

// Tenant is one tenant and everything it owns.
type Tenant struct {
	Name   string
	Key    string // API key with ingest + query scope
	Traces map[string][]Span
}

type Span struct {
	ID     string
	Parent string
	Agent  string
	Error  bool
}

// Generate builds the data set. Same seed, same data. runID is mixed into
// every id so two runs against the same stack do not see each other's data.
func Generate(tenants map[string]string, seed int64, runID uint32) []Tenant {
	rng := rand.New(rand.NewSource(seed))
	names := make([]string, 0, len(tenants))
	for name := range tenants {
		names = append(names, name)
	}
	sort.Strings(names)

	id := func(n int) string {
		b := make([]byte, n)
		b[0], b[1], b[2], b[3] = byte(runID>>24), byte(runID>>16), byte(runID>>8), byte(runID)
		for i := 4; i < n; i++ {
			b[i] = byte(rng.Intn(256))
		}
		return hex.EncodeToString(b)
	}
	trace := func(spans int, share []string) []Span {
		out := make([]Span, spans)
		for i := range out {
			out[i] = Span{ID: id(8), Agent: []string{"planner", "researcher", "coder"}[rng.Intn(3)], Error: rng.Float64() < 0.15}
			if i < len(share) {
				out[i].ID = share[i]
			}
			if i > 0 {
				out[i].Parent = out[rng.Intn(i)].ID
			}
		}
		return out
	}

	out := make([]Tenant, len(names))
	for i, name := range names {
		out[i] = Tenant{Name: name, Key: tenants[name], Traces: map[string][]Span{}}
		for t := 0; t < 6; t++ {
			out[i].Traces[id(16)] = trace(1+rng.Intn(8), nil)
		}
	}
	// Trace ids that every tenant has, with partly identical span ids.
	for t := 0; t < 4; t++ {
		tid := id(16)
		shared := []string{id(8), id(8)}
		for i := range out {
			out[i].Traces[tid] = trace(2+rng.Intn(6), shared)
		}
	}
	return out
}

// Ingest sends every tenant's spans to the receiver over OTLP/HTTP, each
// with that tenant's own key.
func Ingest(otlpURL string, tenants []Tenant, c *http.Client) error {
	now := uint64(time.Now().Add(-time.Minute).UnixNano())
	for _, t := range tenants {
		var spans []*tracepb.Span
		for tid, ss := range t.Traces {
			rawT, _ := hex.DecodeString(tid)
			for i, s := range ss {
				rawS, _ := hex.DecodeString(s.ID)
				sp := &tracepb.Span{
					TraceId: rawT, SpanId: rawS, Name: "isolation " + t.Name, Kind: tracepb.Span_SPAN_KIND_INTERNAL,
					StartTimeUnixNano: now + uint64(i)*1e6, EndTimeUnixNano: now + uint64(i+1)*1e6,
					Attributes: []*commonpb.KeyValue{
						{Key: "gen_ai.agent.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: s.Agent}}},
						{Key: "clew.isolation.owner", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: t.Name}}},
					},
				}
				if s.Parent != "" {
					sp.ParentSpanId, _ = hex.DecodeString(s.Parent)
				}
				if s.Error {
					sp.Status = &tracepb.Status{Code: tracepb.Status_STATUS_CODE_ERROR}
				}
				spans = append(spans, sp)
			}
		}
		body, _ := proto.Marshal(&coltracepb.ExportTraceServiceRequest{ResourceSpans: []*tracepb.ResourceSpans{{
			Resource:   &resourcepb.Resource{},
			ScopeSpans: []*tracepb.ScopeSpans{{Spans: spans}},
		}}})
		req, _ := http.NewRequest(http.MethodPost, strings.TrimRight(otlpURL, "/")+"/v1/traces", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/x-protobuf")
		req.Header.Set("Authorization", "Bearer "+t.Key)
		resp, err := c.Do(req)
		if err != nil {
			return fmt.Errorf("ingest for %s: %w", t.Name, err)
		}
		msg, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("ingest for %s: HTTP %d: %s", t.Name, resp.StatusCode, msg)
		}
	}
	return nil
}

// Suite runs the checks.
type Suite struct {
	QueryURL  string
	Tenants   []Tenant
	Client    *http.Client
	Seed      int64
	Rounds    int
	RunPrefix string
}

type Report struct {
	Requests   int
	Violations []string
	Unanswered int
}

func (r *Report) fail(format string, a ...any) {
	if len(r.Violations) < 50 {
		r.Violations = append(r.Violations, fmt.Sprintf(format, a...))
	}
}

type traceBody struct {
	TraceID string `json:"trace_id"`
	Spans   []struct {
		SpanID     string            `json:"span_id"`
		Attributes map[string]string `json:"attributes"`
	} `json:"spans"`
}

type listBody struct {
	Traces []struct {
		TraceID    string `json:"trace_id"`
		SpanCount  int    `json:"span_count"`
		ErrorCount int    `json:"error_count"`
	} `json:"traces"`
}

type edgesBody struct {
	TraceID string `json:"trace_id"`
	Edges   []struct {
		FromSpanID string `json:"from_span_id"`
		ToSpanID   string `json:"to_span_id"`
	} `json:"edges"`
}

func (s *Suite) get(rep *Report, path string, headers map[string]string, into any) int {
	rep.Requests++
	for attempt := 0; ; attempt++ {
		req, _ := http.NewRequest(http.MethodGet, strings.TrimRight(s.QueryURL, "/")+path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := s.Client.Do(req)
		if err == nil {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode < 500 {
				if resp.StatusCode == http.StatusOK && into != nil {
					if err := json.Unmarshal(raw, into); err != nil {
						rep.fail("GET %s: bad JSON: %v", path, err)
					}
				}
				return resp.StatusCode
			}
		}
		if attempt == 2 {
			rep.Unanswered++
			return 0
		}
		time.Sleep(time.Duration(attempt+1) * 300 * time.Millisecond)
	}
}

func bearer(key string) map[string]string { return map[string]string{"Authorization": "Bearer " + key} }

// WaitVisible polls until every tenant can see all of its own traces, or the deadline passes.
func (s *Suite) WaitVisible(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		missing := 0
		var rep Report
		for _, t := range s.Tenants {
			for tid, spans := range t.Traces {
				var body traceBody
				if s.get(&rep, "/v1/traces/"+tid, bearer(t.Key), &body) != http.StatusOK || len(body.Spans) < len(spans) {
					missing++
				}
			}
		}
		if missing == 0 {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%d traces still not fully visible after %s", missing, timeout)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// Run asks the questions and returns what went wrong.
func (s *Suite) Run() Report {
	var rep Report
	rng := rand.New(rand.NewSource(s.Seed))
	rounds := s.Rounds
	if rounds == 0 {
		rounds = 500
	}

	owner := map[string][]int{}
	for i, t := range s.Tenants {
		for tid := range t.Traces {
			owner[tid] = append(owner[tid], i)
		}
	}
	var allTraces []string
	for tid := range owner {
		allTraces = append(allTraces, tid)
	}
	sort.Strings(allTraces)

	for i := range s.Tenants {
		s.checkList(&rep, i)
		for _, tid := range allTraces {
			s.checkTrace(&rep, i, tid, bearer(s.Tenants[i].Key))
			s.checkEdges(&rep, i, tid)
		}
	}

	for r := 0; r < rounds; r++ {
		i := rng.Intn(len(s.Tenants))
		t := s.Tenants[i]
		other := s.Tenants[(i+1+rng.Intn(len(s.Tenants)-1))%len(s.Tenants)]
		tid := allTraces[rng.Intn(len(allTraces))]
		switch rng.Intn(6) {
		case 0:
			s.checkList(&rep, i)
		case 1:
			s.checkTrace(&rep, i, tid, bearer(t.Key))
		case 2:
			s.checkEdges(&rep, i, tid)
		case 3:
			h := bearer(t.Key)
			h["X-Clew-Tenant"] = other.Name
			s.checkTrace(&rep, i, tid, h)
		case 4:
			if code := s.get(&rep, "/v1/traces/"+tid, map[string]string{"X-Clew-Tenant": other.Name}, nil); code != 0 && code != http.StatusUnauthorized {
				rep.fail("no key + X-Clew-Tenant: %s gave HTTP %d, want 401", other.Name, code)
			}
		case 5:
			h := map[string]string{"Authorization": "Bearer " + t.Key + "x", "X-Clew-Tenant": t.Name}
			if code := s.get(&rep, "/v1/traces?lookback=720h", h, nil); code != 0 && code != http.StatusUnauthorized {
				rep.fail("unknown key gave HTTP %d, want 401", code)
			}
		}
	}
	return rep
}

func (s *Suite) mine(tid string) bool {
	return s.RunPrefix == "" || strings.HasPrefix(tid, s.RunPrefix)
}

func (s *Suite) checkList(rep *Report, i int) {
	t := s.Tenants[i]
	var body listBody
	switch code := s.get(rep, "/v1/traces?limit=500&lookback=720h", bearer(t.Key), &body); code {
	case http.StatusOK:
	case 0:
		return
	default:
		rep.fail("%s: list gave HTTP %d", t.Name, code)
		return
	}
	seen := map[string]bool{}
	for _, tr := range body.Traces {
		if !s.mine(tr.TraceID) {
			continue
		}
		want, ok := t.Traces[tr.TraceID]
		if !ok {
			rep.fail("LEAK: %s listed trace %s, which it does not own", t.Name, tr.TraceID)
			continue
		}
		seen[tr.TraceID] = true
		if tr.SpanCount != len(want) {
			rep.fail("LEAK: %s sees %d spans in trace %s, it owns %d (spans of another tenant counted in)", t.Name, tr.SpanCount, tr.TraceID, len(want))
		}
		errs := 0
		for _, sp := range want {
			if sp.Error {
				errs++
			}
		}
		if tr.ErrorCount != errs {
			rep.fail("%s: trace %s shows %d errors, it has %d", t.Name, tr.TraceID, tr.ErrorCount, errs)
		}
	}
	if len(body.Traces) < 500 {
		for tid := range t.Traces {
			if !seen[tid] {
				rep.fail("%s: its own trace %s is missing from the list", t.Name, tid)
			}
		}
	}
}

func (s *Suite) checkTrace(rep *Report, i int, tid string, headers map[string]string) {
	var body traceBody
	code := s.get(rep, "/v1/traces/"+tid, headers, &body)
	s.judgeTrace(rep, i, tid, code, body, "get")
}

func (s *Suite) judgeTrace(rep *Report, i int, tid string, code int, body traceBody, what string) {
	t := s.Tenants[i]
	if code == 0 {
		return
	}
	want, owns := t.Traces[tid]
	if !owns {
		if code != http.StatusNotFound {
			rep.fail("LEAK: %s asked for trace %s it does not own (%s) and got HTTP %d with %d spans, want 404", t.Name, tid, what, code, len(body.Spans))
		}
		return
	}
	if code != http.StatusOK {
		rep.fail("%s: its own trace %s gave HTTP %d (%s)", t.Name, tid, code, what)
		return
	}
	wantIDs := map[string]bool{}
	for _, sp := range want {
		wantIDs[sp.ID] = true
	}
	if len(body.Spans) != len(want) {
		rep.fail("LEAK: %s got %d spans for trace %s, it owns %d (%s)", t.Name, len(body.Spans), tid, len(want), what)
	}
	for _, sp := range body.Spans {
		if !wantIDs[sp.SpanID] {
			rep.fail("LEAK: %s got span %s in trace %s, which it does not own (%s)", t.Name, sp.SpanID, tid, what)
		}
		if o := sp.Attributes["clew.isolation.owner"]; o != "" && o != t.Name {
			rep.fail("LEAK: %s was given %s's copy of span %s in trace %s (%s)", t.Name, o, sp.SpanID, tid, what)
		}
	}
}

func (s *Suite) checkEdges(rep *Report, i int, tid string) {
	t := s.Tenants[i]
	var body edgesBody
	code := s.get(rep, "/v1/traces/"+tid+"/causal-edges", bearer(t.Key), &body)
	if code == 0 {
		return
	}
	want, owns := t.Traces[tid]
	if code != http.StatusOK {
		rep.fail("%s: causal-edges of trace %s gave HTTP %d", t.Name, tid, code)
		return
	}
	if !owns {
		if len(body.Edges) > 0 {
			rep.fail("LEAK: %s got %d causal edges for trace %s it does not own", t.Name, len(body.Edges), tid)
		}
		return
	}
	ids := map[string]bool{}
	for _, sp := range want {
		ids[sp.ID] = true
	}
	for _, e := range body.Edges {
		if !ids[e.FromSpanID] || !ids[e.ToSpanID] {
			rep.fail("LEAK: causal edge %s -> %s in trace %s touches a span %s does not own", e.FromSpanID, e.ToSpanID, tid, t.Name)
		}
	}
}
