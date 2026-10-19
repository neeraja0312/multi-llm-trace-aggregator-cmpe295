package ingest

import (
	"crypto/sha256"
	"fmt"
	"strings"
)

// Authenticator turns an API key into a tenant id.
// The real one will call the control plane (contract 7). Until then we use
// a static key map, which is enough for the skeleton and load tests.
type Authenticator interface {
	Tenant(apiKey string) (tenant string, ok bool)
}

type QuotaAuthenticator interface {
	TenantQuota(apiKey string) (tenant string, spansPerSec float64, burst int, ok bool)
}

// StaticAuth holds sha256(key) -> tenant. Keys are never kept in plain text.
type StaticAuth struct {
	keys map[[32]byte]string
}

// ParseStaticKeys reads "key1=tenantA,key2=tenantB".
func ParseStaticKeys(spec string) (*StaticAuth, error) {
	a := &StaticAuth{keys: map[[32]byte]string{}}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, tenant, ok := strings.Cut(pair, "=")
		if !ok || key == "" || tenant == "" {
			return nil, fmt.Errorf("bad CLEW_TENANT_KEYS entry %q, want key=tenant", pair)
		}
		a.keys[sha256.Sum256([]byte(key))] = tenant
	}
	if len(a.keys) == 0 {
		return nil, fmt.Errorf("CLEW_AUTH_MODE=static but CLEW_TENANT_KEYS is empty")
	}
	return a, nil
}

func (a *StaticAuth) Tenant(apiKey string) (string, bool) {
	if apiKey == "" {
		return "", false
	}
	// We look up by hash, so lookup timing says nothing about the real key.
	t, ok := a.keys[sha256.Sum256([]byte(apiKey))]
	return t, ok
}

// NoAuth puts everything in one tenant. Local dev only; main() logs a warning.
type NoAuth struct{ TenantID string }

func (n NoAuth) Tenant(string) (string, bool) { return n.TenantID, true }

// APIKeyFromHeader accepts "Bearer <key>" or a bare key.
func APIKeyFromHeader(authorization, xAPIKey string) string {
	if xAPIKey != "" {
		return strings.TrimSpace(xAPIKey)
	}
	v := strings.TrimSpace(authorization)
	if len(v) > 7 && strings.EqualFold(v[:7], "bearer ") {
		return strings.TrimSpace(v[7:])
	}
	return v
}
