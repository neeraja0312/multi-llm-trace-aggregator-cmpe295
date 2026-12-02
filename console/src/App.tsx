import { useEffect, useState } from "react";
import { getTrace, listTraces, type Span, type TraceSummary } from "./api/client";

// Walking skeleton console: a trace list, and a flat span table for one trace.
// The waterfall and DAG views come in sprint S5 (M3), ported from the 273 UI.
export function App() {
  const [traces, setTraces] = useState<TraceSummary[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [selected, setSelected] = useState<string | null>(null);

  const refresh = () =>
    listTraces()
      .then((t) => {
        setTraces(t);
        setError(null);
      })
      .catch((e: Error) => setError(e.message));

  useEffect(() => {
    refresh();
    const id = setInterval(refresh, 5000);
    return () => clearInterval(id);
  }, []);

  return (
    <main>
      <header>
        <h1>Clew</h1>
        <span className="muted">{traces.length} traces · refreshes every 5 s</span>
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
      {traces.length === 0 && !error && <p className="muted">No traces in the last 24 h. Run sdk-python/examples/skeleton_span.py.</p>}
      {selected && <TraceDetail id={selected} />}
    </main>
  );
}

function TraceDetail({ id }: { id: string }) {
  const [spans, setSpans] = useState<Span[] | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    setSpans(null);
    getTrace(id)
      .then((t) => setSpans(t.spans))
      .catch((e: Error) => setError(e.message));
  }, [id]);

  if (error) return <p className="error">{error}</p>;
  if (!spans) return <p className="muted">Loading…</p>;
  return (
    <section>
      <h2 className="mono">{id}</h2>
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
            <tr key={s.span_id}>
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
    </section>
  );
}
