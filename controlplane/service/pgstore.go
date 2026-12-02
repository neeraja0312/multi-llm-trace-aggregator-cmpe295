package service

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
)

//go:embed schema.sql
var pgSchema string

// Postgres is the Store used in the cluster (Cloud SQL, see infra/terraform).
// Every query uses bound parameters.
type Postgres struct{ db *sql.DB }

// OpenPostgres connects and applies the schema. The schema is all
// IF NOT EXISTS, so every start is safe.
func OpenPostgres(ctx context.Context, dsn string) (*Postgres, error) {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err := db.PingContext(ctx); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	if _, err := db.ExecContext(ctx, pgSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply control-plane schema: %w", err)
	}
	return &Postgres{db: db}, nil
}

func (p *Postgres) Close() error { return p.db.Close() }

// Ping is the readiness check.
func (p *Postgres) Ping(ctx context.Context) error { return p.db.PingContext(ctx) }

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}

const tenantCols = `tenant_id, display_name, spans_per_second, burst_spans, retention_days, created_at, deleted_at`

func scanTenant(row interface{ Scan(...any) error }) (Tenant, error) {
	var t Tenant
	var deleted sql.NullTime
	err := row.Scan(&t.ID, &t.DisplayName, &t.Quota.SpansPerSecond, &t.Quota.BurstSpans, &t.Quota.RetentionDays, &t.CreatedAt, &deleted)
	if deleted.Valid {
		d := deleted.Time.UTC()
		t.DeletedAt = &d
	}
	t.CreatedAt = t.CreatedAt.UTC()
	return t, err
}

func (p *Postgres) CreateTenant(ctx context.Context, t Tenant) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO tenants (`+tenantCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		t.ID, t.DisplayName, t.Quota.SpansPerSecond, t.Quota.BurstSpans, t.Quota.RetentionDays, t.CreatedAt, t.DeletedAt)
	if isUnique(err) {
		return ErrExists
	}
	return err
}

func (p *Postgres) GetTenant(ctx context.Context, id string) (Tenant, error) {
	t, err := scanTenant(p.db.QueryRowContext(ctx, `SELECT `+tenantCols+` FROM tenants WHERE tenant_id = $1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	return t, err
}

func (p *Postgres) ListTenants(ctx context.Context) ([]Tenant, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT `+tenantCols+` FROM tenants ORDER BY tenant_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tenant
	for rows.Next() {
		t, err := scanTenant(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateTenant(ctx context.Context, t Tenant) error {
	res, err := p.db.ExecContext(ctx, `UPDATE tenants SET display_name=$2, spans_per_second=$3, burst_spans=$4, retention_days=$5, deleted_at=$6 WHERE tenant_id=$1`,
		t.ID, t.DisplayName, t.Quota.SpansPerSecond, t.Quota.BurstSpans, t.Quota.RetentionDays, t.DeletedAt)
	return oneRow(res, err)
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

const keyCols = `key_id, tenant_id, name, scopes, created_at, expires_at, revoked_at, key_hash`

func scanKey(row interface{ Scan(...any) error }, extra ...any) (Key, error) {
	var k Key
	var scopes string
	var expires, revoked sql.NullTime
	var hash []byte
	dest := append([]any{&k.ID, &k.TenantID, &k.Name, &scopes, &k.CreatedAt, &expires, &revoked, &hash}, extra...)
	if err := row.Scan(dest...); err != nil {
		return Key{}, err
	}
	k.Scopes = strings.Split(scopes, ",")
	k.CreatedAt = k.CreatedAt.UTC()
	if expires.Valid {
		e := expires.Time.UTC()
		k.ExpiresAt = &e
	}
	if revoked.Valid {
		r := revoked.Time.UTC()
		k.RevokedAt = &r
	}
	copy(k.Hash[:], hash)
	return k, nil
}

func (p *Postgres) CreateKey(ctx context.Context, k Key) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO api_keys (`+keyCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		k.ID, k.TenantID, k.Name, strings.Join(k.Scopes, ","), k.CreatedAt, k.ExpiresAt, k.RevokedAt, k.Hash[:])
	if isUnique(err) {
		return ErrExists
	}
	return err
}

func (p *Postgres) GetKey(ctx context.Context, tenantID, keyID string) (Key, error) {
	k, err := scanKey(p.db.QueryRowContext(ctx, `SELECT `+keyCols+` FROM api_keys WHERE tenant_id = $1 AND key_id = $2`, tenantID, keyID))
	if errors.Is(err, sql.ErrNoRows) {
		return Key{}, ErrNotFound
	}
	return k, err
}

func (p *Postgres) ListKeys(ctx context.Context, tenantID string) ([]Key, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT `+keyCols+` FROM api_keys WHERE tenant_id = $1 AND revoked_at IS NULL ORDER BY created_at, key_id`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Key
	for rows.Next() {
		k, err := scanKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (p *Postgres) UpdateKey(ctx context.Context, k Key) error {
	res, err := p.db.ExecContext(ctx, `UPDATE api_keys SET expires_at=$3, revoked_at=$4 WHERE tenant_id=$1 AND key_id=$2`,
		k.TenantID, k.ID, k.ExpiresAt, k.RevokedAt)
	return oneRow(res, err)
}

// KeyByHash is one indexed lookup with the tenant joined in.
func (p *Postgres) KeyByHash(ctx context.Context, hash [32]byte) (Key, Tenant, error) {
	var t Tenant
	var deleted sql.NullTime
	k, err := scanKey(p.db.QueryRowContext(ctx, `
		SELECT k.key_id, k.tenant_id, k.name, k.scopes, k.created_at, k.expires_at, k.revoked_at, k.key_hash,
		       t.tenant_id, t.display_name, t.spans_per_second, t.burst_spans, t.retention_days, t.created_at, t.deleted_at
		FROM api_keys k JOIN tenants t ON t.tenant_id = k.tenant_id
		WHERE k.key_hash = $1`, hash[:]),
		&t.ID, &t.DisplayName, &t.Quota.SpansPerSecond, &t.Quota.BurstSpans, &t.Quota.RetentionDays, &t.CreatedAt, &deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return Key{}, Tenant{}, ErrNotFound
	}
	if err != nil {
		return Key{}, Tenant{}, err
	}
	t.CreatedAt = t.CreatedAt.UTC()
	if deleted.Valid {
		d := deleted.Time.UTC()
		t.DeletedAt = &d
	}
	return k, t, nil
}

func (p *Postgres) Audit(ctx context.Context, e AuditEntry) error {
	_, err := p.db.ExecContext(ctx, `INSERT INTO audit_log (at, actor_key_id, actor_tenant, action, tenant_id, target, detail) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		e.At, e.ActorKeyID, e.ActorTenant, e.Action, e.TenantID, e.Target, e.Detail)
	return err
}

func (p *Postgres) AuditLog(ctx context.Context, tenantID string, limit int) ([]AuditEntry, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT at, actor_key_id, actor_tenant, action, tenant_id, target, detail FROM audit_log WHERE tenant_id = $1 ORDER BY id DESC LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.At, &e.ActorKeyID, &e.ActorTenant, &e.Action, &e.TenantID, &e.Target, &e.Detail); err != nil {
			return nil, err
		}
		e.At = e.At.UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}
