// Command controlplane is the real control plane (contract 7).
//
//	gRPC :9090   KeyService.VerifyKey, called by receivers and the query service
//	HTTP :8090   admin API (/v1/tenants...), /metrics, /healthz, /readyz
//
// Config (environment):
//
//	CLEW_POSTGRES_DSN   Postgres connection string. Empty = in-memory store
//	                    (laptop profile only: everything is lost on restart).
//	CLEW_ROOT_KEY       bootstrap admin key. It can create tenants. Keep it in
//	                    Secret Manager. Empty = no root key.
//	CLEW_SEED_KEYS      "key=tenant[:spans_per_sec],..." created at start if
//	                    missing. Laptop profile only.
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/controlplane/service"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("controlplane stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var store service.Store
	ready := func(context.Context) error { return nil }
	if dsn := os.Getenv("CLEW_POSTGRES_DSN"); dsn != "" {
		pg, err := service.OpenPostgres(ctx, dsn)
		if err != nil {
			return err
		}
		store, ready = pg, pg.Ping
	} else {
		log.Warn("CLEW_POSTGRES_DSN not set: tenants and keys are kept in memory and lost on restart. Laptop profile only.")
		store = service.NewMem()
	}
	defer store.Close()

	svc := &service.Service{Store: store, TTL: uint32(envInt("CLEW_KEY_TTL_SECONDS", 60))}
	if root := os.Getenv("CLEW_ROOT_KEY"); root != "" {
		svc.RootKeyHash = sha256.Sum256([]byte(root))
	} else {
		log.Warn("CLEW_ROOT_KEY not set: nobody can create tenants through the admin API")
	}
	if seed := os.Getenv("CLEW_SEED_KEYS"); seed != "" {
		if err := service.Seed(ctx, store, seed, time.Now()); err != nil {
			return err
		}
		log.Warn("seeded well-known dev keys from CLEW_SEED_KEYS. Never do this outside a laptop.")
	}

	reg := prometheus.NewRegistry()
	verifies := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "clew_controlplane_verify_total", Help: "VerifyKey calls by result.",
	}, []string{"result"}) // valid | invalid | error
	verifySeconds := prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "clew_controlplane_verify_duration_seconds", Help: "VerifyKey latency.",
		Buckets: prometheus.ExponentialBuckets(0.0005, 2, 12),
	})
	adminReqs := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "clew_controlplane_admin_requests_total", Help: "Admin API requests by HTTP status.",
	}, []string{"code"})
	reg.MustRegister(collectors.NewGoCollector(), verifies, verifySeconds, adminReqs)

	gs := grpc.NewServer(grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, h grpc.UnaryHandler) (any, error) {
		start := time.Now()
		resp, err := h(ctx, req)
		verifySeconds.Observe(time.Since(start).Seconds())
		switch r, _ := resp.(*cpv1.VerifyKeyResponse); {
		case err != nil:
			verifies.WithLabelValues("error").Inc()
			log.Error("VerifyKey failed", "err", err)
		case r.GetValid():
			verifies.WithLabelValues("valid").Inc()
		default:
			verifies.WithLabelValues("invalid").Inc()
		}
		return resp, err
	}))
	cpv1.RegisterKeyServiceServer(gs, svc)
	lis, err := net.Listen("tcp", env("CLEW_GRPC_ADDR", ":9090"))
	if err != nil {
		return err
	}

	mux := http.NewServeMux()
	admin := svc.Routes()
	mux.Handle("/v1/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, code: 200}
		admin.ServeHTTP(rec, r)
		adminReqs.WithLabelValues(strconv.Itoa(rec.code)).Inc()
	}))
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := ready(c); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	hs := &http.Server{Addr: env("CLEW_HTTP_ADDR", ":8090"), Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	errc := make(chan error, 2)
	go func() { errc <- gs.Serve(lis) }()
	go func() { errc <- hs.ListenAndServe() }()
	log.Info("controlplane up", "grpc", lis.Addr().String(), "http", hs.Addr)

	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	gs.GracefulStop()
	_ = hs.Shutdown(sctx)
	return nil
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (s *statusRecorder) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envInt(k string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
