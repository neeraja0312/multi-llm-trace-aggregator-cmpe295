// Command processor is the walking-skeleton stream processor.
//
// It does one thing: read envelopes from Redpanda, write the spans to
// ClickHouse, then commit the offsets. No reconstruction yet. That arrives
// in sprint S4 (Pebble state, watermarks, the Reconstructor from engine/causal).
//
// Delivery: offsets are committed only after ClickHouse accepted the rows.
// A crash between the two replays the batch; the table dedups (contract 5).
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/processor/internal/rows"
)

var (
	spansWritten = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "clew_processor_spans_written_total", Help: "Spans written to ClickHouse.",
	})
	badRecords = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "clew_processor_records_dropped_total", Help: "Records we could not decode, by reason.",
	}, []string{"reason"})
	insertSeconds = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "clew_processor_insert_duration_seconds", Help: "ClickHouse batch insert time.",
		Buckets: prometheus.ExponentialBuckets(0.005, 2, 12),
	})
	ingestLag = prometheus.NewHistogram(prometheus.HistogramOpts{
		Name: "clew_processor_ingest_to_store_seconds", Help: "Receiver accept time to ClickHouse write.",
		Buckets: prometheus.ExponentialBuckets(0.01, 2, 12),
	})
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("processor stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector(), spansWritten, badRecords, insertSeconds, ingestLag)
	go serveOps(reg, env("CLEW_METRICS_ADDR", ":8889"), log)

	ch, err := clickhouse.Open(&clickhouse.Options{
		Addr: strings.Split(env("CLEW_CLICKHOUSE_ADDR", "localhost:9000"), ","),
		Auth: clickhouse.Auth{
			Database: "clew",
			Username: env("CLEW_CLICKHOUSE_USER", "default"),
			Password: os.Getenv("CLEW_CLICKHOUSE_PASSWORD"),
		},
		Compression:  &clickhouse.Compression{Method: clickhouse.CompressionLZ4},
		MaxOpenConns: 4,
	})
	if err != nil {
		return err
	}
	defer ch.Close()

	cl, err := kgo.NewClient(
		kgo.SeedBrokers(strings.Split(env("CLEW_BROKERS", "localhost:9092"), ",")...),
		kgo.ConsumerGroup(env("CLEW_GROUP", "clew-processor")),
		kgo.ConsumeTopics(env("CLEW_TOPIC", "clew.spans.v1")),
		kgo.DisableAutoCommit(),
		kgo.BlockRebalanceOnPoll(), // never commit for partitions we no longer own
		kgo.FetchMaxWait(250*time.Millisecond),
	)
	if err != nil {
		return err
	}
	defer cl.Close()

	maxRecords := envInt("CLEW_POLL_MAX_RECORDS", 5000)
	log.Info("processor up")

	for {
		fetches := cl.PollRecords(ctx, maxRecords)
		if ctx.Err() != nil {
			return nil
		}
		fetches.EachError(func(t string, p int32, err error) {
			log.Warn("fetch error", "topic", t, "partition", p, "err", err)
		})

		var batch []rows.Row
		var oldest time.Time
		fetches.EachRecord(func(r *kgo.Record) {
			env := &envelopev1.Envelope{}
			if err := proto.Unmarshal(r.Value, env); err != nil {
				badRecords.WithLabelValues("envelope_decode").Inc()
				return
			}
			rs, err := rows.FromEnvelope(env)
			if err != nil {
				badRecords.WithLabelValues("otlp_decode").Inc()
				log.Warn("bad envelope", "err", err, "partition", r.Partition, "offset", r.Offset)
				return
			}
			if t := time.Unix(0, int64(env.GetReceivedUnixNano())); oldest.IsZero() || t.Before(oldest) {
				oldest = t
			}
			batch = append(batch, rs...)
		})

		if len(batch) > 0 {
			if err := insertWithRetry(ctx, ch, batch, log); err != nil {
				return err // only on shutdown; offsets stay uncommitted, so nothing is lost
			}
			spansWritten.Add(float64(len(batch)))
			ingestLag.Observe(time.Since(oldest).Seconds())
		}
		if err := cl.CommitUncommittedOffsets(ctx); err != nil && ctx.Err() == nil {
			log.Warn("commit failed; batch will replay", "err", err)
		}
		cl.AllowRebalance()
	}
}

// insertWithRetry keeps trying until ClickHouse takes the batch or we shut down.
// Backpressure: while this loops we stop polling, so lag grows in Redpanda,
// not in our memory.
func insertWithRetry(ctx context.Context, ch driver.Conn, batch []rows.Row, log *slog.Logger) error {
	backoff := 200 * time.Millisecond
	for {
		start := time.Now()
		err := insert(ctx, ch, batch)
		if err == nil {
			insertSeconds.Observe(time.Since(start).Seconds())
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		log.Warn("insert failed, retrying", "rows", len(batch), "err", err, "backoff", backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return ctx.Err()
		}
		backoff = min(backoff*2, 10*time.Second)
	}
}

func insert(ctx context.Context, ch driver.Conn, batch []rows.Row) error {
	b, err := ch.PrepareBatch(ctx, "INSERT INTO clew.spans")
	if err != nil {
		return err
	}
	for i := range batch {
		if err := b.Append(batch[i].Values()...); err != nil {
			_ = b.Abort()
			return err
		}
	}
	return b.Send()
}

func serveOps(reg *prometheus.Registry, addr string, log *slog.Logger) {
	mux := http.NewServeMux()
	mux.Handle("/metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("ops server", "err", err)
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
