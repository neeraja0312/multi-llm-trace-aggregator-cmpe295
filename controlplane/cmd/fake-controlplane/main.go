// Command fake-controlplane serves the in-memory KeyService over gRPC.
//
//	CLEW_FAKE_KEYS="dev-key=dev,other-key=acme:5000" go run ./controlplane/cmd/fake-controlplane
package main

import (
	"log/slog"
	"net"
	"os"

	"google.golang.org/grpc"

	cpv1 "github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/contracts/gen/go/controlplanev1"
	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/controlplane/fake"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	svc := fake.New()
	if err := svc.Load(os.Getenv("CLEW_FAKE_KEYS")); err != nil {
		log.Error("bad CLEW_FAKE_KEYS", "err", err)
		os.Exit(1)
	}
	addr := os.Getenv("CLEW_GRPC_ADDR")
	if addr == "" {
		addr = ":9090"
	}
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Error("listen", "err", err)
		os.Exit(1)
	}
	g := grpc.NewServer()
	cpv1.RegisterKeyServiceServer(g, svc)
	log.Warn("FAKE control plane: in-memory keys, no persistence. Dev and tests only.", "addr", addr)
	if err := g.Serve(lis); err != nil {
		log.Error("serve", "err", err)
		os.Exit(1)
	}
}
