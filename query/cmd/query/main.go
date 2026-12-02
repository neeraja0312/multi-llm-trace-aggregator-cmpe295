// Command query serves the Query API (contract 6) over ClickHouse.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/controlplane/client"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/query/internal/api"
)

var reqSeconds = prometheus.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "clew_query_request_duration_seconds",
	Help:    "Query API latency.",
	Buckets: prometheus.ExponentialBuckets(0.005, 2, 12),
}, []string{"route", "code"})

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("query stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ch, err := clickhouse.Open(&clickhouse.Options{
		Addr: strings.Split(env("CLEW_CLICKHOUSE_ADDR", "localhost:9000"), ","),
		Auth: clickhouse.Auth{
			Database: "clew",
			Username: env("CLEW_CLICKHOUSE_USER", "default"),
			Password: os.Getenv("CLEW_CLICKHOUSE_PASSWORD"),
		},
		MaxOpenConns: 16,
		MaxIdleConns: 8,
	})
	if err != nil {
		return err
	}
	defer ch.Close()

	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), reqSeconds)

	srv := &api.Server{Store: &api.ClickHouseStore{Conn: ch}, AllowOrigin: os.Getenv("CLEW_CORS_ORIGIN")}
	if addr := os.Getenv("CLEW_CONTROLPLANE_ADDR"); addr != "" {
		conn, err := grpc.NewClient(addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
		if err != nil {
			return err
		}
		defer conn.Close()
		keys := client.New(cpv1.NewKeyServiceClient(conn), reg)
		srv.Authorize = func(ctx context.Context, key string) (string, bool) {
			grant := keys.Verify(ctx, key)
			if grant == nil || !grant.Has(cpv1.Scope_SCOPE_QUERY) {
				return "", false
			}
			return grant.Tenant, true
		}
	} else {
		srv.AllowDevTenantHeader = os.Getenv("CLEW_QUERY_AUTH_MODE") == "dev-header"
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/", timed(srv.Routes()))
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := ch.Ping(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})

	hs := &http.Server{Addr: env("CLEW_HTTP_ADDR", ":8080"), Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = hs.Shutdown(sctx)
	}()
	log.Info("query up", "addr", hs.Addr)
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (s *statusRecorder) WriteHeader(c int) { s.code = c; s.ResponseWriter.WriteHeader(c) }

func timed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, code: 200}
		next.ServeHTTP(rec, r)
		route := "list"
		if strings.Count(r.URL.Path, "/") > 2 {
			route = "get"
		}
		reqSeconds.WithLabelValues(route, http.StatusText(rec.code)).Observe(time.Since(start).Seconds())
	})
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
