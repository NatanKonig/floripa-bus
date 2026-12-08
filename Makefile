# Todos os alvos rodam a partir da raiz do repositório.
# O código Go fica em collector/; os alvos de Go entram nele.

GOOSE := go run github.com/pressly/goose/v3/cmd/goose@v3.30.2
DAY ?= $(shell date +%F)
TEST_DATABASE_URL ?= postgres://floripa:floripa@localhost:5432/floripa_bus_test?sslmode=disable

.PHONY: up down log psql run test lint format migration web web-data web-test

up: ## sobe o Postgres (TimescaleDB + PostGIS) em segundo plano
	@docker compose up -d postgres

down: ## derruba os containers (os dados ficam no volume)
	@docker compose down

log: ## acompanha os logs dos containers
	@docker compose logs -f

psql: ## abre um console SQL no banco local
	@docker compose exec postgres psql -U floripa -d floripa_bus

run: ## roda o coletor localmente (requer `make up`)
	@cd collector && go run ./cmd/collector

test: ## roda todos os testes; os de banco exigem `make up`
	@cd collector && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race ./...

lint: ## checa formatação e regras do golangci-lint
	@cd collector && golangci-lint run ./...

format: ## formata o código (gofmt + goimports)
	@cd collector && golangci-lint fmt ./...

migration: ## cria uma migração: make migration TITLE=create_something
	@test -n "$(TITLE)" || (echo "Informe o título: make migration TITLE=create_something" && exit 1)
	@cd collector && $(GOOSE) -dir migrations create $(TITLE) sql

web-data: ## exporta um dia para o timelapse: make web-data DAY=2026-12-07
	@docker compose exec -T postgres psql -U floripa -d floripa_bus -At -v day=$(DAY) -f - < web/scripts/export-day.sql > web/public/data/day.json
	@echo "web/public/data/day.json ($(DAY))"

web: ## roda o front em modo desenvolvimento (requer `make web-data`)
	@cd web && npm install --silent && npx vite

web-test: ## testes do front
	@cd web && npx vitest run
