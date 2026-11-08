package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
)

// Every test runs against the in-memory store, and against Postgres too when
// CLEW_TEST_POSTGRES_DSN is set (CI sets it; `make test-pg` does locally).
func eachStore(t *testing.T, fn func(t *testing.T, st Store)) {
	t.Run("mem", func(t *testing.T) { fn(t, NewMem()) })
	dsn := os.Getenv("CLEW_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Log("CLEW_TEST_POSTGRES_DSN not set: Postgres store not tested in this run")
		return
	}
	t.Run("postgres", func(t *testing.T) {
		pg, err := OpenPostgres(context.Background(), dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { pg.Close() })
		// Each test starts from empty tables.
		if _, err := pg.db.Exec(`TRUNCATE audit_log, api_keys, tenants`); err != nil {
			t.Fatal(err)
		}
		fn(t, pg)
	})
}

type harness struct {
	t    *testing.T
	svc  *Service
	http *httptest.Server
	now  time.Time
}

const rootKey = "root-key-for-tests"

func newHarness(t *testing.T, st Store) *harness {
	h := &harness{t: t, now: time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)}
	h.svc = &Service{Store: st, RootKeyHash: sha256.Sum256([]byte(rootKey)), Now: func() time.Time { return h.now }}
	h.http = httptest.NewServer(h.svc.Routes())
	t.Cleanup(h.http.Close)
	return h
}

// call makes an admin API call and decodes the JSON answer into a map.
func (h *harness) call(method, path, key string, body any) (int, map[string]any) {
	h.t.Helper()
	var rd *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, h.http.URL+path, rd)
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := h.http.Client().Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func (h *harness) must(want int, method, path, key string, body any) map[string]any {
	h.t.Helper()
	code, out := h.call(method, path, key, body)
	if code != want {
		h.t.Fatalf("%s %s: HTTP %d, want %d (%v)", method, path, code, want, out)
	}
	return out
}

func (h *harness) verify(key string) *cpv1.VerifyKeyResponse {
	h.t.Helper()
	resp, err := h.svc.VerifyKey(context.Background(), &cpv1.VerifyKeyRequest{ApiKey: key})
	if err != nil {
		h.t.Fatal(err)
	}
	return resp
}

// tenant creates a tenant and returns an admin key for it.
func (h *harness) tenant(id string, quota map[string]any) string {
	h.t.Helper()
	body := map[string]any{"tenant_id": id, "display_name": strings.ToUpper(id)}
	if quota != nil {
		body["quota"] = quota
	}
	h.must(201, "POST", "/v1/tenants", rootKey, body)
	out := h.must(201, "POST", "/v1/tenants/"+id+"/keys", rootKey, map[string]any{"name": "admin", "scopes": []string{"admin"}})
	return out["api_key"].(string)
}

// The whole life of a key: made, used, rotated with a grace period, revoked.
func TestKeyLifecycle(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		admin := h.tenant("acme", map[string]any{"spans_per_second": 5000, "burst_spans": 10000, "retention_days": 14})

		// The tenant's own admin key makes an ingest key.
		made := h.must(201, "POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "prod-ingest", "scopes": []string{"ingest"}})
		key, keyID := made["api_key"].(string), made["key_id"].(string)
		if !strings.HasPrefix(key, "clew_") || len(key) < 40 {
			t.Fatalf("key looks wrong: %q", key)
		}

		v := h.verify(key)
		if !v.Valid || v.TenantId != "acme" || v.KeyId != keyID || len(v.Scopes) != 1 || v.Scopes[0] != cpv1.Scope_SCOPE_INGEST {
			t.Fatalf("verify: %+v", v)
		}
		if v.Quota.SpansPerSecond != 5000 || v.Quota.BurstSpans != 10000 || v.Quota.RetentionDays != 14 || v.CacheTtlSeconds != 60 {
			t.Fatalf("quota/ttl: %+v ttl %d", v.Quota, v.CacheTtlSeconds)
		}
		if bad := h.verify(key + "x"); bad.Valid || bad.CacheTtlSeconds != 10 {
			t.Fatalf("unknown key: %+v", bad)
		}

		// Rotate with a 10 minute grace. Both keys work during it.
		rot := h.must(201, "POST", "/v1/tenants/acme/keys/"+keyID+"/rotate", admin, map[string]any{"grace_seconds": 600})
		newKey := rot["api_key"].(string)
		if newKey == key || rot["key_id"] == keyID || rot["name"] != "prod-ingest" {
			t.Fatalf("rotate gave %v", rot)
		}
		if !h.verify(key).Valid || !h.verify(newKey).Valid {
			t.Fatal("during the grace period both keys must work")
		}
		// Near the end of the grace period the old key's cache TTL shrinks,
		// so no caller keeps it alive past the deadline.
		h.now = h.now.Add(9*time.Minute + 45*time.Second)
		if v := h.verify(key); !v.Valid || v.CacheTtlSeconds > 16 {
			t.Fatalf("15 s before expiry: valid=%v ttl=%d, want ttl <= 16", v.Valid, v.CacheTtlSeconds)
		}
		h.now = h.now.Add(20 * time.Second)
		if h.verify(key).Valid {
			t.Fatal("old key still valid after the grace period")
		}
		if !h.verify(newKey).Valid {
			t.Fatal("new key stopped working")
		}

		// Revoke the new one.
		h.must(204, "DELETE", "/v1/tenants/acme/keys/"+rot["key_id"].(string), admin, nil)
		if h.verify(newKey).Valid {
			t.Fatal("revoked key still valid")
		}
		h.must(404, "DELETE", "/v1/tenants/acme/keys/"+rot["key_id"].(string), admin, nil)

		// The list never shows a raw key or a revoked key.
		list := h.must(200, "GET", "/v1/tenants/acme/keys", admin, nil)
		raw, _ := json.Marshal(list)
		if strings.Contains(string(raw), "clew_") || strings.Contains(string(raw), "api_key") {
			t.Fatalf("key list leaks a secret: %s", raw)
		}
		if strings.Contains(string(raw), rot["key_id"].(string)) {
			t.Error("revoked key is still listed")
		}
	})
}

// One tenant's admin cannot see or change another tenant. It gets 404, the
// same as for a tenant that does not exist.
func TestTenantAdminsAreFencedIn(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		acme := h.tenant("acme", nil)
		globex := h.tenant("globex", nil)
		globexKey := h.must(201, "POST", "/v1/tenants/globex/keys", globex, map[string]any{"name": "k", "scopes": []string{"ingest"}})

		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"GET", "/v1/tenants/globex", nil},
			{"PATCH", "/v1/tenants/globex", map[string]any{"display_name": "pwned"}},
			{"GET", "/v1/tenants/globex/keys", nil},
			{"POST", "/v1/tenants/globex/keys", map[string]any{"name": "x", "scopes": []string{"admin"}}},
			{"POST", "/v1/tenants/globex/keys/" + globexKey["key_id"].(string) + "/rotate", nil},
			{"DELETE", "/v1/tenants/globex/keys/" + globexKey["key_id"].(string), nil},
			{"GET", "/v1/tenants/no-such-tenant", nil},
		} {
			if code, out := h.call(c.method, c.path, acme, c.body); code != 404 {
				t.Errorf("acme admin: %s %s gave HTTP %d (%v), want 404", c.method, c.path, code, out)
			}
		}
		// acme's key id cannot be used through globex's path either.
		acmeKey := h.must(201, "POST", "/v1/tenants/acme/keys", acme, map[string]any{"name": "k", "scopes": []string{"query"}})
		h.must(404, "DELETE", "/v1/tenants/globex/keys/"+acmeKey["key_id"].(string), globex, nil)
		if !h.verify(acmeKey["api_key"].(string)).Valid {
			t.Fatal("globex revoked acme's key")
		}

		// Listing tenants shows only your own.
		list := h.must(200, "GET", "/v1/tenants", acme, nil)
		if ts := list["tenants"].([]any); len(ts) != 1 || ts[0].(map[string]any)["tenant_id"] != "acme" {
			t.Errorf("acme sees tenants %v", ts)
		}
		if ts := h.must(200, "GET", "/v1/tenants", rootKey, nil)["tenants"].([]any); len(ts) != 2 {
			t.Errorf("root sees %d tenants, want 2", len(ts))
		}

		// Only root creates tenants, deletes them, or changes a quota.
		h.must(403, "POST", "/v1/tenants", acme, map[string]any{"tenant_id": "evil", "display_name": "x"})
		h.must(403, "DELETE", "/v1/tenants/acme", acme, nil)
		h.must(403, "PATCH", "/v1/tenants/acme", acme, map[string]any{"quota": map[string]any{"spans_per_second": 0}})
		h.must(200, "PATCH", "/v1/tenants/acme", acme, map[string]any{"display_name": "Acme Corp"})
	})
}

func TestWhoMayCallTheAdminAPI(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		admin := h.tenant("acme", nil)
		ingest := h.must(201, "POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "i", "scopes": []string{"ingest", "query"}})["api_key"].(string)

		h.must(401, "GET", "/v1/tenants", "", nil)
		h.must(401, "GET", "/v1/tenants", "not-a-key", nil)
		h.must(403, "GET", "/v1/tenants", ingest, nil) // real key, no admin scope

		// The root key runs the admin API and nothing else: it is not a tenant
		// key, so it can neither send spans nor read traces.
		if h.verify(rootKey).Valid {
			t.Fatal("VerifyKey accepted the root key")
		}
	})
}

// Deleting a tenant turns all of its keys off at once.
func TestDeletedTenantKeysStopWorking(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		admin := h.tenant("acme", nil)
		key := h.must(201, "POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "k", "scopes": []string{"ingest"}})["api_key"].(string)
		h.must(204, "DELETE", "/v1/tenants/acme", rootKey, nil)

		if h.verify(key).Valid {
			t.Fatal("key of a deleted tenant still valid")
		}
		h.must(401, "GET", "/v1/tenants/acme", admin, nil) // its admin key is dead too
		h.must(404, "GET", "/v1/tenants/acme", rootKey, nil)
		h.must(409, "POST", "/v1/tenants", rootKey, map[string]any{"tenant_id": "acme", "display_name": "again"}) // the id is not reused
	})
}

// Every change is in the audit log, and no raw key ever is.
func TestAuditLog(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		admin := h.tenant("acme", nil)
		made := h.must(201, "POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "k", "scopes": []string{"ingest"}})
		rot := h.must(201, "POST", "/v1/tenants/acme/keys/"+made["key_id"].(string)+"/rotate", admin, nil)
		h.must(204, "DELETE", "/v1/tenants/acme/keys/"+rot["key_id"].(string), admin, nil)
		h.must(200, "PATCH", "/v1/tenants/acme", rootKey, map[string]any{"quota": map[string]any{"spans_per_second": 100}})
		h.must(200, "GET", "/v1/tenants/acme", admin, nil) // reads are not audited

		log, err := st.AuditLog(context.Background(), "acme", 100)
		if err != nil {
			t.Fatal(err)
		}
		var actions []string
		for i := len(log) - 1; i >= 0; i-- { // newest first -> oldest first
			actions = append(actions, log[i].Action)
			for _, secret := range []string{admin, made["api_key"].(string), rot["api_key"].(string)} {
				if strings.Contains(log[i].Detail, secret) || strings.Contains(log[i].Target, secret) {
					t.Fatalf("audit entry %q contains a raw key", log[i].Action)
				}
			}
		}
		want := "tenant.create key.create key.create key.rotate key.revoke tenant.update"
		if got := strings.Join(actions, " "); got != want {
			t.Fatalf("audit actions:\n got %s\nwant %s", got, want)
		}
		if log[0].ActorKeyID != "root" || log[1].ActorTenant != "acme" || log[1].ActorKeyID == "" {
			t.Errorf("actors: newest %+v, before it %+v", log[0], log[1])
		}
	})
}

func TestBadInputIsRejected(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		admin := h.tenant("acme", nil)
		for name, c := range map[string]struct {
			method, path, key string
			body              any
			want              int
		}{
			"bad tenant id":      {"POST", "/v1/tenants", rootKey, map[string]any{"tenant_id": "Has Spaces", "display_name": "x"}, 400},
			"no display name":    {"POST", "/v1/tenants", rootKey, map[string]any{"tenant_id": "ok-id"}, 400},
			"duplicate tenant":   {"POST", "/v1/tenants", rootKey, map[string]any{"tenant_id": "acme", "display_name": "x"}, 409},
			"retention too long": {"POST", "/v1/tenants", rootKey, map[string]any{"tenant_id": "t2", "display_name": "x", "quota": map[string]any{"retention_days": 9999}}, 400},
			"negative rate":      {"PATCH", "/v1/tenants/acme", rootKey, map[string]any{"quota": map[string]any{"spans_per_second": -1}}, 400},
			"unknown scope":      {"POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "k", "scopes": []string{"superuser"}}, 400},
			"no scopes":          {"POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "k", "scopes": []string{}}, 400},
			"unknown field":      {"POST", "/v1/tenants/acme/keys", admin, map[string]any{"name": "k", "scopes": []string{"ingest"}, "tenant_id": "globex"}, 400},
			"grace too long":     {"POST", "/v1/tenants/acme/keys/k_x/rotate", admin, map[string]any{"grace_seconds": 99999999}, 404},
			"rotate unknown key": {"POST", "/v1/tenants/acme/keys/k_nope/rotate", admin, nil, 404},
		} {
			if code, out := h.call(c.method, c.path, c.key, c.body); code != c.want {
				t.Errorf("%s: HTTP %d, want %d (%v)", name, code, c.want, out)
			}
		}
	})
}

// Seeding is safe to run on every start, and seeded keys verify.
func TestSeedIsIdempotent(t *testing.T) {
	eachStore(t, func(t *testing.T, st Store) {
		h := newHarness(t, st)
		for i := 0; i < 2; i++ {
			if err := Seed(context.Background(), st, "dev-key=dev,acme-key=acme:5000", h.now); err != nil {
				t.Fatalf("seed run %d: %v", i+1, err)
			}
		}
		v := h.verify("acme-key")
		if !v.Valid || v.TenantId != "acme" || v.Quota.SpansPerSecond != 5000 || len(v.Scopes) != 2 {
			t.Fatalf("%+v", v)
		}
		if ts, _ := st.ListTenants(context.Background()); len(ts) != 2 {
			t.Fatalf("%d tenants after seeding twice", len(ts))
		}
		if err := Seed(context.Background(), st, "nonsense", h.now); err == nil {
			t.Error("bad seed spec accepted")
		}
	})
}

// The store never holds a raw key, only its hash.
func TestRawKeysAreNotStored(t *testing.T) {
	st := NewMem()
	h := newHarness(t, st)
	admin := h.tenant("acme", nil)
	dump := fmt.Sprintf("%+v %+v %+v", st.tenants, st.keys, st.audit)
	if strings.Contains(dump, admin) || strings.Contains(dump, strings.TrimPrefix(admin, "clew_")) {
		t.Fatal("the raw admin key is somewhere in the store")
	}
}
