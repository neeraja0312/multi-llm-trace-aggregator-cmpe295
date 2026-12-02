import type { Span } from "../api/client";

export const NODE_WIDTH = 176;
export const NODE_HEIGHT = 52;
export const COLUMN_GAP = 64;
export const ROW_GAP = 18;

export type TraceEdge = {
  from: string;
  to: string;
  type: string;
};

export type TraceNode = {
  span: Span;
  x: number;
  y: number;
  depth: number;
};

export type TraceLayout = {
  nodes: TraceNode[];
  edges: TraceEdge[];
  width: number;
  height: number;
};

function spanOrder(a: Span, b: Span): number {
  const time = Date.parse(a.start_time) - Date.parse(b.start_time);
  return time || a.span_id.localeCompare(b.span_id);
}

export function traceEdges(spans: Span[]): TraceEdge[] {
  const known = new Set(spans.map((span) => span.span_id));
  const edges: TraceEdge[] = [];
  const seen = new Set<string>();

  const add = (from: string, to: string, type: string) => {
    if (!from || from === to || !known.has(from)) return;
    const key = `${from}:${to}`;
    if (seen.has(key)) return;
    seen.add(key);
    edges.push({ from, to, type: type || "invoke" });
  };

  for (const span of spans) {
    add(span.parent_span_id, span.span_id, "invoke");
    for (const link of span.links) add(link.span_id, span.span_id, link.edge_type);
  }
  return edges;
}

export function layoutTrace(input: Span[]): TraceLayout {
  const spans = [...input].sort(spanOrder);
  const edges = traceEdges(spans);
  const parents = new Map<string, string[]>();
  for (const edge of edges) {
    const current = parents.get(edge.to) ?? [];
    current.push(edge.from);
    parents.set(edge.to, current);
  }

  const depth = new Map<string, number>();
  for (const span of spans) depth.set(span.span_id, 0);
  // Relaxing in time order gives a stable left-to-right graph and tolerates
  // missing parents or malformed cycles without blocking the console.
  for (let pass = 0; pass < spans.length; pass += 1) {
    let changed = false;
    for (const span of spans) {
      const next = Math.max(0, ...(parents.get(span.span_id) ?? []).map((id) => (depth.get(id) ?? 0) + 1));
      if (next > (depth.get(span.span_id) ?? 0)) {
        depth.set(span.span_id, next);
        changed = true;
      }
    }
    if (!changed) break;
  }

  const rows = new Map<number, number>();
  const nodes = spans.map((span) => {
    const column = depth.get(span.span_id) ?? 0;
    const row = rows.get(column) ?? 0;
    rows.set(column, row + 1);
    return {
      span,
      x: column * (NODE_WIDTH + COLUMN_GAP),
      y: row * (NODE_HEIGHT + ROW_GAP),
      depth: column,
    };
  });

  const columns = Math.max(1, ...nodes.map((node) => node.depth + 1));
  const rowsUsed = Math.max(1, ...nodes.map((node) => node.y / (NODE_HEIGHT + ROW_GAP) + 1));
  return {
    nodes,
    edges,
    width: columns * NODE_WIDTH + (columns - 1) * COLUMN_GAP,
    height: rowsUsed * NODE_HEIGHT + (rowsUsed - 1) * ROW_GAP,
  };
}
