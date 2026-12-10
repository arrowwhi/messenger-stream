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
	go test -race -count=1 -tags=integration ./internal/repository/...

.PHONY: lint
lint: ## Линтер Go (golangci-lint v2)
	golangci-lint run ./...

.PHONY: fmt
fmt: ## Форматирование Go (gofumpt) и фронтенда (prettier)
	gofumpt -l -w cmd internal migrations web/embed.go
	cd web && npm run format

.PHONY: tools
tools: ## Установить инструменты разработки (gofumpt, air); golangci-lint — см. README
	go install mvdan.cc/gofumpt@latest
	go install github.com/air-verse/air@latest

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
