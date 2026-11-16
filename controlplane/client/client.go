// Package client is how receivers and the query service ask the control
// plane about an API key. It owns the caching and failure rules from
// contract 7 (contracts/controlplane/README.md):
//
//   - valid keys cached for the TTL the server gives (default 60 s)
//   - unknown keys cached for 10 s
//   - control plane down: known keys keep working for up to 10 min (fail-open),
//     unknown keys are rejected (fail-closed)
package client

import (
	"context"
	"crypto/sha256"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
)

const (
	DefaultTTL  = 60 * time.Second
	NegativeTTL = 10 * time.Second
	MaxStale    = 10 * time.Minute
)

// Grant is what a valid key allows.
type Grant struct {
	Tenant string
	KeyID  string
	Scopes []cpv1.Scope
	Quota  *cpv1.Quota
}

func (g Grant) Has(s cpv1.Scope) bool {
	for _, x := range g.Scopes {
		if x == s {
			return true
		}
	}
	return false
}

type cached struct {
	grant   *Grant // nil = known-bad key
	fresh   time.Time
	fetched time.Time
}

type Client struct {
	rpc     cpv1.KeyServiceClient
	timeout time.Duration
	now     func() time.Time

	mu    sync.Mutex
	cache map[[32]byte]cached

	staleHits prometheus.Counter
	errors    prometheus.Counter
}

// New wraps a KeyService client. reg may be nil.
func New(rpc cpv1.KeyServiceClient, reg prometheus.Registerer) *Client {
	c := &Client{
		rpc: rpc, timeout: 500 * time.Millisecond, now: time.Now,
		cache: map[[32]byte]cached{},
		staleHits: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "clew_controlplane_client_stale_hits_total",
			Help: "Answers served from an expired cache entry because the control plane was down.",
		}),
		errors: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "clew_controlplane_client_errors_total",
			Help: "Failed VerifyKey calls.",
		}),
	}
	if reg != nil {
		reg.MustRegister(c.staleHits, c.errors)
	}
	return c
}

// Verify returns the grant for a key, or nil if the key is not allowed.
func (c *Client) Verify(ctx context.Context, apiKey string) *Grant {
	if apiKey == "" {
		return nil
	}
	h := sha256.Sum256([]byte(apiKey))
	now := c.now()

	c.mu.Lock()
	e, have := c.cache[h]
	c.mu.Unlock()
	if have && now.Before(e.fresh) {
		return e.grant
	}

	cctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	resp, err := c.rpc.VerifyKey(cctx, &cpv1.VerifyKeyRequest{ApiKey: apiKey})
	if err != nil {
		c.errors.Inc()
		// Fail-open only for keys we already knew were good, and only for a while.
		if have && e.grant != nil && now.Sub(e.fetched) < MaxStale {
			c.staleHits.Inc()
			return e.grant
		}
		return nil
	}

	ne := cached{fetched: now}
	if resp.GetValid() {
		ttl := time.Duration(resp.GetCacheTtlSeconds()) * time.Second
		if ttl <= 0 {
			ttl = DefaultTTL
		}
		ne.grant = &Grant{Tenant: resp.GetTenantId(), KeyID: resp.GetKeyId(), Scopes: resp.GetScopes(), Quota: resp.GetQuota()}
		ne.fresh = now.Add(ttl)
	} else {
		ne.fresh = now.Add(NegativeTTL)
	}
	c.mu.Lock()
	c.cache[h] = ne
	c.mu.Unlock()
	return ne.grant
}

// Tenant matches the receiver's ingest.Authenticator interface, so the
// receiver can switch from static keys to the control plane with one line.
func (c *Client) Tenant(apiKey string) (string, bool) {
	g := c.Verify(context.Background(), apiKey)
	if g == nil || !g.Has(cpv1.Scope_SCOPE_INGEST) {
		return "", false
	}
	return g.Tenant, true
}

// TenantQuota matches the receiver's ingest.QuotaAuthenticator: the tenant
// and its span rate limit in one cached lookup.
func (c *Client) TenantQuota(apiKey string) (tenant string, spansPerSec float64, burst int, ok bool) {
	g := c.Verify(context.Background(), apiKey)
	if g == nil || !g.Has(cpv1.Scope_SCOPE_INGEST) {
		return "", 0, 0, false
	}
	return g.Tenant, g.Quota.GetSpansPerSecond(), int(g.Quota.GetBurstSpans()), true
}
