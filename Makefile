# Common commands. Run `make help`.
.PHONY: help up up-monitoring down logs demo blast load gate isolation test-pg test test-go test-py console proto lint

SDK_PY := sdk-python/.venv/bin/python

help:
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-14s %s\n", $$1, $$2}'

up: ## build and start the local single-node stack
	docker compose up -d --build

up-monitoring: ## the stack plus Prometheus (:9091) and Grafana (:3000)
	docker compose --profile monitoring up -d --build

down: ## stop it and delete its data
	docker compose --profile monitoring down -v

logs: ## follow service logs
	docker compose logs -f receiver processor query controlplane

demo: ## send the skeleton span and 5 fake multi-agent runs
	CLEW_API_KEY=dev-key $(SDK_PY) sdk-python/examples/skeleton_span.py
	CLEW_API_KEY=dev-key $(SDK_PY) sdk-python/examples/trip_planner.py --runs 5

blast: ## load test the receiver (spike 2)
	go run ./bench/otlpblast -rate 20000 -duration 30s

load: ## realistic agent-trace load; writes bench/results/load.json
	go run ./bench/loadgen -rate 10000 -duration 30s -out bench/results/load.json

gate: ## check bench/results/load.json against the contract 10 thresholds
	go run ./bench/gate -result bench/results/load.json

isolation: ## tenant-isolation fuzz suite against the running stack (gate 04)
	go run ./query/cmd/isolation-check -keys dev-key=dev,acme-key=acme

test-pg: ## control-plane tests against the stack's Postgres (needs `make up`)
	docker compose exec -T postgres psql -U postgres -c "CREATE DATABASE clew_test" 2>/dev/null || true
	CLEW_TEST_POSTGRES_DSN='postgres://postgres:dev@localhost:55432/clew_test?sslmode=disable' go test -count=1 ./controlplane/service

test: test-go test-py ## run all unit tests

test-go:
	go test -race ./...

test-py:
	cd sdk-python && .venv/bin/pytest -q

console: ## console dev server on :5173 (needs `make up` for the API)
	cd console && npm run dev

proto: ## regenerate Go code from contracts/*.proto (needs buf, protoc-gen-go, protoc-gen-go-grpc)
	cd contracts/envelope && buf generate
	cd contracts/controlplane && buf generate

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	cd sdk-python && .venv/bin/ruff check . && .venv/bin/ruff format --check .
