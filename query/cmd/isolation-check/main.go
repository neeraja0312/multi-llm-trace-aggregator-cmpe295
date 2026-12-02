// Command isolation-check runs the tenant-isolation fuzz suite against a live stack.
package main

import (
	"flag"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/neeraja0312/multi-llm-trace-aggregator-cmpe295/query/isolation"
)

func main() {
	otlp := flag.String("otlp", "http://localhost:4318", "receiver OTLP/HTTP base URL")
	query := flag.String("query", "http://localhost:8080", "Query API base URL")
	keySpec := flag.String("keys", "dev-key=dev,acme-key=acme", "key=tenant pairs; at least two tenants")
	rounds := flag.Int("rounds", 1000, "random questions to ask after the full matrix")
	wait := flag.Duration("wait", 60*time.Second, "how long to wait for ingested spans to become queryable")
	flag.Parse()

	keys := map[string]string{}
	for _, pair := range strings.Split(*keySpec, ",") {
		k, tenant, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok {
			fail(2, "bad -keys entry %q, want key=tenant", pair)
		}
		keys[tenant] = k
	}
	if len(keys) < 2 {
		fail(2, "need at least two tenants to test isolation")
	}

	runID := uint32(time.Now().UnixNano())
	tenants := isolation.Generate(keys, int64(runID), runID)
	c := &http.Client{Timeout: 15 * time.Second}
	if err := isolation.Ingest(*otlp, tenants, c); err != nil {
		fail(2, "%v", err)
	}
	s := &isolation.Suite{
		QueryURL: *query, Tenants: tenants, Client: c, Seed: int64(runID), Rounds: *rounds,
		RunPrefix: fmt.Sprintf("%08x", runID),
	}
	if err := s.WaitVisible(*wait); err != nil {
		fail(2, "%v", err)
	}

	rep := s.Run()
	fmt.Printf("isolation: %d tenants, %d requests, %d violations, %d unanswered (5xx)\n", len(tenants), rep.Requests, len(rep.Violations), rep.Unanswered)
	for _, v := range rep.Violations {
		fmt.Println("  " + v)
	}
	if len(rep.Violations) > 0 {
		os.Exit(1)
	}
	if rep.Unanswered*100 > rep.Requests {
		fail(1, "isolation: more than 1%% of requests got no answer; fix the service and run again")
	}
	fmt.Println("isolation: PASS")
}

func fail(code int, format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(code)
}
