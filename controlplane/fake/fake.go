// Package fake is the day-one stand-in for the control plane (contract 7).
// In-memory, no database. Tests and the local profile use it until the real
// service lands in sprint S3.
package fake

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
)

type entry struct {
	tenant string
	keyID  string
	scopes []cpv1.Scope
	quota  *cpv1.Quota
}

// KeyService implements the gRPC KeyService from memory.
type KeyService struct {
	cpv1.UnimplementedKeyServiceServer

	mu   sync.RWMutex
	keys map[[32]byte]entry
	TTL  uint32 // cache_ttl_seconds to hand out; 60 if zero
}

func New() *KeyService { return &KeyService{keys: map[[32]byte]entry{}} }

// Add registers a key. spansPerSec 0 means no limit.
func (s *KeyService) Add(apiKey, tenant string, spansPerSec float64, scopes ...cpv1.Scope) {
	if len(scopes) == 0 {
		scopes = []cpv1.Scope{cpv1.Scope_SCOPE_INGEST, cpv1.Scope_SCOPE_QUERY}
	}
	h := sha256.Sum256([]byte(apiKey))
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys[h] = entry{
		tenant: tenant,
		keyID:  "k_" + hex.EncodeToString(h[:4]),
		scopes: scopes,
		quota:  &cpv1.Quota{SpansPerSecond: spansPerSec, BurstSpans: uint32(2 * spansPerSec), RetentionDays: 30},
	}
}

// Revoke removes a key.
func (s *KeyService) Revoke(apiKey string) {
	h := sha256.Sum256([]byte(apiKey))
	s.mu.Lock()
	delete(s.keys, h)
	s.mu.Unlock()
}

// Load reads "key=tenant[:spans_per_sec],..." — the same shape as the
// receiver's CLEW_TENANT_KEYS, plus an optional rate.
func (s *KeyService) Load(spec string) error {
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, rest, ok := strings.Cut(pair, "=")
		if !ok || key == "" || rest == "" {
			return fmt.Errorf("bad entry %q, want key=tenant[:rate]", pair)
		}
		tenant, rateStr, hasRate := strings.Cut(rest, ":")
		var rate float64
		if hasRate {
			r, err := strconv.ParseFloat(rateStr, 64)
			if err != nil {
				return fmt.Errorf("bad rate in %q: %w", pair, err)
			}
			rate = r
		}
		s.Add(key, tenant, rate)
	}
	return nil
}

func (s *KeyService) VerifyKey(_ context.Context, req *cpv1.VerifyKeyRequest) (*cpv1.VerifyKeyResponse, error) {
	ttl := s.TTL
	if ttl == 0 {
		ttl = 60
	}
	s.mu.RLock()
	e, ok := s.keys[sha256.Sum256([]byte(req.GetApiKey()))]
	s.mu.RUnlock()
	if !ok {
		return &cpv1.VerifyKeyResponse{Valid: false, CacheTtlSeconds: 10}, nil
	}
	return &cpv1.VerifyKeyResponse{
		Valid: true, TenantId: e.tenant, KeyId: e.keyID,
		Scopes: e.scopes, Quota: e.quota, CacheTtlSeconds: ttl,
	}, nil
}
