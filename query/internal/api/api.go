// Package api is the Query API (contract 6, v1). HTTP handlers over a Store.
package api

import (
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

type TraceSummary struct {
	TraceID    string    `json:"trace_id"`
	RootName   string    `json:"root_name"`
	SpanCount  uint64    `json:"span_count"`
	ErrorCount uint64    `json:"error_count"`
	StartTime  time.Time `json:"start_time"`
	DurationMs float64   `json:"duration_ms"`
	Agents     []string  `json:"agents"`
}

type Link struct {
	TraceID  string `json:"trace_id"`
	SpanID   string `json:"span_id"`
	EdgeType string `json:"edge_type"`
}

type CausalEdge struct {
	FromSpanID string `json:"from_span_id"`
	ToSpanID   string `json:"to_span_id"`
	EdgeType   string `json:"edge_type"`
	Provenance string `json:"provenance"`
}

type Attribution struct {
	TraceID            string             `json:"trace_id"`
	CriticalDurationMs float64            `json:"critical_duration_ms"`
	CriticalPath       []string           `json:"critical_path"`
	AgentDurationsMs   map[string]float64 `json:"agent_durations_ms"`
}

type Event struct {
	Name         string            `json:"name"`
	TimeUnixNano uint64            `json:"time_unix_nano"`
	Attributes   map[string]string `json:"attributes,omitempty"`
}

type Span struct {
	SpanID          string            `json:"span_id"`
	ParentSpanID    string            `json:"parent_span_id"`
	Name            string            `json:"name"`
	Kind            string            `json:"kind"`
	ServiceName     string            `json:"service_name"`
	AgentName       string            `json:"agent_name"`
	AgentInstanceID string            `json:"agent_instance_id"`
	Operation       string            `json:"operation"`
	StartTime       time.Time         `json:"start_time"`
	DurationMs      float64           `json:"duration_ms"`
	StatusCode      string            `json:"status_code"`
	StatusMessage   string            `json:"status_message"`
	Attributes      map[string]string `json:"attributes"`
	Links           []Link            `json:"links"`
	Events          []Event           `json:"events"`
}

// Store is what the handlers need. ClickHouse implements it; tests use a fake.
type Store interface {
	ListTraces(ctx context.Context, tenant string, since time.Time, limit int) ([]TraceSummary, error)
	GetTrace(ctx context.Context, tenant, traceID string) ([]Span, error)
}

// DerivedStore is implemented by stores that have the optional PR5 derived
// tables. Keeping this separate preserves the small fake Store used by basic
// query tests and lets deployments roll out the migrations independently.
type DerivedStore interface {
	ListEdges(ctx context.Context, tenant, traceID string) ([]CausalEdge, error)
	GetAttribution(ctx context.Context, tenant, traceID string) (*Attribution, error)
}

var traceIDRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

type Server struct {
	Store                Store
	Authorize            Authorize
	AllowDevTenantHeader bool
	// AllowOrigin is sent as Access-Control-Allow-Origin. Set for the console dev server.
	AllowOrigin string
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/traces", s.listTraces)
	mux.HandleFunc("GET /v1/traces/{trace_id}", s.getTrace)
	mux.HandleFunc("GET /v1/traces/{trace_id}/causal-edges", s.getEdges)
	mux.HandleFunc("GET /v1/traces/{trace_id}/attribution", s.getAttribution)
	return s.cors(s.authenticate(mux))
}

func (s *Server) getEdges(w http.ResponseWriter, r *http.Request) {
	tenant, ok := tenantOf(w, r)
	if !ok {
		return
	}
	id := r.PathValue("trace_id")
	if !traceIDRe.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "trace_id must be 32 lowercase hex chars")
		return
	}
	store, ok := s.Store.(DerivedStore)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "causal edges are not enabled")
		return
	}
	edges, err := store.ListEdges(r.Context(), tenant, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "query failed")
		return
	}
	if edges == nil {
		edges = []CausalEdge{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trace_id": id, "edges": edges})
}

func (s *Server) getAttribution(w http.ResponseWriter, r *http.Request) {
	tenant, ok := tenantOf(w, r)
	if !ok {
		return
	}
	id := r.PathValue("trace_id")
	if !traceIDRe.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "trace_id must be 32 lowercase hex chars")
		return
	}
	store, ok := s.Store.(DerivedStore)
	if !ok {
		writeErr(w, http.StatusNotImplemented, "attribution is not enabled")
		return
	}
	attribution, err := store.GetAttribution(r.Context(), tenant, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "query failed")
		return
	}
	if attribution == nil {
		writeErr(w, http.StatusNotFound, "attribution not found")
		return
	}
	writeJSON(w, http.StatusOK, attribution)
}

func (s *Server) listTraces(w http.ResponseWriter, r *http.Request) {
	tenant, ok := tenantOf(w, r)
	if !ok {
		return
	}
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 500 {
			writeErr(w, http.StatusBadRequest, "limit must be 1..500")
			return
		}
		limit = n
	}
	lookback := time.Hour
	if v := r.URL.Query().Get("lookback"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 || d > 30*24*time.Hour {
			writeErr(w, http.StatusBadRequest, "lookback must be a duration up to 720h")
			return
		}
		lookback = d
	}
	traces, err := s.Store.ListTraces(r.Context(), tenant, time.Now().Add(-lookback), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "query failed")
		return
	}
	if traces == nil {
		traces = []TraceSummary{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"traces": traces})
}

func (s *Server) getTrace(w http.ResponseWriter, r *http.Request) {
	tenant, ok := tenantOf(w, r)
	if !ok {
		return
	}
	id := r.PathValue("trace_id")
	if !traceIDRe.MatchString(id) {
		writeErr(w, http.StatusBadRequest, "trace_id must be 32 lowercase hex chars")
		return
	}
	spans, err := s.Store.GetTrace(r.Context(), tenant, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "query failed")
		return
	}
	if len(spans) == 0 {
		writeErr(w, http.StatusNotFound, "trace not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"trace_id": id, "spans": spans})
}

func tenantOf(w http.ResponseWriter, r *http.Request) (string, bool) {
	if tenant, ok := r.Context().Value(tenantContextKey{}).(string); ok {
		return tenant, true
	}
	t := r.Header.Get("X-Clew-Tenant")
	if t == "" {
		writeErr(w, http.StatusBadRequest, "X-Clew-Tenant header is required")
		return "", false
	}
	return t, true
}

func (s *Server) cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.AllowOrigin != "" {
			w.Header().Set("Access-Control-Allow-Origin", s.AllowOrigin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, X-Clew-Tenant, Content-Type")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
