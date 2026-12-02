import type { KeyboardEvent } from "react";
import type { Span } from "../api/client";
import { layoutTrace, NODE_HEIGHT, NODE_WIDTH, type TraceNode } from "./layout";

type DagProps = {
  spans: Span[];
  selectedSpanId?: string;
  onSelect?: (span: Span) => void;
};

const edgeColor: Record<string, string> = {
  invoke: "#2f5d8a",
  handoff: "#7b4f9d",
  data_dep: "#9a6a19",
  retry: "#b3261e",
  fan_in: "#26735b",
};

function shortId(id: string): string {
  return id.length > 10 ? `${id.slice(0, 8)}…` : id;
}

function label(span: Span): string {
  return span.name || span.operation || "unnamed span";
}

function nodeCenter(node: TraceNode): { x: number; y: number } {
  return { x: node.x + NODE_WIDTH / 2, y: node.y + NODE_HEIGHT / 2 };
}

export function Dag({ spans, selectedSpanId, onSelect }: DagProps) {
  if (spans.length === 0) return <p className="muted">No spans to graph.</p>;

  const layout = layoutTrace(spans);
  const byId = new Map(layout.nodes.map((node) => [node.span.span_id, node]));
  const activate = (span: Span) => onSelect?.(span);
  const handleKey = (event: KeyboardEvent<SVGGElement>, span: Span) => {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      activate(span);
    }
  };

  return (
    <div style={{ overflowX: "auto", border: "1px solid var(--line)", padding: 16 }}>
      <svg
        aria-label="Causal trace directed acyclic graph"
        role="img"
        width={layout.width}
        height={layout.height}
        viewBox={`0 0 ${layout.width} ${layout.height}`}
      >
        <defs>
          <marker id="clew-dag-arrow" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
            <path d="M0,0 L8,4 L0,8 z" fill="context-stroke" />
          </marker>
        </defs>
        {layout.edges.map((edge) => {
          const from = byId.get(edge.from);
          const to = byId.get(edge.to);
          if (!from || !to) return null;
          const start = nodeCenter(from);
          const end = nodeCenter(to);
          const curve = Math.max(24, (end.x - start.x) / 2);
          const color = edgeColor[edge.type] ?? "#777";
          return (
            <g key={`${edge.from}:${edge.to}`}>
              <path
                d={`M ${start.x} ${start.y} C ${start.x + curve} ${start.y}, ${end.x - curve} ${end.y}, ${end.x} ${end.y}`}
                fill="none"
                stroke={color}
                strokeWidth="1.5"
                markerEnd="url(#clew-dag-arrow)"
              />
              <text x={(start.x + end.x) / 2} y={(start.y + end.y) / 2 - 5} fill={color} fontSize="10" textAnchor="middle">
                {edge.type}
              </text>
            </g>
          );
        })}
        {layout.nodes.map((node) => {
          const selected = node.span.span_id === selectedSpanId;
          return (
            <g
              key={node.span.span_id}
              role="button"
              tabIndex={0}
              aria-label={`Select ${label(node.span)}`}
              onClick={() => activate(node.span)}
              onKeyDown={(event) => handleKey(event, node.span)}
              transform={`translate(${node.x}, ${node.y})`}
              style={{ cursor: onSelect ? "pointer" : "default" }}
            >
              <rect width={NODE_WIDTH} height={NODE_HEIGHT} rx="6" fill="var(--bg)" stroke={selected ? "var(--accent)" : "var(--line)"} strokeWidth={selected ? 3 : 1.5} />
              <text x="10" y="20" fill="var(--fg)" fontSize="12" fontWeight="600">
                {label(node.span).slice(0, 24)}
              </text>
              <text x="10" y="37" fill="var(--muted)" fontSize="10">
                {node.span.agent_name || node.span.service_name || "unknown agent"} · {shortId(node.span.span_id)}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}
