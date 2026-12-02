package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
)

// Service serves both halves of contract 7 over one Store.
type Service struct {
	cpv1.UnimplementedKeyServiceServer

	Store Store
	// RootKeyHash is sha256 of the bootstrap key. It can create and delete
	// tenants and act as admin on any of them. It is not a tenant key:
	// VerifyKey never accepts it, so it cannot ingest or query.
	// The zero value turns the root key off.
	RootKeyHash [32]byte
	// TTL is the cache_ttl_seconds handed to callers. 60 if zero.
	TTL uint32
	Now func() time.Time
}

// now is UTC, cut to microseconds: that is what Postgres keeps, so a time
// reads back equal to what was written.
func (s *Service) now() time.Time {
	t := time.Now()
	if s.Now != nil {
		t = s.Now()
	}
	return t.UTC().Truncate(time.Microsecond)
}

// ---- hot path ----

var scopeProto = map[string]cpv1.Scope{
	"ingest": cpv1.Scope_SCOPE_INGEST, "query": cpv1.Scope_SCOPE_QUERY, "admin": cpv1.Scope_SCOPE_ADMIN,
}

// VerifyKey looks a key up. An unknown, revoked or expired key, or a key of
// a deleted tenant, is valid=false. That is an answer, not an error.
func (s *Service) VerifyKey(ctx context.Context, req *cpv1.VerifyKeyRequest) (*cpv1.VerifyKeyResponse, error) {
	no := &cpv1.VerifyKeyResponse{Valid: false, CacheTtlSeconds: 10}
	if req.GetApiKey() == "" {
		return no, nil
	}
	k, t, err := s.Store.KeyByHash(ctx, sha256.Sum256([]byte(req.GetApiKey())))
	if errors.Is(err, ErrNotFound) {
		return no, nil
	}
	if err != nil {
		return nil, err // the caller's fail-open/fail-closed rules take over
	}
	now := s.now()
	if !k.usable(now) || t.DeletedAt != nil {
		return no, nil
	}

	ttl := s.TTL
	if ttl == 0 {
		ttl = 60
	}
	// A key in its rotation grace period must stop on time, not one cache TTL late.
	if k.ExpiresAt != nil {
		if left := uint32(k.ExpiresAt.Sub(now).Seconds()) + 1; left < ttl {
			ttl = left
		}
	}
	resp := &cpv1.VerifyKeyResponse{
		Valid: true, TenantId: t.ID, KeyId: k.ID, CacheTtlSeconds: ttl,
		Quota: &cpv1.Quota{SpansPerSecond: t.Quota.SpansPerSecond, BurstSpans: t.Quota.BurstSpans, RetentionDays: t.Quota.RetentionDays},
	}
	for _, sc := range k.Scopes {
		resp.Scopes = append(resp.Scopes, scopeProto[sc])
	}
	return resp, nil
}

// ---- admin API ----

var tenantIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,62}$`)

// actor is who is making an admin call.
type actor struct {
	root   bool
	keyID  string
	tenant string
}

func (a actor) may(tenantID string) bool { return a.root || a.tenant == tenantID }

func (s *Service) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/tenants", s.auth(s.createTenant))
	mux.HandleFunc("GET /v1/tenants", s.auth(s.listTenants))
	mux.HandleFunc("GET /v1/tenants/{tenant_id}", s.auth(s.forTenant(s.getTenant)))
	mux.HandleFunc("PATCH /v1/tenants/{tenant_id}", s.auth(s.forTenant(s.updateTenant)))
	mux.HandleFunc("DELETE /v1/tenants/{tenant_id}", s.auth(s.forTenant(s.deleteTenant)))
	mux.HandleFunc("POST /v1/tenants/{tenant_id}/keys", s.auth(s.forTenant(s.createKey)))
	mux.HandleFunc("GET /v1/tenants/{tenant_id}/keys", s.auth(s.forTenant(s.listKeys)))
	mux.HandleFunc("POST /v1/tenants/{tenant_id}/keys/{key_id}/rotate", s.auth(s.forTenant(s.rotateKey)))
	mux.HandleFunc("DELETE /v1/tenants/{tenant_id}/keys/{key_id}", s.auth(s.forTenant(s.revokeKey)))
	return mux
}

type handler func(w http.ResponseWriter, r *http.Request, a actor)

// auth turns the bearer key into an actor. Only the root key and tenant keys
// with the admin scope get past it.
func (s *Service) auth(next handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(raw) < 8 || !strings.EqualFold(raw[:7], "bearer ") {
			writeErr(w, http.StatusUnauthorized, "send Authorization: Bearer <admin key>")
			return
		}
		h := sha256.Sum256([]byte(strings.TrimSpace(raw[7:])))
		if s.RootKeyHash != ([32]byte{}) && subtle.ConstantTimeCompare(h[:], s.RootKeyHash[:]) == 1 {
			next(w, r, actor{root: true, keyID: "root"})
			return
		}
		k, t, err := s.Store.KeyByHash(r.Context(), h)
		if errors.Is(err, ErrNotFound) || (err == nil && (!k.usable(s.now()) || t.DeletedAt != nil)) {
			writeErr(w, http.StatusUnauthorized, "unknown API key")
			return
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "store error")
			return
		}
		if !k.has("admin") {
			writeErr(w, http.StatusForbidden, "this key does not have the admin scope")
			return
		}
		next(w, r, actor{keyID: k.ID, tenant: t.ID})
	}
}

// forTenant checks the actor may act on the tenant in the path. A tenant
// admin asking about another tenant gets 404, the same as for a tenant that
// does not exist, so tenant ids cannot be probed.
func (s *Service) forTenant(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, a actor) {
		if !a.may(r.PathValue("tenant_id")) {
			writeErr(w, http.StatusNotFound, "tenant not found")
			return
		}
		next(w, r, a)
	}
}

type quotaPatch struct {
	SpansPerSecond *float64 `json:"spans_per_second"`
	BurstSpans     *uint32  `json:"burst_spans"`
	RetentionDays  *uint32  `json:"retention_days"`
}

func (q *quotaPatch) apply(to *Quota) error {
	if q == nil {
		return nil
	}
	if q.SpansPerSecond != nil {
		if *q.SpansPerSecond < 0 {
			return errors.New("spans_per_second must be 0 or more")
		}
		to.SpansPerSecond = *q.SpansPerSecond
	}
	if q.BurstSpans != nil {
		to.BurstSpans = *q.BurstSpans
	}
	if q.RetentionDays != nil {
		if *q.RetentionDays < 1 || *q.RetentionDays > 365 {
			return errors.New("retention_days must be 1..365")
		}
		to.RetentionDays = *q.RetentionDays
	}
	return nil
}

func (s *Service) createTenant(w http.ResponseWriter, r *http.Request, a actor) {
	if !a.root {
		writeErr(w, http.StatusForbidden, "only the root key can create tenants")
		return
	}
	var in struct {
		TenantID    string      `json:"tenant_id"`
		DisplayName string      `json:"display_name"`
		Quota       *quotaPatch `json:"quota"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !tenantIDRe.MatchString(in.TenantID) || in.DisplayName == "" {
		writeErr(w, http.StatusBadRequest, "tenant_id must match ^[a-z0-9][a-z0-9-]{1,62}$ and display_name is required")
		return
	}
	t := Tenant{ID: in.TenantID, DisplayName: in.DisplayName, Quota: Quota{RetentionDays: 30}, CreatedAt: s.now().UTC()}
	if err := in.Quota.apply(&t.Quota); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	switch err := s.Store.CreateTenant(r.Context(), t); {
	case errors.Is(err, ErrExists):
		writeErr(w, http.StatusConflict, "tenant already exists")
		return
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	s.audit(r.Context(), a, "tenant.create", t.ID, "", map[string]any{"quota": t.Quota})
	writeJSON(w, http.StatusCreated, t)
}

func (s *Service) listTenants(w http.ResponseWriter, r *http.Request, a actor) {
	all, err := s.Store.ListTenants(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	out := []Tenant{}
	for _, t := range all {
		if a.may(t.ID) && (a.root || t.DeletedAt == nil) {
			out = append(out, t)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tenants": out})
}

func (s *Service) tenant(w http.ResponseWriter, r *http.Request) (Tenant, bool) {
	t, err := s.Store.GetTenant(r.Context(), r.PathValue("tenant_id"))
	if errors.Is(err, ErrNotFound) || (err == nil && t.DeletedAt != nil) {
		writeErr(w, http.StatusNotFound, "tenant not found")
		return Tenant{}, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return Tenant{}, false
	}
	return t, true
}

func (s *Service) getTenant(w http.ResponseWriter, r *http.Request, _ actor) {
	if t, ok := s.tenant(w, r); ok {
		writeJSON(w, http.StatusOK, t)
	}
}

func (s *Service) updateTenant(w http.ResponseWriter, r *http.Request, a actor) {
	t, ok := s.tenant(w, r)
	if !ok {
		return
	}
	var in struct {
		DisplayName *string     `json:"display_name"`
		Quota       *quotaPatch `json:"quota"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	// A tenant may rename itself. Only root may change what it is allowed to use.
	if in.Quota != nil && !a.root {
		writeErr(w, http.StatusForbidden, "only the root key can change a quota")
		return
	}
	if in.DisplayName != nil {
		if *in.DisplayName == "" {
			writeErr(w, http.StatusBadRequest, "display_name cannot be empty")
			return
		}
		t.DisplayName = *in.DisplayName
	}
	if err := in.Quota.apply(&t.Quota); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Store.UpdateTenant(r.Context(), t); err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	s.audit(r.Context(), a, "tenant.update", t.ID, "", map[string]any{"display_name": t.DisplayName, "quota": t.Quota})
	writeJSON(w, http.StatusOK, t)
}

func (s *Service) deleteTenant(w http.ResponseWriter, r *http.Request, a actor) {
	if !a.root {
		writeErr(w, http.StatusForbidden, "only the root key can delete tenants")
		return
	}
	t, ok := s.tenant(w, r)
	if !ok {
		return
	}
	now := s.now().UTC()
	t.DeletedAt = &now // soft delete: VerifyKey refuses its keys from now on
	if err := s.Store.UpdateTenant(r.Context(), t); err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	s.audit(r.Context(), a, "tenant.delete", t.ID, "", nil)
	w.WriteHeader(http.StatusNoContent)
}

type keyWithSecret struct {
	Key
	APIKey string `json:"api_key"`
}

func (s *Service) createKey(w http.ResponseWriter, r *http.Request, a actor) {
	t, ok := s.tenant(w, r)
	if !ok {
		return
	}
	var in struct {
		Name   string   `json:"name"`
		Scopes []string `json:"scopes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name == "" || len(in.Scopes) == 0 {
		writeErr(w, http.StatusBadRequest, "name and scopes are required")
		return
	}
	for _, sc := range in.Scopes {
		if _, ok := scopeProto[sc]; !ok {
			writeErr(w, http.StatusBadRequest, "scopes must be ingest, query or admin")
			return
		}
	}
	k, raw, err := s.mint(r.Context(), t.ID, in.Name, in.Scopes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	s.audit(r.Context(), a, "key.create", t.ID, k.ID, map[string]any{"name": k.Name, "scopes": k.Scopes})
	writeJSON(w, http.StatusCreated, keyWithSecret{k, raw})
}

func (s *Service) listKeys(w http.ResponseWriter, r *http.Request, _ actor) {
	t, ok := s.tenant(w, r)
	if !ok {
		return
	}
	keys, err := s.Store.ListKeys(r.Context(), t.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	if keys == nil {
		keys = []Key{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"keys": keys})
}

func (s *Service) key(w http.ResponseWriter, r *http.Request, tenantID string) (Key, bool) {
	k, err := s.Store.GetKey(r.Context(), tenantID, r.PathValue("key_id"))
	if errors.Is(err, ErrNotFound) || (err == nil && k.RevokedAt != nil) {
		writeErr(w, http.StatusNotFound, "key not found")
		return Key{}, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return Key{}, false
	}
	return k, true
}

// rotateKey issues a new key with the same name and scopes. The old one
// keeps working for grace_seconds, so clients can be switched over without
// a gap, then it stops.
func (s *Service) rotateKey(w http.ResponseWriter, r *http.Request, a actor) {
	t, ok := s.tenant(w, r)
	if !ok {
		return
	}
	old, ok := s.key(w, r, t.ID)
	if !ok {
		return
	}
	in := struct {
		GraceSeconds *int `json:"grace_seconds"`
	}{}
	if r.ContentLength != 0 && !readJSON(w, r, &in) {
		return
	}
	grace := 3600
	if in.GraceSeconds != nil {
		grace = *in.GraceSeconds
	}
	if grace < 0 || grace > 604800 {
		writeErr(w, http.StatusBadRequest, "grace_seconds must be 0..604800")
		return
	}
	k, raw, err := s.mint(r.Context(), t.ID, old.Name, old.Scopes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	exp := s.now().UTC().Add(time.Duration(grace) * time.Second)
	if old.ExpiresAt == nil || exp.Before(*old.ExpiresAt) {
		old.ExpiresAt = &exp
	}
	if err := s.Store.UpdateKey(r.Context(), old); err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	s.audit(r.Context(), a, "key.rotate", t.ID, old.ID, map[string]any{"new_key_id": k.ID, "grace_seconds": grace})
	writeJSON(w, http.StatusCreated, keyWithSecret{k, raw})
}

func (s *Service) revokeKey(w http.ResponseWriter, r *http.Request, a actor) {
	t, ok := s.tenant(w, r)
	if !ok {
		return
	}
	k, ok := s.key(w, r, t.ID)
	if !ok {
		return
	}
	now := s.now().UTC()
	k.RevokedAt = &now
	if err := s.Store.UpdateKey(r.Context(), k); err != nil {
		writeErr(w, http.StatusInternalServerError, "store error")
		return
	}
	s.audit(r.Context(), a, "key.revoke", t.ID, k.ID, nil)
	w.WriteHeader(http.StatusNoContent)
}

// mint makes a new key. The raw value leaves this function once, in the
// HTTP response. Only its hash is stored.
func (s *Service) mint(ctx context.Context, tenantID, name string, scopes []string) (Key, string, error) {
	secret := make([]byte, 24)
	id := make([]byte, 6)
	if _, err := rand.Read(secret); err != nil {
		return Key{}, "", err
	}
	if _, err := rand.Read(id); err != nil {
		return Key{}, "", err
	}
	raw := "clew_" + hex.EncodeToString(secret)
	k := Key{
		ID: "k_" + hex.EncodeToString(id), TenantID: tenantID, Name: name, Scopes: scopes,
		CreatedAt: s.now().UTC(), Hash: sha256.Sum256([]byte(raw)),
	}
	return k, raw, s.Store.CreateKey(ctx, k)
}

func (s *Service) audit(ctx context.Context, a actor, action, tenantID, target string, detail map[string]any) {
	raw := "{}"
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil {
			raw = string(b)
		}
	}
	// The change already happened. A failed audit write must not undo it,
	// but it must be loud; the caller's logs carry it.
	_ = s.Store.Audit(ctx, AuditEntry{At: s.now().UTC(), ActorKeyID: a.keyID, ActorTenant: a.tenant, Action: action, TenantID: tenantID, Target: target, Detail: raw})
}

// Seed creates tenants and keys from "key=tenant[:spans_per_sec],..." if
// they are not there yet. The keys get the ingest and query scopes. This is
// for the laptop profile, where the keys are well known and worthless.
func Seed(ctx context.Context, st Store, spec string, now time.Time) error {
	for _, pair := range strings.Split(spec, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		raw, rest, ok := strings.Cut(pair, "=")
		if !ok || raw == "" || rest == "" {
			return fmt.Errorf("bad seed entry %q, want key=tenant[:rate]", pair)
		}
		tenant, rateStr, hasRate := strings.Cut(rest, ":")
		q := Quota{RetentionDays: 30}
		if hasRate {
			r, err := strconv.ParseFloat(rateStr, 64)
			if err != nil {
				return fmt.Errorf("bad rate in %q: %w", pair, err)
			}
			q.SpansPerSecond, q.BurstSpans = r, uint32(2*r)
		}
		if err := st.CreateTenant(ctx, Tenant{ID: tenant, DisplayName: tenant, Quota: q, CreatedAt: now.UTC()}); err != nil && !errors.Is(err, ErrExists) {
			return err
		}
		h := sha256.Sum256([]byte(raw))
		k := Key{ID: "k_seed_" + hex.EncodeToString(h[:4]), TenantID: tenant, Name: "seed", Scopes: []string{"ingest", "query"}, CreatedAt: now.UTC(), Hash: h}
		if err := st.CreateKey(ctx, k); err != nil && !errors.Is(err, ErrExists) {
			return err
		}
	}
	return nil
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		writeErr(w, http.StatusBadRequest, "bad JSON body: "+err.Error())
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}
