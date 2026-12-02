package ingest

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"
	"golang.org/x/time/rate"
)

// TenantLimiter is a token bucket per tenant, counted in spans.
// Rate 0 means no limit.
type TenantLimiter struct {
	defaultRate  float64
	defaultBurst int
	overrides    map[string]float64

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

func NewTenantLimiter(defaultRate float64, defaultBurst int, overrides map[string]float64) *TenantLimiter {
	return &TenantLimiter{
		defaultRate:  defaultRate,
		defaultBurst: defaultBurst,
		overrides:    overrides,
		limiters:     map[string]*rate.Limiter{},
	}
}

// Allow takes n spans from the tenant's bucket. If it can't, it returns
// how long the client should wait before retrying.
func (t *TenantLimiter) Allow(tenant string, n int) (ok bool, retryAfter time.Duration) {
	r := t.defaultRate
	if override, ok := t.overrides[tenant]; ok {
		r = override
	}
	return t.AllowQuota(tenant, n, r, t.defaultBurst)
}

func (t *TenantLimiter) AllowQuota(tenant string, n int, r float64, burst int) (bool, time.Duration) {
	l := t.limiter(tenant, r, burst)
	if l == nil {
		return true, 0
	}
	reservation := l.ReserveN(time.Now(), n)
	if !reservation.OK() {
		// The request is bigger than the whole bucket. Waiting won't help.
		return false, time.Second
	}
	if d := reservation.Delay(); d > 0 {
		reservation.Cancel() // give the tokens back; we are rejecting
		return false, d
	}
	return true, 0
}

func (t *TenantLimiter) limiter(tenant string, r float64, burst int) *rate.Limiter {
	if r <= 0 {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if burst <= 0 {
		burst = max(1, int(2*r))
	}
	l := t.limiters[tenant]
	if l == nil {
		l = rate.NewLimiter(rate.Limit(r), burst)
		t.limiters[tenant] = l
	} else {
		if l.Limit() != rate.Limit(r) {
			l.SetLimit(rate.Limit(r))
		}
		if l.Burst() != burst {
			l.SetBurst(burst)
		}
	}
	return l
}

// ParseRateOverrides reads "tenantA=1000,tenantB=50000".
func ParseRateOverrides(spec string) (map[string]float64, error) {
	out := map[string]float64{}
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		tenant, v, ok := strings.Cut(pair, "=")
		if !ok {
			return nil, fmt.Errorf("bad rate override %q, want tenant=spans_per_sec", pair)
		}
		f, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil, fmt.Errorf("bad rate override %q: %w", pair, err)
		}
		out[tenant] = f
	}
	return out, nil
}

// Admission caps the bytes we hold in memory while waiting for Redpanda acks.
// When the cap is hit we reject at once instead of queueing. That is the
// backpressure: the client's OTLP exporter sees 503/UNAVAILABLE and retries later.
type Admission struct {
	max int64
	sem *semaphore.Weighted
}

func NewAdmission(maxBytes int64) *Admission {
	return &Admission{max: maxBytes, sem: semaphore.NewWeighted(maxBytes)}
}

// TryAcquire never blocks.
func (a *Admission) TryAcquire(n int64) bool {
	if n > a.max {
		return false
	}
	return a.sem.TryAcquire(n)
}

func (a *Admission) Release(n int64) { a.sem.Release(n) }

func (a *Admission) Max() int64 { return a.max }
