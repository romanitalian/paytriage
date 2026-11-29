SHELL := /bin/bash
COMPOSE := docker compose -f deploy/docker-compose.yml
DATABASE_URL ?= postgres://paytriage:paytriage@localhost:55432/paytriage?sslmode=disable
TEST_DATABASE_URL ?= postgres://paytriage:paytriage@localhost:55432/paytriage_test?sslmode=disable

# Resolve modules only through the public proxy and checksum DB, whatever the global Go env says.
export GOPROXY := https://proxy.golang.org
export GOPRIVATE :=
export GONOPROXY :=
export GONOSUMDB :=
export GOFLAGS := -mod=mod

# OBS=1 sends traces and logs to the local collector (make obs-up), for any target: make eval-agent OBS=1
ifeq ($(OBS),1)
export OTEL_EXPORTER_OTLP_ENDPOINT := http://localhost:4318
endif

.PHONY: help up down obs-up obs-down serve-obs migrate ingest ask eval eval-golden eval-agent eval-chat eval-retrieval serve build test test-db lint clean-room clean-room-all public-modules hooks

help:
	@grep -E '^[a-z-]+:.*?## ' $(MAKEFILE_LIST) | awk -F':.*?## ' '{printf "  %-16s %s\n", $$1, $$2}'

up: ## start PostgreSQL + pgvector and wait until healthy
	$(COMPOSE) up -d --wait postgres

down: ## stop all containers, including the observability stack (data volumes kept)
	$(COMPOSE) --profile obs down

obs-up: ## start the observability stack: Grafana http://127.0.0.1:3030, Prometheus :9095, OTLP :4318
	$(COMPOSE) --profile obs up -d --wait otel-collector tempo loki prometheus grafana
	@echo "Grafana: http://127.0.0.1:3030  ·  run the server with: make serve-obs"

obs-down: ## stop the observability stack (data volumes kept)
	$(COMPOSE) --profile obs stop otel-collector tempo loki prometheus grafana

migrate: ## apply migrations
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage migrate

ingest: ## load corpus/ into the knowledge base (needs Ollama with bge-m3)
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage ingest

ask: ## ask a question: make ask Q="what does code 51 mean?"
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage ask "$(Q)"

eval: ## run the smoke set with the local LLM
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage eval

eval-golden: ## full golden set with the local judge (slow: ~30 min)
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage eval --set eval/golden.yaml

eval-agent: ## agentic diagnosis cases on the synthetic PSP, with the judge
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage eval --set eval/agentic.yaml

eval-chat: ## multi-turn conversations: context, case boundary, injection, card data (~25 min)
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage eval --set eval/multiturn.yaml

eval-retrieval: ## score retrieval only, no LLM calls
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage eval --retrieve-only

serve: ## support workspace at http://127.0.0.1:8080
	PAYTRIAGE_DATABASE_URL='$(DATABASE_URL)' go run ./cmd/paytriage serve

serve-obs: ## support workspace with traces and logs sent to the observability stack
	$(MAKE) serve OBS=1

build: ## build the CLI into bin/
	go build -o bin/paytriage ./cmd/paytriage

test: ## unit tests
	go test ./...

test-db: up ## tests including the database ones, against a throwaway paytriage_test database
	$(COMPOSE) exec -T postgres psql -U paytriage -d paytriage -qc 'DROP DATABASE IF EXISTS paytriage_test' -c 'CREATE DATABASE paytriage_test'
	PAYTRIAGE_TEST_DATABASE_URL='$(TEST_DATABASE_URL)' go test -count=1 ./...

lint: ## golangci-lint
	golangci-lint run ./...

clean-room: ## guard over staged changes (same as pre-commit)
	scripts/check-clean-room.sh

clean-room-all: ## guard over the whole tree and history (run before making the repo public)
	scripts/check-clean-room.sh --all

public-modules: ## prove every module is downloadable from the public proxy
	go mod download -x 2>&1 | tail -n 3
	go mod verify

hooks: ## point git at the tracked hooks
	git config core.hooksPath .githooks
