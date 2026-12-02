package isolation

import (
	"context"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/query/internal/api"
)

type memStore struct {
	data              map[string]map[string][]api.Span
	getIgnoresTenant  bool
	listIgnoresTenant bool
}

func newMemStore(tenants []Tenant) *memStore {
	m := &memStore{data: map[string]map[string][]api.Span{}}
	t0 := time.Now().Add(-time.Minute)
	for _, t := range tenants {
		m.data[t.Name] = map[string][]api.Span{}
		for tid, spans := range t.Traces {
			for i, s := range spans {
				status := "OK"
				if s.Error {
					status = "ERROR"
				}
				m.data[t.Name][tid] = append(m.data[t.Name][tid], api.Span{
					SpanID: s.ID, ParentSpanID: s.Parent, Name: "isolation " + t.Name, AgentName: s.Agent,
					StartTime: t0.Add(time.Duration(i) * time.Millisecond), DurationMs: 1, StatusCode: status,
					Attributes: map[string]string{"clew.isolation.owner": t.Name}, Links: []api.Link{}, Events: []api.Event{},
				})
			}
		}
	}
	return m
}

func (m *memStore) tenantsFor(tenant string, ignore bool) []string {
	if !ignore {
		return []string{tenant}
	}
	var all []string
	for t := range m.data {
		all = append(all, t)
	}
	sort.Strings(all)
	return all
}

func (m *memStore) ListTraces(_ context.Context, tenant string, _ time.Time, limit int) ([]api.TraceSummary, error) {
	sums := map[string]*api.TraceSummary{}
	for _, t := range m.tenantsFor(tenant, m.listIgnoresTenant) {
		for tid, spans := range m.data[t] {
			s := sums[tid]
			if s == nil {
				s = &api.TraceSummary{TraceID: tid, StartTime: spans[0].StartTime, Agents: []string{}}
				sums[tid] = s
			}
			for _, sp := range spans {
				s.SpanCount++
				if sp.StatusCode == "ERROR" {
					s.ErrorCount++
				}
				if !strings.Contains(","+strings.Join(s.Agents, ",")+",", ","+sp.AgentName+",") {
					s.Agents = append(s.Agents, sp.AgentName)
				}
			}
		}
	}
	var out []api.TraceSummary
	for _, s := range sums {
		out = append(out, *s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].TraceID < out[j].TraceID })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *memStore) GetTrace(_ context.Context, tenant, id string) ([]api.Span, error) {
	var out []api.Span
	for _, t := range m.tenantsFor(tenant, m.getIgnoresTenant) {
		out = append(out, m.data[t][id]...)
	}
	return out, nil
}

func (m *memStore) ListEdges(_ context.Context, tenant, id string) ([]api.CausalEdge, error) {
	var out []api.CausalEdge
	for _, sp := range m.data[tenant][id] {
		if sp.ParentSpanID != "" {
			out = append(out, api.CausalEdge{FromSpanID: sp.ParentSpanID, ToSpanID: sp.SpanID, EdgeType: "invoke", Provenance: "explicit"})
		}
	}
	return out, nil
}

func (m *memStore) GetAttribution(_ context.Context, _ string, _ string) (*api.Attribution, error) {
	return nil, nil
}

var keys = map[string]string{"acme": "acme-key", "globex": "globex-key", "initech": "initech-key"}

func staticAuth() api.Authorize {
	byKey := map[string]string{}
	for tenant, key := range keys {
		byKey[key] = tenant
	}
	return func(_ context.Context, key string) (string, bool) {
		t, ok := byKey[key]
		return t, ok
	}
}

func runAgainst(t *testing.T, store api.Store, auth api.Authorize, allowHeader bool, tenants []Tenant) Report {
	t.Helper()
	srv := httptest.NewServer((&api.Server{Store: store, Authorize: auth, AllowDevTenantHeader: allowHeader}).Routes())
	defer srv.Close()
	s := &Suite{QueryURL: srv.URL, Tenants: tenants, Client: srv.Client(), Seed: 1, Rounds: 2000}
	return s.Run()
}

func TestCorrectServicePasses(t *testing.T) {
	tenants := Generate(keys, 7, 0xC1E70001)
	rep := runAgainst(t, newMemStore(tenants), staticAuth(), false, tenants)
	if len(rep.Violations) != 0 {
		t.Fatalf("%d violations against a correct service, first: %s", len(rep.Violations), rep.Violations[0])
	}
	if rep.Requests < 2000 {
		t.Fatalf("only %d requests made", rep.Requests)
	}
}

func TestSuiteCatchesLeaks(t *testing.T) {
	tenants := Generate(keys, 7, 0xC1E70002)
	cases := map[string]struct {
		store       func() *memStore
		auth        api.Authorize
		allowHeader bool
		want        string
	}{
		"single-trace read forgets the tenant filter": {
			store: func() *memStore { m := newMemStore(tenants); m.getIgnoresTenant = true; return m },
			auth:  staticAuth(), want: "LEAK",
		},
		"trace list forgets the tenant filter": {
			store: func() *memStore { m := newMemStore(tenants); m.listIgnoresTenant = true; return m },
			auth:  staticAuth(), want: "LEAK",
		},
		"service trusts the X-Clew-Tenant header": {
			store: func() *memStore { return newMemStore(tenants) },
			auth:  nil, allowHeader: true, want: "",
		},
	}
	for name, c := range cases {
		rep := runAgainst(t, c.store(), c.auth, c.allowHeader, tenants)
		found := false
		for _, v := range rep.Violations {
			if strings.Contains(v, c.want) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s: the suite did not catch it (%d violations: %v)", name, len(rep.Violations), rep.Violations)
		}
	}
}
