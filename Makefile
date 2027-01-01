SHELL := /bin/bash
COMPOSE := docker compose -f server/docker-compose.yml

.PHONY: help \
	install dev dev-fe dev-be dev-infra dev-infra-down \
	dev-observability dev-observability-down dev-be-observed \
	migrate-up migrate-down migrate-status migrate-create \
	generate generate-api generate-db \
	test test-fe test-be test-integration test-e2e \
	lint lint-fe lint-be build build-fe build-be vuln

help:
	@printf '%s\n' \
		'Run' \
		'  make install                 Install frontend and backend dependencies' \
		'  make dev                     Run frontend (:5173) and API (:8080); also dev-fe, dev-be' \
		'  make dev-infra               Start PostgreSQL, Redis and Mailpit (inbox :8025)' \
		'  make dev-infra-down          Stop them; data is kept' \
		'' \
		'Database' \
		'  make migrate-up              Apply migrations; also migrate-status, migrate-down' \
		'  make migrate-create name=<n> Create a migration pair' \
		'' \
		'Check' \
		'  make test                    All unit and integration tests; also test-fe, test-be' \
		'  make test-integration        PostgreSQL tests; fails instead of skipping without Docker' \
		'  make test-e2e                Browser tests (PLAYWRIGHT_CHANNEL=chrome uses installed Chrome)' \
		'  make lint                    oxlint and go vet; also lint-fe, lint-be' \
		'  make build                   Type-check and build; also build-fe, build-be' \
		'  make vuln                    Scan dependencies for known vulnerabilities' \
		'' \
		'Generate' \
		'  make generate                generate-api (api/openapi.yaml) and generate-db (needs sqlc)' \
		'' \
		'Telemetry (optional)' \
		'  make dev-observability       Start local Grafana (:3000) and Alloy; stop with -down' \
		'  make dev-be-observed         Run the API with telemetry on'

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
	$(COMPOSE) up -d

dev-infra-down:
	$(COMPOSE) down

dev-observability:
	mkdir -p -m 700 server/.logs
	$(COMPOSE) --profile observability up -d lgtm alloy

dev-observability-down:
	$(COMPOSE) --profile observability stop alloy lgtm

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

generate: generate-api generate-db

generate-api:
	npm run generate:api --prefix client

generate-db:
	cd server && sqlc generate

test: test-fe test-be

test-fe:
	npm run test --prefix client

# -count=1: Go would reuse a cached pass after api/ or testdata/ changes, because
# both live outside the server module.
test-be:
	cd server && go test -race -count=1 ./...

test-integration:
	cd server && REQUIRE_POSTGRES_TESTS=1 go test -race -count=1 ./internal/adapters/postgres/...

test-e2e:
	npm run test:e2e --prefix client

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

# npm covers only what ships to users; run `npm audit` in client/ for dev tools.
vuln:
	cd server && go run golang.org/x/vuln/cmd/govulncheck@latest ./...
	npm audit --omit=dev --prefix client
