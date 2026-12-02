package client

import (
	"context"
	"errors"
	"testing"
	"time"

	"google.golang.org/grpc"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/controlplane/fake"
)

// rpc adapts the fake server to the client interface, and can be switched off.
type rpc struct {
	svc   *fake.KeyService
	down  bool
	calls int
}

func (r *rpc) VerifyKey(ctx context.Context, in *cpv1.VerifyKeyRequest, _ ...grpc.CallOption) (*cpv1.VerifyKeyResponse, error) {
	r.calls++
	if r.down {
		return nil, errors.New("control plane unreachable")
	}
	return r.svc.VerifyKey(ctx, in)
}

func setup() (*Client, *rpc, *time.Time) {
	svc := fake.New()
	svc.Add("good", "acme", 1000)
	svc.Add("reader", "acme", 0, cpv1.Scope_SCOPE_QUERY)
	r := &rpc{svc: svc}
	c := New(r, nil)
	now := time.Unix(1000, 0)
	c.now = func() time.Time { return now }
	return c, r, &now
}

func TestValidKeyIsCached(t *testing.T) {
	c, r, _ := setup()
	if ten, ok := c.Tenant("good"); !ok || ten != "acme" {
		t.Fatalf("good key: %q %v", ten, ok)
	}
	c.Tenant("good")
	if r.calls != 1 {
		t.Fatalf("%d calls, want 1 (second should be cached)", r.calls)
	}
}

func TestIngestNeedsIngestScope(t *testing.T) {
	c, _, _ := setup()
	if _, ok := c.Tenant("reader"); ok {
		t.Fatal("query-only key allowed to ingest")
	}
}

func TestUnknownKeyCachedBriefly(t *testing.T) {
	c, r, now := setup()
	c.Tenant("nope")
	c.Tenant("nope")
	if r.calls != 1 {
		t.Fatalf("negative answer not cached: %d calls", r.calls)
	}
	*now = now.Add(NegativeTTL + time.Second)
	c.Tenant("nope")
	if r.calls != 2 {
		t.Fatalf("negative cache did not expire: %d calls", r.calls)
	}
}

func TestOutageFailsOpenForKnownKeysOnly(t *testing.T) {
	c, r, now := setup()
	c.Tenant("good")
	r.down = true
	*now = now.Add(DefaultTTL + time.Second) // cache expired, control plane down

	if _, ok := c.Tenant("good"); !ok {
		t.Error("known key rejected during outage (should fail open)")
	}
	if _, ok := c.Tenant("never-seen"); ok {
		t.Error("unknown key accepted during outage (should fail closed)")
	}
	*now = now.Add(MaxStale)
	if _, ok := c.Tenant("good"); ok {
		t.Error("known key still accepted after MaxStale")
	}
}

func TestRevokeTakesEffectAfterTTL(t *testing.T) {
	c, r, now := setup()
	c.Tenant("good")
	r.svc.Revoke("good")
	if _, ok := c.Tenant("good"); !ok {
		t.Error("revoked key should still work until the TTL ends (documented trade)")
	}
	*now = now.Add(DefaultTTL + time.Second)
	if _, ok := c.Tenant("good"); ok {
		t.Error("revoked key still works after TTL")
	}
}
