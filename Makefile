.DEFAULT_GOAL := help

MODULE      := github.com/arrowwhi/messenger-stream
BIN         := bin/app
IMAGE       ?= messenger-stream
VERSION     ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT      ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
BUILD_TIME  ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS     := -s -w \
	-X '$(MODULE)/internal/app.version=$(VERSION)' \
	-X '$(MODULE)/internal/app.commit=$(COMMIT)' \
	-X '$(MODULE)/internal/app.buildTime=$(BUILD_TIME)'

# Версии генераторов и линтеров контрактов (api/): закреплены, чтобы
# make gen давал одинаковый результат локально и в CI.
OAPI_CODEGEN_VERSION ?= v2.9.0
REDOCLY_VERSION      ?= 2.90.0
ASYNCAPI_VERSION     ?= 6.3.1
OAPI_CODEGEN := go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@$(OAPI_CODEGEN_VERSION)
REDOCLY      := npx --yes @redocly/cli@$(REDOCLY_VERSION)
ASYNCAPI     := npx --yes @asyncapi/cli@$(ASYNCAPI_VERSION)
# Сгенерированные файлы (проверяет gen-check).
GENERATED    := internal/transport/http/dto/api.gen.go web/src/api/generated
# Телеметрия CLI выключена; AsyncAPI CLI читает настройку из файла.
export REDOCLY_TELEMETRY := off
export REDOCLY_SUPPRESS_UPDATE_NOTICE := true
export ASYNCAPI_METRICS_CONFIG_PATH := $(CURDIR)/tmp/asyncapi-analytics.json

.PHONY: help
help: ## Список целей
	@grep -hE '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

# --- запуск ---

.PHONY: run
run: ## Запустить сервис локально (читает .env)
	go run -ldflags "$(LDFLAGS)" ./cmd/app

.PHONY: dev
dev: ## Бэкенд с hot reload (air)
	air -c .air.toml

.PHONY: web
web: web-install ## Vite dev-сервер фронтенда (проксирует API на :8080)
	cd web && npm run dev

.PHONY: web-install
web-install: ## Установить зависимости фронтенда
	cd web && npm ci

# --- сборка ---

.PHONY: build
build: web-build ## Собрать бинарник со встроенным фронтендом в bin/app
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/app

.PHONY: web-build
web-build: web-install ## Собрать фронтенд в web/dist
	cd web && npm run build

.PHONY: docker
docker: ## Собрать образ
	docker build -f deployments/docker/Dockerfile -t $(IMAGE):$(VERSION) \
		--build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) --build-arg BUILD_TIME=$(BUILD_TIME) .

# --- проверки ---

.PHONY: test
test: ## Unit-тесты (без Docker и сети)
	go test -race -count=1 ./...

.PHONY: test-integration
test-integration: ## Интеграционные тесты (testcontainers, нужен Docker)
	go test -race -count=1 -tags=integration ./internal/...

.PHONY: lint
lint: ## Линтер Go (golangci-lint v2)
	golangci-lint run ./...

.PHONY: mocks
mocks: ## Перегенерировать моки портов для unit-тестов usecase (go.uber.org/mock)
	go generate ./internal/usecase/...

# --- контракты API (api/) ---

.PHONY: gen
gen: gen-go gen-ts ## Перегенерировать код из api/ (Go-сервер и DTO, типы TypeScript)

.PHONY: gen-go
gen-go: ## Серверный интерфейс chi и DTO REST из api/openapi.yaml (oapi-codegen)
	@mkdir -p tmp
	@# oapi-codegen не именует схемы из соседних файлов — сначала собираем спецификацию в один файл.
	$(REDOCLY) bundle api/openapi.yaml -o tmp/openapi.bundle.yaml
	$(OAPI_CODEGEN) -config api/oapi-codegen.yaml tmp/openapi.bundle.yaml

.PHONY: gen-ts
gen-ts: ## Типы TypeScript из api/openapi.yaml и api/ws/protocol.yaml
	@test -d web/node_modules || (cd web && npm ci --no-audit --no-fund)
	cd web && npm run gen:api

.PHONY: gen-check
gen-check: gen ## Проверить, что сгенерированный код совпадает с api/ (для CI)
	@if [ -n "$$(git status --porcelain -- $(GENERATED))" ]; then \
		git status --porcelain -- $(GENERATED); git diff --stat -- $(GENERATED); \
		echo "Сгенерированный код устарел: выполните make gen и закоммитьте изменения."; \
		exit 1; \
	fi

.PHONY: api-lint
api-lint: ## Линт спецификаций: Redocly (OpenAPI) и AsyncAPI CLI
	$(REDOCLY) lint --config api/redocly.yaml api/openapi.yaml
	@mkdir -p tmp
	@test -f $(ASYNCAPI_METRICS_CONFIG_PATH) || \
		printf '{"analyticsEnabled":"false","infoMessageShown":"true","userID":"none"}' > $(ASYNCAPI_METRICS_CONFIG_PATH)
	$(ASYNCAPI) validate api/asyncapi.yaml

.PHONY: fmt
fmt: ## Форматирование Go (gofumpt) и фронтенда (prettier)
	gofumpt -l -w cmd internal migrations web/embed.go
	cd web && npm run format

.PHONY: tools
tools: ## Установить инструменты разработки (gofumpt, air); golangci-lint — см. README
	go install mvdan.cc/gofumpt@latest
	go install github.com/air-verse/air@latest

# --- e2e (Playwright, только вручную; e2e/README.md) ---

E2E_STAND := bash e2e/scripts/stand.sh

.PHONY: e2e
e2e: e2e-install e2e-build ## Сквозные тесты с нуля: сборки, стенд (Docker), прогон, уборка
	@status=0; cd e2e && npx playwright test $(E2E_ARGS) || status=$$?; \
		cd .. && $(E2E_STAND) down; exit $$status

.PHONY: e2e-install
e2e-install: ## Зависимости e2e и Chromium для Playwright
	cd e2e && npm ci --no-audit --no-fund && npx playwright install chromium

.PHONY: e2e-build
e2e-build: ## Две сборки для e2e: bin/e2e-chats (без звонков) и bin/e2e-calls
	$(E2E_STAND) build

.PHONY: e2e-stand
e2e-stand: ## Поднять стенд e2e отдельно (потом: cd e2e && E2E_REUSE_STAND=1 npx playwright test)
	$(E2E_STAND) up

.PHONY: e2e-clean
e2e-clean: ## Остановить стенд e2e, удалить его контейнер и временные файлы
	$(E2E_STAND) down

# --- окружение ---

.PHONY: up
up: ## Поднять postgres + приложение в Docker
	docker compose up -d --build

.PHONY: down
down: ## Остановить окружение (данные базы сохраняются в volume)
	docker compose down

.PHONY: compose-infra
compose-infra: ## Поднять только postgres (для make run / make dev)
	docker compose up -d postgres

.PHONY: logs
logs: ## Логи приложения в Docker
	docker compose logs -f app
