package api

import (
	"context"
	"net/http"
	"strings"
)

// Authorize maps a verified query credential to its tenant.
type Authorize func(context.Context, string) (string, bool)

type tenantContextKey struct{}

func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Authorize == nil {
			if s.AllowDevTenantHeader {
				next.ServeHTTP(w, r)
				return
			}
			writeErr(w, http.StatusUnauthorized, "query authentication is unavailable")
			return
		}
		scheme, key, ok := strings.Cut(r.Header.Get("Authorization"), " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(key) == "" {
			writeErr(w, http.StatusUnauthorized, "query API key required")
			return
		}
		tenant, ok := s.Authorize(r.Context(), strings.TrimSpace(key))
		if !ok || tenant == "" {
			writeErr(w, http.StatusUnauthorized, "invalid query API key")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tenantContextKey{}, tenant)))
	})
}
