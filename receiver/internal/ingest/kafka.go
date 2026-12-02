package ingest

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"google.golang.org/protobuf/proto"

	envelopev1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/envelopev1"
)

type KafkaConfig struct {
	Brokers     []string
	Topic       string
	Compression string // zstd | lz4 | snappy | gzip | none
	Linger      time.Duration
	// Upper bound on records buffered inside the client. Admission control
	// should hit its byte limit long before this.
	MaxBufferedRecords int
}

type KafkaProducer struct {
	client *kgo.Client
	topic  string
}

func NewKafkaProducer(cfg KafkaConfig) (*KafkaProducer, error) {
	codec, err := codecFor(cfg.Compression)
	if err != nil {
		return nil, err
	}
	opts := []kgo.Opt{
		kgo.SeedBrokers(cfg.Brokers...),
		kgo.DefaultProduceTopic(cfg.Topic),
		kgo.RequiredAcks(kgo.AllISRAcks()), // acks=all; idempotence is on by default
		kgo.ProducerLinger(cfg.Linger),
		kgo.ProducerBatchCompression(codec),
		kgo.RecordPartitioner(kgo.StickyKeyPartitioner(nil)), // murmur2 on the key, same as Kafka's Java client
	}
	if cfg.MaxBufferedRecords > 0 {
		opts = append(opts, kgo.MaxBufferedRecords(cfg.MaxBufferedRecords))
	}
	c, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, fmt.Errorf("kafka client: %w", err)
	}
	return &KafkaProducer{client: c, topic: cfg.Topic}, nil
}

func codecFor(name string) (kgo.CompressionCodec, error) {
	switch name {
	case "", "zstd":
		return kgo.ZstdCompression(), nil
	case "lz4":
		return kgo.Lz4Compression(), nil
	case "snappy":
		return kgo.SnappyCompression(), nil
	case "gzip":
		return kgo.GzipCompression(), nil
	case "none":
		return kgo.NoCompression(), nil
	}
	return kgo.CompressionCodec{}, fmt.Errorf("unknown compression %q", name)
}

// ProduceAndWait sends every envelope and blocks until all are acked.
// It returns the first error, if any. Records in the same call may land on
// different partitions; that's fine because each one is a whole trace batch.
func (k *KafkaProducer) ProduceAndWait(ctx context.Context, envs []*envelopev1.Envelope) error {
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		firstErr error
	)
	for _, e := range envs {
		val, err := proto.Marshal(e)
		if err != nil {
			return err
		}
		rec := &kgo.Record{
			Key:   []byte(hex.EncodeToString(e.TraceId)),
			Value: val,
			Headers: []kgo.RecordHeader{
				{Key: "clew-schema", Value: []byte("envelope.v1")},
				{Key: "clew-tenant", Value: []byte(e.TenantId)},
			},
		}
		wg.Add(1)
		k.client.Produce(ctx, rec, func(_ *kgo.Record, err error) {
			defer wg.Done()
			if err != nil {
				mu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return firstErr
}

// Ping checks that at least one broker answers. Used by /readyz.
func (k *KafkaProducer) Ping(ctx context.Context) error {
	if err := k.client.Ping(ctx); err != nil {
		return errors.Join(errors.New("no broker reachable"), err)
	}
	return nil
}

func (k *KafkaProducer) Close() {
	// Flush whatever is buffered so a clean shutdown loses nothing.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = k.client.Flush(ctx)
	k.client.Close()
}
