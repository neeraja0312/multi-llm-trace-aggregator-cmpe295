# Contract 7 — Control-plane API

Status: **v1, frozen** · Owner at freeze: Kavan (S4 Platform) · Changes need two approvals.

| Half | Format | Who calls it |
|---|---|---|
| Hot path: `KeyService.VerifyKey` | gRPC, [`controlplane.proto`](clew/controlplane/v1/controlplane.proto) | Receivers, query service. Every uncached request. |
| Admin: tenants, keys, quotas | REST, [`openapi.yaml`](openapi.yaml) | Console admin pages, scripts |

## Caching (part of the contract)

| Answer | Cache for | Why |
|---|---|---|
| Valid key | `cache_ttl_seconds` from the response (default 60 s) | Keeps the control plane off the hot path |
| Unknown key | 10 s | Stops a bad client from hammering the control plane |

A revoked key keeps working for at most one TTL. That's the trade, and it's written down.

## When the control plane is down

| Case | Behaviour | Name |
|---|---|---|
| Key is in cache, even if the TTL ran out, and the entry is < 10 min old | Allow, use the cached tenant and quota | fail-open for known keys |
| Key not in cache | Reject (`UNAUTHENTICATED` / 401) | fail-closed for unknown keys |

Why: an outage must not drop data from tenants we already know. It also must not let a new,
unchecked key in. Metric `clew_controlplane_client_stale_hits_total` counts fail-open answers.

## Fakes (ship on day one)

- `controlplane/fake`: an in-memory `KeyService` loaded from a small YAML-like spec. Used by tests and the local profile.
- `controlplane/client`: the real client with the cache and failure rules above. Works against the fake or the real service.

The real service (Postgres on Cloud SQL, hashed rotatable keys, quota accounting) is sprint S3.
