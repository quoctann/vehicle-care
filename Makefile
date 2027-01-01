SHELL := /bin/bash

.PHONY: help install dev dev-fe dev-be test test-fe test-be lint lint-fe lint-be build build-fe build-be \
	dev-infra dev-infra-down dev-infra-logs migrate-up migrate-down migrate-status migrate-create

help:
	@printf '%s\n' \
		'make install        Install frontend and backend dependencies' \
		'make dev            Run frontend and backend together' \
		'make dev-fe         Run Vite on http://localhost:5173 (talks to the real backend)' \
		'make dev-be         Run the Go API on http://localhost:8080' \
		'make dev-infra      Start Postgres + Redis + Mailpit (local inbox :8025)' \
		'make dev-infra-down Stop Postgres + Redis + Mailpit' \
		'make dev-observability Start optional local Grafana LGTM + Alloy' \
		'make dev-be-observed Run API with telemetry and local JSON log collection' \
		'make dev-observability-down Stop local LGTM + Alloy without deleting data' \
		'make migrate-up     Apply database migrations (needs DB_HOST/DB_USER/DB_PASSWORD/DB_NAME)' \
		'make migrate-create name=<name>  Scaffold a new timestamp-prefixed migration pair' \
		'make test           Run all tests' \
		'make test-integration Run PostgreSQL tests; Docker is required (no skips)' \
		'make lint           Run frontend lint and Go vet' \
		'make build          Build frontend and backend'

install:
	npm ci --prefix client
	cd server && go mod download

dev:
	@set -m; \
	trap 'kill -- -$$BE_PID -$$FE_PID 2>/dev/null || true' EXIT INT TERM; \
	$(MAKE) --no-print-directory dev-be & BE_PID=$$!; \
	$(MAKE) --no-print-directory dev-fe & FE_PID=$$!; \
	wait -n $$BE_PID $$FE_PID

dev-fe:
	VITE_API_BASE_URL=http://localhost:8080 npm run dev --prefix client

dev-be:
	cd server && go run ./cmd/api

dev-infra:
	docker compose -f server/docker-compose.yml up -d

dev-infra-down:
	docker compose -f server/docker-compose.yml down

dev-infra-logs:
	docker compose -f server/docker-compose.yml logs -f

.PHONY: dev-observability dev-observability-down dev-be-observed
dev-observability:
	mkdir -p -m 700 server/.logs
	docker compose -f server/docker-compose.yml --profile observability up -d lgtm alloy

dev-observability-down:
	docker compose -f server/docker-compose.yml --profile observability stop alloy lgtm

dev-be-observed:
	mkdir -p -m 700 server/.logs
	cd server && OTEL_ENABLED=true LOG_FILE=.logs/api.json go run ./cmd/api

migrate-up:
	cd server && go run ./cmd/migrate up

migrate-down:
	cd server && go run ./cmd/migrate down

migrate-status:
	cd server && go run ./cmd/migrate status

migrate-create:
	@if [ -z "$(name)" ]; then echo "Usage: make migrate-create name=<migration_name>"; exit 1; fi
	cd server && go run ./cmd/migrate create "$(name)"

test: test-fe test-be

test-fe:
	npm run test --prefix client

# -count=1: Go would reuse a cached pass after api/ or testdata/ changes, because
# both live outside the server module.
test-be:
	cd server && go test -race -count=1 ./...

.PHONY: generate generate-api generate-db
generate: generate-api generate-db

generate-api:
	npm run generate:api --prefix client

generate-db:
	cd server && sqlc generate

.PHONY: test-integration
test-integration:
	cd server && REQUIRE_POSTGRES_TESTS=1 go test -race -count=1 ./internal/adapters/postgres/...

lint: lint-fe lint-be

lint-fe:
	npm run lint --prefix client

lint-be:
	cd server && go vet ./...

build: build-fe build-be

build-fe:
	npm run build --prefix client

build-be:
	cd server && go build ./...
