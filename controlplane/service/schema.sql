-- Control-plane schema (contract 7). Applied at every start; everything is IF NOT EXISTS.
-- A change to a table that already exists needs a new ALTER statement at the end,
-- written so it is safe to run twice.

CREATE TABLE IF NOT EXISTS tenants (
    tenant_id        TEXT PRIMARY KEY,
    display_name     TEXT NOT NULL,
    spans_per_second DOUBLE PRECISION NOT NULL DEFAULT 0,   -- 0 = no limit
    burst_spans      BIGINT NOT NULL DEFAULT 0,
    retention_days   INTEGER NOT NULL DEFAULT 30,
    created_at       TIMESTAMPTZ NOT NULL,
    deleted_at       TIMESTAMPTZ                             -- soft delete
);

CREATE TABLE IF NOT EXISTS api_keys (
    key_id     TEXT PRIMARY KEY,
    tenant_id  TEXT NOT NULL REFERENCES tenants (tenant_id),
    name       TEXT NOT NULL,
    scopes     TEXT NOT NULL,                -- comma separated: ingest,query,admin
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ,                  -- set while a rotated-out key is in its grace period
    revoked_at TIMESTAMPTZ,
    key_hash   BYTEA NOT NULL UNIQUE         -- sha256 of the raw key; the raw key is never stored
);
CREATE INDEX IF NOT EXISTS api_keys_tenant ON api_keys (tenant_id);

CREATE TABLE IF NOT EXISTS audit_log (
    id           BIGSERIAL PRIMARY KEY,
    at           TIMESTAMPTZ NOT NULL,
    actor_key_id TEXT NOT NULL,              -- 'root' for the bootstrap key
    actor_tenant TEXT NOT NULL,
    action       TEXT NOT NULL,              -- tenant.create, key.rotate, ...
    tenant_id    TEXT NOT NULL,
    target       TEXT NOT NULL,
    detail       TEXT NOT NULL               -- small JSON; never a raw key
);
CREATE INDEX IF NOT EXISTS audit_log_tenant ON audit_log (tenant_id, id DESC);
