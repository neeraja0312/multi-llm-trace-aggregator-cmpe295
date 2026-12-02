// Query API client. Types come from contracts/query/openapi.yaml via `npm run gen:api`.
import type { components } from "./schema";

export type TraceSummary = components["schemas"]["TraceSummary"];
export type Trace = components["schemas"]["Trace"];
export type Span = components["schemas"]["Span"];
export type CausalEdge = components["schemas"]["CausalEdge"];
export type Attribution = components["schemas"]["Attribution"];

const KEY_STORE = "clew.apiKey";
const DEFAULT_KEY = import.meta.env.VITE_CLEW_API_KEY ?? "dev-key";

export function getApiKey(): string {
  try {
    return localStorage.getItem(KEY_STORE) || DEFAULT_KEY;
  } catch {
    return DEFAULT_KEY;
  }
}

export function setApiKey(key: string): void {
  try {
    if (key) localStorage.setItem(KEY_STORE, key);
    else localStorage.removeItem(KEY_STORE);
  } catch {
    // storage disabled; fallback to DEFAULT_KEY
  }
}

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { Authorization: `Bearer ${getApiKey()}` } });
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(body.error ?? res.statusText);
  }
  return res.json() as Promise<T>;
}

export const listTraces = (limit = 50, lookback = "24h") =>
  get<{ traces: TraceSummary[] }>(`/v1/traces?limit=${limit}&lookback=${lookback}`).then((r) => r.traces);

export const getTrace = (id: string) => get<Trace>(`/v1/traces/${id}`);

export const listCausalEdges = (id: string) =>
  get<{ trace_id: string; edges: CausalEdge[] }>(`/v1/traces/${id}/causal-edges`).then((r) => r.edges);

export const getAttribution = async (id: string): Promise<Attribution | null> => {
  const res = await fetch(`/v1/traces/${id}/attribution`, { headers: { Authorization: `Bearer ${getApiKey()}` } });
  if (res.status === 404 || res.status === 501) return null;
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(body.error ?? res.statusText);
  }
  return res.json() as Promise<Attribution>;
};
