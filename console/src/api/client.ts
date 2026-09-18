// Query API client. Types come from contracts/query/openapi.yaml via `npm run gen:api`.
import type { components } from "./schema";

export type TraceSummary = components["schemas"]["TraceSummary"];
export type Trace = components["schemas"]["Trace"];
export type Span = components["schemas"]["Span"];

// Skeleton: the tenant is a header. It becomes a real login before the 295A gate.
const TENANT = import.meta.env.VITE_CLEW_TENANT ?? "dev";

async function get<T>(path: string): Promise<T> {
  const res = await fetch(path, { headers: { "X-Clew-Tenant": TENANT } });
  if (!res.ok) {
    const body = await res.json().catch(() => ({ error: res.statusText }));
    throw new Error(body.error ?? res.statusText);
  }
  return res.json() as Promise<T>;
}

export const listTraces = (limit = 50, lookback = "24h") =>
  get<{ traces: TraceSummary[] }>(`/v1/traces?limit=${limit}&lookback=${lookback}`).then((r) => r.traces);

export const getTrace = (id: string) => get<Trace>(`/v1/traces/${id}`);
