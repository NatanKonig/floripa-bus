# Todos os alvos rodam a partir da raiz do repositório.
# O código Go fica em collector/; os alvos de Go entram nele.

GOOSE := go run github.com/pressly/goose/v3/cmd/goose@v3.30.2
FROM ?= $(shell date -d '8 days ago' +%F)
TO ?= $(shell date +%F)
PSQL = docker compose exec -T postgres psql -U floripa -d floripa_bus -At
NODE = if [ -s "$$HOME/.nvm/nvm.sh" ]; then . "$$HOME/.nvm/nvm.sh" && nvm use --silent; fi &&
TEST_DATABASE_URL ?= postgres://floripa:floripa@localhost:5432/floripa_bus_test?sslmode=disable

.PHONY: up down log psql run api test lint format migration web web-build web-data web-test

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

api: ## serve as posições ao vivo em :8080 para o mapa (requer `make up`)
	@cd collector && go run ./cmd/api

test: ## roda todos os testes; os de banco exigem `make up`
	@cd collector && TEST_DATABASE_URL="$(TEST_DATABASE_URL)" go test -race ./...

lint: ## checa formatação e regras do golangci-lint
	@cd collector && golangci-lint run ./...

format: ## formata o código (gofmt + goimports)
	@cd collector && golangci-lint fmt ./...

migration: ## cria uma migração: make migration TITLE=create_something
	@test -n "$(TITLE)" || (echo "Informe o título: make migration TITLE=create_something" && exit 1)
	@cd collector && $(GOOSE) -dir migrations create $(TITLE) sql

web-data: ## exporta o índice, cada dia completo (os já exportados ficam) e a velocidade dos dias úteis entre FROM e TO
	@mkdir -p web/public/data/days
	@$(PSQL) -f - < web/scripts/export-manifest.sql > web/public/data/manifest.json
	@for day in $$(python3 -c 'import json,sys; print(*[day for day, *_ in json.load(sys.stdin)["days"]])' < web/public/data/manifest.json); do \
		file=web/public/data/days/$$day.json; \
		[ -s $$file ] || { echo "exportando $$day"; $(PSQL) -v day=$$day -f - < web/scripts/export-day.sql > $$file; }; \
	done
	@$(PSQL) -v from=$(FROM) -v to=$(TO) -f - < web/scripts/export-speed.sql > web/public/data/speed.json
	@echo "web/public/data: $$(ls web/public/data/days | wc -l) dias, velocidade de $(FROM) a $(TO)"

web: ## roda o site em modo desenvolvimento, aberto na rede local (requer `make web-data` e `make api`)
	@cd web && $(NODE) npm install --silent && npx astro dev --host

web-build: ## gera o site estático em web/dist
	@cd web && $(NODE) npm install --silent && npm run build

web-test: ## testes do front
	@cd web && $(NODE) npx vitest run
