// Package ingest is everything the receiver does between "request decoded"
// and "client gets an answer": auth, rate limit, backpressure, split by
// trace, produce to Redpanda, wait for the ack.
//
// It knows nothing about gRPC or HTTP. The otlp package maps its errors to
// status codes.
package ingest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	coltracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/policy"
)

const SchemaVersion = 1

// RejectKind says why a request was turned away. Each maps to one status code.
type RejectKind int

const (
	RejectUnauthenticated RejectKind = iota // 401 / UNAUTHENTICATED
	RejectRateLimited                       // 429 / RESOURCE_EXHAUSTED, retry later
	RejectOverloaded                        // 503 / UNAVAILABLE, retry later
	RejectTooLarge                          // 413 / INVALID_ARGUMENT, don't retry
	RejectProduceFailed                     // 503 / UNAVAILABLE, retry later
)

type RejectError struct {
	Kind       RejectKind
	RetryAfter time.Duration
	Err        error
}

func (e *RejectError) Error() string { return fmt.Sprintf("ingest rejected (%d): %v", e.Kind, e.Err) }
func (e *RejectError) Unwrap() error { return e.Err }

// Producer sends envelopes and returns once every one is acked (or one failed).
type Producer interface {
	ProduceAndWait(ctx context.Context, envs []*envelopev1.Envelope) error
}

type Result struct {
	Tenant   string
	Accepted int
	Rejected int // bad trace ids; reported back as OTLP partial success
}

type Pipeline struct {
	Auth       Authenticator
	Policies   *policy.Set
	Limiter    *TenantLimiter
	Admission  *Admission
	Producer   Producer
	ReceiverID string
	Metrics    *Metrics
	Now        func() time.Time
}

// Export handles one OTLP export request. wireSize is the request's
// serialized size; it is what admission control counts.
func (p *Pipeline) Export(ctx context.Context, apiKey string, req *coltracepb.ExportTraceServiceRequest, wireSize int, protocol string) (Result, error) {
	var tenant string
	var ok bool
	var rate float64
	var burst int
	quota, hasQuota := p.Auth.(QuotaAuthenticator)
	if hasQuota {
		tenant, rate, burst, ok = quota.TenantQuota(apiKey)
	} else {
		tenant, ok = p.Auth.Tenant(apiKey)
	}
	if !ok {
		p.Metrics.reject("", "unauthenticated", 0)
		return Result{}, &RejectError{Kind: RejectUnauthenticated, Err: errors.New("missing or unknown API key")}
	}

	n := CountSpans(req.GetResourceSpans())
	if n == 0 {
		return Result{Tenant: tenant}, nil
	}

	var allowed bool
	var wait time.Duration
	if hasQuota {
		allowed, wait = p.Limiter.AllowQuota(tenant, n, rate, burst)
	} else {
		allowed, wait = p.Limiter.Allow(tenant, n)
	}
	if !allowed {
		p.Metrics.reject(tenant, "rate_limited", n)
		return Result{Tenant: tenant}, &RejectError{Kind: RejectRateLimited, RetryAfter: wait, Err: fmt.Errorf("tenant %s over its span rate", tenant)}
	}

	size := int64(wireSize)
	if size > p.Admission.Max() {
		p.Metrics.reject(tenant, "too_large", n)
		return Result{Tenant: tenant}, &RejectError{Kind: RejectTooLarge, Err: fmt.Errorf("request is %d bytes, limit is %d", size, p.Admission.Max())}
	}
	if !p.Admission.TryAcquire(size) {
		p.Metrics.reject(tenant, "overloaded", n)
		return Result{Tenant: tenant}, &RejectError{Kind: RejectOverloaded, RetryAfter: time.Second, Err: errors.New("receiver at its in-flight byte limit")}
	}
	p.Metrics.inflight.Add(float64(size))
	defer func() {
		p.Admission.Release(size)
		p.Metrics.inflight.Sub(float64(size))
	}()

	batches, bad := SplitByTrace(req.GetResourceSpans())
	if bad > 0 {
		p.Metrics.reject(tenant, "bad_trace_id", bad)
	}

	now := p.now()
	batchID := newBatchID()
	envs := make([]*envelopev1.Envelope, 0, len(batches))
	accepted := 0
	var rules *policy.Compiled
	if p.Policies != nil {
		rules = p.Policies.For(tenant)
	}
	for _, b := range batches {
		if rules != nil {
			if !rules.Keep(b.TraceID) {
				p.Metrics.sampled.WithLabelValues(tenant).Add(float64(b.SpanCount))
				continue
			}
			if rules.Redacts() {
				b.Data = proto.CloneOf(b.Data)
				counts := make(policy.Counts)
				for _, resource := range b.Data.ResourceSpans {
					if resource.Resource != nil {
						resource.Resource.Attributes = rules.RedactAttributes(resource.Resource.Attributes, counts)
					}
					for _, scope := range resource.ScopeSpans {
						if scope.Scope != nil {
							scope.Scope.Attributes = rules.RedactAttributes(scope.Scope.Attributes, counts)
						}
						for _, span := range scope.Spans {
							rules.RedactSpan(span, counts)
						}
					}
				}
			}
		}
		raw, err := proto.Marshal(b.Data)
		if err != nil {
			return Result{Tenant: tenant}, fmt.Errorf("marshal trace batch: %w", err)
		}
		envs = append(envs, &envelopev1.Envelope{
			SchemaVersion:    SchemaVersion,
			TenantId:         tenant,
			TraceId:          b.TraceID,
			ReceivedUnixNano: uint64(now.UnixNano()),
			ReceiverId:       p.ReceiverID,
			BatchId:          batchID,
			OtlpTracesData:   raw,
			SpanCount:        uint32(b.SpanCount),
		})
		accepted += b.SpanCount
	}

	if len(envs) > 0 {
		if err := p.Producer.ProduceAndWait(ctx, envs); err != nil {
			p.Metrics.reject(tenant, "produce_failed", accepted)
			return Result{Tenant: tenant}, &RejectError{Kind: RejectProduceFailed, RetryAfter: time.Second, Err: err}
		}
	}

	p.Metrics.accepted.WithLabelValues(tenant, protocol).Add(float64(accepted))
	return Result{Tenant: tenant, Accepted: accepted, Rejected: bad}, nil
}

func (p *Pipeline) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func newBatchID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
