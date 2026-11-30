package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
)

// ClickHouseStore reads clew.spans. One pooled connection set for the whole
// process (the 273 API opened a new client per request). All queries use
// bound parameters, never string building.
type ClickHouseStore struct {
	Conn driver.Conn
}

func (c *ClickHouseStore) ListTraces(ctx context.Context, tenant string, since time.Time, limit int) ([]TraceSummary, error) {
	rows, err := c.Conn.Query(ctx, `
		SELECT
			trace_id,
			argMin(name, start_time)              AS root_name,
			count()                               AS span_count,
			countIf(status_code = 'ERROR')        AS error_count,
			min(start_time)                       AS start,
			dateDiff('microsecond', min(start_time), max(end_time)) / 1000.0 AS duration_ms,
			arraySort(groupUniqArrayIf(agent_name, agent_name != '')) AS agents
		FROM clew.spans
		WHERE tenant_id = ? AND start_time >= ?
		GROUP BY trace_id
		ORDER BY start DESC
		LIMIT ?`, tenant, since, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TraceSummary
	for rows.Next() {
		var t TraceSummary
		if err := rows.Scan(&t.TraceID, &t.RootName, &t.SpanCount, &t.ErrorCount, &t.StartTime, &t.DurationMs, &t.Agents); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (c *ClickHouseStore) GetTrace(ctx context.Context, tenant, traceID string) ([]Span, error) {
	// FINAL removes duplicate rows that ReplacingMergeTree has not merged yet.
	// It is cheap here because one trace is a handful of granules.
	rows, err := c.Conn.Query(ctx, `
		SELECT span_id, parent_span_id, name, kind, service_name, agent_name, agent_instance_id,
		       operation, start_time, duration_ns, status_code, status_message, attributes,
		       link_trace_ids, link_span_ids, link_edge_types, events_json
		FROM clew.spans FINAL
		WHERE tenant_id = ? AND trace_id = ?
		ORDER BY start_time, span_id`, tenant, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Span
	for rows.Next() {
		var (
			s          Span
			durNs      uint64
			lt, ls, le []string
			events     string
		)
		if err := rows.Scan(&s.SpanID, &s.ParentSpanID, &s.Name, &s.Kind, &s.ServiceName, &s.AgentName,
			&s.AgentInstanceID, &s.Operation, &s.StartTime, &durNs, &s.StatusCode, &s.StatusMessage,
			&s.Attributes, &lt, &ls, &le, &events); err != nil {
			return nil, err
		}
		s.DurationMs = float64(durNs) / 1e6
		s.Links = make([]Link, len(lt))
		for i := range lt {
			s.Links[i] = Link{TraceID: lt[i], SpanID: ls[i], EdgeType: le[i]}
		}
		s.Events = []Event{}
		_ = json.Unmarshal([]byte(events), &s.Events)
		out = append(out, s)
	}
	return out, rows.Err()
}

func (c *ClickHouseStore) ListEdges(ctx context.Context, tenant, traceID string) ([]CausalEdge, error) {
	rows, err := c.Conn.Query(ctx, `
		SELECT from_span_id, to_span_id, edge_type, provenance
		FROM clew.causal_edges FINAL
		WHERE tenant_id = ? AND trace_id = ?
		ORDER BY to_span_id, from_span_id, edge_type`, tenant, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CausalEdge
	for rows.Next() {
		var edge CausalEdge
		if err := rows.Scan(&edge.FromSpanID, &edge.ToSpanID, &edge.EdgeType, &edge.Provenance); err != nil {
			return nil, err
		}
		out = append(out, edge)
	}
	return out, rows.Err()
}

func (c *ClickHouseStore) GetAttribution(ctx context.Context, tenant, traceID string) (*Attribution, error) {
	var (
		criticalNs uint64
		path       []string
		agents     []string
		durations  []uint64
	)
	if err := c.Conn.QueryRow(ctx, `
		SELECT critical_duration_ns, critical_path, agent_names, agent_duration_ns
		FROM clew.trace_attribution FINAL
		WHERE tenant_id = ? AND trace_id = ?
		LIMIT 1`, tenant, traceID).Scan(&criticalNs, &path, &agents, &durations); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	byAgent := make(map[string]float64, len(agents))
	for i, agent := range agents {
		if i < len(durations) {
			byAgent[agent] = float64(durations[i]) / 1e6
		}
	}
	return &Attribution{
		TraceID: traceID, CriticalDurationMs: float64(criticalNs) / 1e6,
		CriticalPath: path, AgentDurationsMs: byAgent,
	}, nil
}
