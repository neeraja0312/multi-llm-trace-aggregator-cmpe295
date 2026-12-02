import type { Span } from "../api/client";

type WaterfallProps = {
  spans: Span[];
  selectedSpanId?: string;
  onSelect?: (span: Span) => void;
};

function startMillis(span: Span): number {
  const value = Date.parse(span.start_time);
  return Number.isFinite(value) ? value : 0;
}

function durationMillis(span: Span): number {
  return Number.isFinite(span.duration_ms) && span.duration_ms >= 0 ? span.duration_ms : 0;
}

function formatDuration(ms: number): string {
  if (ms < 1) return `${(ms * 1000).toFixed(0)} μs`;
  if (ms < 1000) return `${ms.toFixed(1)} ms`;
  return `${(ms / 1000).toFixed(2)} s`;
}

export function Waterfall({ spans, selectedSpanId, onSelect }: WaterfallProps) {
  if (spans.length === 0) return <p className="muted">No spans to display.</p>;

  const ordered = [...spans].sort((a, b) => startMillis(a) - startMillis(b) || a.span_id.localeCompare(b.span_id));
  const origin = Math.min(...ordered.map(startMillis));
  const end = Math.max(...ordered.map((span) => startMillis(span) + durationMillis(span)));
  const total = Math.max(1, end - origin);

  return (
    <div aria-label="Trace waterfall" style={{ overflowX: "auto" }}>
      <div style={{ minWidth: 620 }}>
        {ordered.map((span) => {
          const left = ((startMillis(span) - origin) / total) * 100;
          const width = Math.max((durationMillis(span) / total) * 100, 0.5);
          const error = span.status_code === "ERROR";
          const selected = span.span_id === selectedSpanId;
          return (
            <button
              key={span.span_id}
              type="button"
              onClick={() => onSelect?.(span)}
              style={{
                display: "grid",
                gridTemplateColumns: "220px 1fr 82px",
                alignItems: "center",
                gap: 12,
                width: "100%",
                minHeight: 34,
                padding: "4px 8px",
                border: selected ? "1px solid var(--accent)" : "1px solid transparent",
                background: "transparent",
                color: "var(--fg)",
                textAlign: "left",
                cursor: onSelect ? "pointer" : "default",
              }}
              aria-label={`${span.name}, ${formatDuration(durationMillis(span))}`}
            >
              <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                {span.name || span.operation || "unnamed span"}
              </span>
              <span style={{ position: "relative", height: 16, background: "var(--line)", borderRadius: 3 }}>
                <span
                  style={{
                    position: "absolute",
                    left: `${left}%`,
                    width: `${width}%`,
                    minWidth: 3,
                    height: "100%",
                    borderRadius: 3,
                    background: error ? "var(--error)" : "var(--accent)",
                  }}
                />
              </span>
              <span className="num">{formatDuration(durationMillis(span))}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}
