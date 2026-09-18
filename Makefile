# Common commands. Run `make help`.
.PHONY: help up down logs demo blast test test-go test-py console proto lint

SDK_PY := sdk-python/.venv/bin/python

help:
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-10s %s\n", $$1, $$2}'

up: ## build and start the local single-node stack
	docker compose up -d --build

down: ## stop it and delete its data
	docker compose down -v

logs: ## follow service logs
	docker compose logs -f receiver processor query

demo: ## send the skeleton span and 5 fake multi-agent runs
	CLEW_API_KEY=dev-key $(SDK_PY) sdk-python/examples/skeleton_span.py
	CLEW_API_KEY=dev-key $(SDK_PY) sdk-python/examples/trip_planner.py --runs 5

blast: ## load test the receiver (spike 2)
	go run ./bench/otlpblast -rate 20000 -duration 30s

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
