// Package service is the real control plane (contract 7): tenants, API keys,
// quotas, and an audit log. The fake in controlplane/fake keeps working for
// tests; this is what runs in the cluster.
//
// Two halves, one process:
//
//	gRPC  KeyService.VerifyKey   the hot path; receivers and the query service call it
//	REST  /v1/tenants...         the admin API (contracts/controlplane/openapi.yaml)
//
// Keys are stored as SHA-256 hashes, never as text. A plain fast hash is
// right here: keys are 192 random bits made by us, not passwords chosen by
// people, so there is nothing for a slow hash to protect.
package service

import (
	"context"
	"errors"
	"sort"
	"sync"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
)

type Quota struct {
	SpansPerSecond float64 `json:"spans_per_second"` // 0 = no limit
	BurstSpans     uint32  `json:"burst_spans"`
	RetentionDays  uint32  `json:"retention_days"`
}

type Tenant struct {
	ID          string     `json:"tenant_id"`
	DisplayName string     `json:"display_name"`
	Quota       Quota      `json:"quota"`
	CreatedAt   time.Time  `json:"created_at"`
	DeletedAt   *time.Time `json:"deleted_at"`
}

type Key struct {
	ID        string     `json:"key_id"`
	TenantID  string     `json:"-"`
	Name      string     `json:"name"`
	Scopes    []string   `json:"scopes"` // ingest | query | admin
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt *time.Time `json:"expires_at"` // set while a rotated-out key is in its grace period
	RevokedAt *time.Time `json:"-"`
	Hash      [32]byte   `json:"-"` // sha256 of the raw key
}

func (k Key) has(scope string) bool {
	for _, s := range k.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// usable says whether the key works at time now.
func (k Key) usable(now time.Time) bool {
	return k.RevokedAt == nil && (k.ExpiresAt == nil || now.Before(*k.ExpiresAt))
}

// AuditEntry is one row of the audit log: who changed what.
type AuditEntry struct {
	At          time.Time `json:"at"`
	ActorKeyID  string    `json:"actor_key_id"` // "root" for the bootstrap key
	ActorTenant string    `json:"actor_tenant"`
	Action      string    `json:"action"` // tenant.create, key.rotate, ...
	TenantID    string    `json:"tenant_id"`
	Target      string    `json:"target"` // key id, or "" for the tenant itself
	Detail      string    `json:"detail"` // small JSON, never a raw key
}

// Store is the control plane's database. Postgres in the cluster (pgstore.go),
// memory for tests and the laptop profile.
type Store interface {
	CreateTenant(ctx context.Context, t Tenant) error
	GetTenant(ctx context.Context, id string) (Tenant, error)
	ListTenants(ctx context.Context) ([]Tenant, error)
	UpdateTenant(ctx context.Context, t Tenant) error
	CreateKey(ctx context.Context, k Key) error
	GetKey(ctx context.Context, tenantID, keyID string) (Key, error)
	ListKeys(ctx context.Context, tenantID string) ([]Key, error) // not revoked
	UpdateKey(ctx context.Context, k Key) error                   // expiry and revocation only
	// KeyByHash is the hot-path lookup. It returns the key and its tenant,
	// whatever state they are in; the caller decides if the key still works.
	KeyByHash(ctx context.Context, hash [32]byte) (Key, Tenant, error)
	Audit(ctx context.Context, e AuditEntry) error
	AuditLog(ctx context.Context, tenantID string, limit int) ([]AuditEntry, error)
	Close() error
}

// Mem is the in-memory Store.
type Mem struct {
	mu      sync.RWMutex
	tenants map[string]Tenant
	keys    map[string]Key // by key id
	audit   []AuditEntry
}

func NewMem() *Mem { return &Mem{tenants: map[string]Tenant{}, keys: map[string]Key{}} }

func (m *Mem) CreateTenant(_ context.Context, t Tenant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tenants[t.ID]; ok {
		return ErrExists
	}
	m.tenants[t.ID] = t
	return nil
}

func (m *Mem) GetTenant(_ context.Context, id string) (Tenant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tenants[id]
	if !ok {
		return Tenant{}, ErrNotFound
	}
	return t, nil
}

func (m *Mem) ListTenants(_ context.Context) ([]Tenant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Tenant, 0, len(m.tenants))
	for _, t := range m.tenants {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (m *Mem) UpdateTenant(_ context.Context, t Tenant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.tenants[t.ID]; !ok {
		return ErrNotFound
	}
	m.tenants[t.ID] = t
	return nil
}

func (m *Mem) CreateKey(_ context.Context, k Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.keys[k.ID]; ok {
		return ErrExists
	}
	for _, o := range m.keys {
		if o.Hash == k.Hash {
			return ErrExists
		}
	}
	m.keys[k.ID] = k
	return nil
}

func (m *Mem) GetKey(_ context.Context, tenantID, keyID string) (Key, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	k, ok := m.keys[keyID]
	if !ok || k.TenantID != tenantID {
		return Key{}, ErrNotFound
	}
	return k, nil
}

func (m *Mem) ListKeys(_ context.Context, tenantID string) ([]Key, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Key
	for _, k := range m.keys {
		if k.TenantID == tenantID && k.RevokedAt == nil {
			out = append(out, k)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (m *Mem) UpdateKey(_ context.Context, k Key) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.keys[k.ID]
	if !ok || old.TenantID != k.TenantID {
		return ErrNotFound
	}
	old.ExpiresAt, old.RevokedAt = k.ExpiresAt, k.RevokedAt
	m.keys[k.ID] = old
	return nil
}

func (m *Mem) KeyByHash(_ context.Context, hash [32]byte) (Key, Tenant, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, k := range m.keys {
		if k.Hash == hash {
			return k, m.tenants[k.TenantID], nil
		}
	}
	return Key{}, Tenant{}, ErrNotFound
}

func (m *Mem) Audit(_ context.Context, e AuditEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audit = append(m.audit, e)
	return nil
}

func (m *Mem) AuditLog(_ context.Context, tenantID string, limit int) ([]AuditEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []AuditEntry
	for i := len(m.audit) - 1; i >= 0 && len(out) < limit; i-- {
		if m.audit[i].TenantID == tenantID {
			out = append(out, m.audit[i])
		}
	}
	return out, nil
}

func (m *Mem) Close() error { return nil }
