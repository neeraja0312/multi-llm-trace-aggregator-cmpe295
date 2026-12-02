import { useEffect, useState } from "react";
import {
  getApiKey,
  getAttribution,
  getTrace,
  listCausalEdges,
  listTraces,
  setApiKey,
  type Attribution,
  type CausalEdge,
  type Span,
  type TraceSummary,
} from "./api/client";
import { Dag } from "./trace/Dag";
import { Waterfall } from "./trace/Waterfall";

type ViewTab = "dag" | "waterfall" | "spans";

export function App() {
  const [traces, setTraces] = useState<TraceSummary[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);
  const [apiKey, setApiKeyState] = useState<string>(() => getApiKey());

  const refresh = () =>
    listTraces()
      .then((t) => {
        setTraces(t);
        setSelected((cur) => cur ?? (t.find((x) => x.span_count > 1) ?? t[0])?.trace_id ?? null);
        setError(null);
      })
      .catch((e: Error) => setError(e.message));

  useEffect(() => {
    refresh();
    const id = setInterval(refresh, 5000);
    return () => clearInterval(id);
  }, [apiKey]);

  const onKeyChange = (next: string) => {
    setApiKey(next);
    setApiKeyState(next);
    setSelected(null);
  };

  return (
    <main>
      <header>
        <h1>Clew</h1>
        <span className="muted">{traces.length} traces · refreshes every 5 s</span>
        <label className="key-box">
          <span className="muted">API key</span>
          <input
            type="password"
            value={apiKey}
            onChange={(e) => onKeyChange(e.target.value)}
            placeholder="dev-key"
          />
        </label>
      </header>
      {error && <p className="error">Query API: {error}</p>}
      <table>
        <thead>
          <tr>
            <th>Started</th>
            <th>Root span</th>
            <th>Agents</th>
            <th className="num">Spans</th>
            <th className="num">Errors</th>
            <th className="num">Duration</th>
            <th>Trace id</th>
          </tr>
        </thead>
        <tbody>
          {traces.map((t) => (
            <tr
              key={t.trace_id}
              className={t.trace_id === selected ? "selected" : undefined}
              onClick={() => setSelected(t.trace_id)}
            >
              <td>{new Date(t.start_time).toLocaleTimeString()}</td>
              <td>{t.root_name}</td>
              <td>{t.agents.join(", ")}</td>
              <td className="num">{t.span_count}</td>
              <td className={`num ${t.error_count > 0 ? "error" : ""}`}>{t.error_count}</td>
              <td className="num">{t.duration_ms.toFixed(1)} ms</td>
              <td className="mono">{t.trace_id}</td>
            </tr>
          ))}
        </tbody>
      </table>
      {traces.length === 0 && !error && <p className="muted">No traces in the last 24 h. Run make demo.</p>}
      {selected && <TraceDetail id={selected} />}
    </main>
  );
}

function TraceDetail({ id }: { id: string }) {
  const [spans, setSpans] = useState<Span[] | null>(null);
  const [edges, setEdges] = useState<CausalEdge[]>([]);
  const [attr, setAttr] = useState<Attribution | null>(null);
  const [tab, setTab] = useState<ViewTab>("dag");
  const [selectedSpan, setSelectedSpan] = useState<Span | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    setSpans(null);
    setEdges([]);
    setAttr(null);
    setSelectedSpan(null);
    setError(null);

    Promise.all([getTrace(id), listCausalEdges(id).catch(() => []), getAttribution(id).catch(() => null)])
      .then(([t, e, a]) => {
        if (!active) return;
        setSpans(t.spans);
        setEdges(e);
        setAttr(a);
        setSelectedSpan(t.spans[0] ?? null);
      })
      .catch((err: Error) => {
        if (active) setError(err.message);
      });
    return () => {
      active = false;
    };
  }, [id]);

  if (error) return <p className="error">{error}</p>;
  if (!spans) return <p className="muted">Loading…</p>;

  return (
    <section>
      <div className="detail-head">
        <h2 className="mono">{id}</h2>
        <div className="tabs" role="tablist">
          <button type="button" className={tab === "dag" ? "active" : ""} onClick={() => setTab("dag")}>
            Causal DAG ({edges.length} edges)
          </button>
          <button type="button" className={tab === "waterfall" ? "active" : ""} onClick={() => setTab("waterfall")}>
            Waterfall
          </button>
          <button type="button" className={tab === "spans" ? "active" : ""} onClick={() => setTab("spans")}>
            Spans ({spans.length})
          </button>
        </div>
      </div>

      {attr && (
        <div className="attribution-card">
          <strong>Critical-Path Attribution:</strong>{" "}
          <span>{attr.critical_duration_ms.toFixed(1)} ms</span>
          <span className="muted"> · </span>
          {Object.entries(attr.agent_durations_ms).map(([agent, ms]) => (
            <span key={agent} className="badge">
              {agent}: {ms.toFixed(1)} ms
            </span>
          ))}
        </div>
      )}

      {tab === "dag" && <Dag spans={spans} selectedSpanId={selectedSpan?.span_id} onSelect={setSelectedSpan} />}
      {tab === "waterfall" && (
        <Waterfall spans={spans} selectedSpanId={selectedSpan?.span_id} onSelect={setSelectedSpan} />
      )}
      {tab === "spans" && (
        <table>
          <thead>
            <tr>
              <th>Span</th>
              <th>Agent</th>
              <th>Instance</th>
              <th>Parent</th>
              <th>Links</th>
              <th className="num">Duration</th>
              <th>Status</th>
            </tr>
          </thead>
          <tbody>
            {spans.map((s) => (
              <tr
                key={s.span_id}
                className={s.span_id === selectedSpan?.span_id ? "selected" : undefined}
                onClick={() => setSelectedSpan(s)}
              >
                <td>{s.name}</td>
                <td>{s.agent_name}</td>
                <td className="mono">{s.agent_instance_id.slice(0, 8)}</td>
                <td className="mono">{s.parent_span_id.slice(0, 8)}</td>
                <td>{s.links.map((l) => `${l.edge_type || "link"} ← ${l.span_id.slice(0, 8)}`).join(", ")}</td>
                <td className="num">{s.duration_ms.toFixed(1)} ms</td>
                <td className={s.status_code === "ERROR" ? "error" : undefined}>{s.status_code}</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}

      {selectedSpan && (
        <div className="span-inspector">
          <strong>{selectedSpan.name}</strong>{" "}
          <span className="mono muted">
            ({selectedSpan.agent_name || "no-agent"} · {selectedSpan.span_id})
          </span>
          <span className="muted"> · {selectedSpan.duration_ms.toFixed(1)} ms · {selectedSpan.status_code}</span>
        </div>
      )}
    </section>
  );
}
