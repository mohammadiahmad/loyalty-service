.PHONY: help db-up db-init api run run-api load-ride-event run-mock-event

export POSTGRES_DB ?= loyalty
export POSTGRES_USER ?= loyalty
export POSTGRES_PASSWORD ?= loyalty_dev_password
export POSTGRES_PORT ?= 5432

DATABASE_URL ?= postgres://$(POSTGRES_USER):$(POSTGRES_PASSWORD)@localhost:$(POSTGRES_PORT)/$(POSTGRES_DB)?sslmode=disable
EVENT_FILE ?= fixtures/ride_completed.json
EXPIRATION_DAYS ?=

help:
	@echo "Targets:"
	@echo "  make db-up                         Start PostgreSQL"
	@echo "  make db-init                       Start PostgreSQL and apply init.sql"
	@echo "  make run                           Start the local HTTP API"
	@echo "  make api                           Alias for make run"
	@echo "  make load-ride-event EXPIRATION_DAYS=N  Load the fake ride event (mock policy)"
	@echo "  make load-ride-event EXPIRATION_DAYS=N EVENT_FILE=path/to/event.json"
	@echo "  make run-mock-event EXPIRATION_DAYS=N  Alias for make load-ride-event"

db-up:
	docker compose up -d --wait db

db-init: db-up
	docker compose exec -T db psql -U "$(POSTGRES_USER)" -d "$(POSTGRES_DB)" < init.sql

api: db-init
	APP_ENV=development DATABASE_URL="$(DATABASE_URL)" go run ./cmd/api

run: api

run-api: api

load-ride-event:
	@test -n "$(EXPIRATION_DAYS)" || { echo "Set EXPIRATION_DAYS to the mock expiration duration in days"; exit 2; }
	$(MAKE) db-init
	DATABASE_URL="$(DATABASE_URL)" go run ./cmd/load-ride-event -event "$(EVENT_FILE)" -expiration-days "$(EXPIRATION_DAYS)"

run-mock-event: load-ride-event
