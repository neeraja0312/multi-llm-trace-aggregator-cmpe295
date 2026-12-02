package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	lastTenant string
	lastLimit  int
}

func (f *fakeStore) ListTraces(_ context.Context, tenant string, _ time.Time, limit int) ([]TraceSummary, error) {
	f.lastTenant, f.lastLimit = tenant, limit
	if tenant != "acme" {
		return nil, nil
	}
	return []TraceSummary{{TraceID: strings.Repeat("a", 32), SpanCount: 3}}, nil
}

func (f *fakeStore) GetTrace(_ context.Context, tenant, id string) ([]Span, error) {
	f.lastTenant = tenant
	if tenant != "acme" || id != strings.Repeat("a", 32) {
		return nil, nil
	}
	return []Span{{SpanID: "s1"}}, nil
}

func do(h http.Handler, path, tenant string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	if tenant != "" {
		r.Header.Set("X-Clew-Tenant", tenant)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestListTraces(t *testing.T) {
	fs := &fakeStore{}
	h := (&Server{Store: fs, AllowDevTenantHeader: true}).Routes()

	w := do(h, "/v1/traces?limit=10", "acme")
	if w.Code != 200 || fs.lastLimit != 10 {
		t.Fatalf("code %d limit %d", w.Code, fs.lastLimit)
	}
	var body struct{ Traces []TraceSummary }
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	if len(body.Traces) != 1 {
		t.Fatalf("got %d traces", len(body.Traces))
	}

	// Another tenant gets an empty list, not null.
	w = do(h, "/v1/traces", "globex")
	if !strings.Contains(w.Body.String(), `"traces":[]`) {
		t.Errorf("empty list body = %s", w.Body)
	}
}

func TestBadRequests(t *testing.T) {
	h := (&Server{Store: &fakeStore{}, AllowDevTenantHeader: true}).Routes()
	cases := map[string]struct {
		path, tenant string
		code         int
	}{
		"no tenant":    {"/v1/traces", "", 400},
		"bad limit":    {"/v1/traces?limit=0", "acme", 400},
		"bad lookback": {"/v1/traces?lookback=forever", "acme", 400},
		"bad trace id": {"/v1/traces/xyz", "acme", 400},
		"not found":    {"/v1/traces/" + strings.Repeat("b", 32), "acme", 404},
		"other tenant": {"/v1/traces/" + strings.Repeat("a", 32), "globex", 404},
		"found":        {"/v1/traces/" + strings.Repeat("a", 32), "acme", 200},
	}
	for name, c := range cases {
		if w := do(h, c.path, c.tenant); w.Code != c.code {
			t.Errorf("%s: %d, want %d (%s)", name, w.Code, c.code, w.Body)
		}
	}
}
