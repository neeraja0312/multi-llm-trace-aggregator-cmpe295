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

## Implementations

| What | Where | Used by |
|---|---|---|
| Real service | `controlplane/service`, `controlplane/cmd/controlplane` | The cluster and the laptop profile |
| Fake | `controlplane/fake`: in-memory `KeyService` | Unit tests of other services |
| Client | `controlplane/client`: the cache and failure rules above | Receiver, query service |

### The real service (sprint S3, done)

- Store: Postgres (Cloud SQL in the cluster). Schema in `controlplane/service/schema.sql`, applied at start.
  An in-memory store runs the same tests.
- Keys: `clew_` + 48 hex chars (192 random bits). Only the SHA-256 is stored. The raw key is shown once.
- Rotation: a new key with the same name and scopes. The old one works for `grace_seconds`, then stops.
  Near the end its cache TTL shrinks, so no caller keeps it alive past the deadline.
- Quotas: `VerifyKey` returns the tenant's quota. The receiver's rate limiter uses it.
  A changed quota applies within one cache TTL, no restart.
- Audit log: one row per change. Never contains a raw key.

### Who may do what on the admin API

| Caller | Can |
|---|---|
| Root key (`CLEW_ROOT_KEY`) | Everything: create and delete tenants, change quotas, act as admin on any tenant |
| Tenant key with `admin` scope | Rename its tenant; create, list, rotate, revoke its own keys |
| Any other key | Nothing (403) |

- A tenant admin asking about **another** tenant gets 404, same as for a tenant that doesn't exist. Tenant ids can't be probed.
- The root key is not a tenant key. `VerifyKey` refuses it, so it can't send spans or read traces.
