// Command receiver is the Clew OTLP front door.
// Stateless: run as many as you want behind a load balancer.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/receiver/internal/ingest"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/receiver/internal/otlp"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("receiver stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	auth, err := buildAuth(log)
	if err != nil {
		return err
	}
	overrides, err := ingest.ParseRateOverrides(env("CLEW_TENANT_RATE_OVERRIDES", ""))
	if err != nil {
		return err
	}

	prod, err := ingest.NewKafkaProducer(ingest.KafkaConfig{
		Brokers:            strings.Split(env("CLEW_BROKERS", "localhost:9092"), ","),
		Topic:              env("CLEW_TOPIC", "clew.spans.v1"),
		Compression:        env("CLEW_COMPRESSION", "zstd"),
		Linger:             envDuration("CLEW_LINGER", 5*time.Millisecond),
		MaxBufferedRecords: envInt("CLEW_MAX_BUFFERED_RECORDS", 100_000),
	})
	if err != nil {
		return err
	}
	defer prod.Close()

	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	host, _ := os.Hostname()

	p := &ingest.Pipeline{
		Auth:       auth,
		Limiter:    ingest.NewTenantLimiter(envFloat("CLEW_TENANT_RATE_SPS", 0), envInt("CLEW_TENANT_BURST", 0), overrides),
		Admission:  ingest.NewAdmission(int64(envInt("CLEW_MAX_INFLIGHT_BYTES", 256<<20))),
		Producer:   prod,
		ReceiverID: host,
		Metrics:    ingest.NewMetrics(reg),
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	// gRPC on 4317
	grpcLis, err := net.Listen("tcp", env("CLEW_GRPC_ADDR", ":4317"))
	if err != nil {
		return err
	}
	grpcSrv := otlp.NewGRPC(p)

	// OTLP/HTTP on 4318
	httpMux := http.NewServeMux()
	httpMux.Handle("/v1/traces", &otlp.HTTPHandler{P: p})
	httpSrv := &http.Server{Addr: env("CLEW_HTTP_ADDR", ":4318"), Handler: httpMux, ReadHeaderTimeout: 10 * time.Second}

	// metrics + health on 8888
	opsMux := http.NewServeMux()
	opsMux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	opsMux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	opsMux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		c, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := prod.Ping(c); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	opsSrv := &http.Server{Addr: env("CLEW_METRICS_ADDR", ":8888"), Handler: opsMux, ReadHeaderTimeout: 10 * time.Second}

	errc := make(chan error, 3)
	go func() { errc <- grpcSrv.Serve(grpcLis) }()
	go func() { errc <- httpSrv.ListenAndServe() }()
	go func() { errc <- opsSrv.ListenAndServe() }()
	log.Info("receiver up", "grpc", grpcLis.Addr().String(), "http", httpSrv.Addr, "ops", opsSrv.Addr)

	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}

	// Stop taking new work, then let in-flight requests get their acks.
	log.Info("shutting down")
	sctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	grpcSrv.GracefulStop()
	_ = httpSrv.Shutdown(sctx)
	_ = opsSrv.Shutdown(sctx)
	return nil
}

func buildAuth(log *slog.Logger) (ingest.Authenticator, error) {
	switch mode := env("CLEW_AUTH_MODE", "static"); mode {
	case "static":
		return ingest.ParseStaticKeys(env("CLEW_TENANT_KEYS", ""))
	case "none":
		t := env("CLEW_DEFAULT_TENANT", "default")
		log.Warn("CLEW_AUTH_MODE=none: every request goes to one tenant. Local dev only.", "tenant", t)
		return ingest.NoAuth{TenantID: t}, nil
	default:
		return nil, errors.New("CLEW_AUTH_MODE must be static or none, got " + mode)
	}
}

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

func envFloat(k string, def float64) float64 {
	if v, err := strconv.ParseFloat(os.Getenv(k), 64); err == nil {
		return v
	}
	return def
}

func envDuration(k string, def time.Duration) time.Duration {
	if v, err := time.ParseDuration(os.Getenv(k)); err == nil {
		return v
	}
	return def
}
