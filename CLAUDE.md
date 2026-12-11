# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

Stream — a private messenger for a group of friends: direct and group chats plus P2P mesh voice calls (up to 5 people, one screen share) and guest links to a call. One Go service (REST, WebSocket, embedded React frontend), single instance, no Redis; PostgreSQL; deployed by Coolify to a small VPS (2 cores, 1.9 GB RAM) — keep the image and memory footprint small.

Product source of truth: `PLAN.md` (stages 0–8). UI and design tokens: `DESIGN.md`. System design: `docs/ARCHITECTURE.md` — read it before adding layers, tables, endpoints or WebSocket events, and update it when a decision changes. Do not edit `PLAN.md` or `DESIGN.md` unless asked.

## Language rules

- Docs, code comments, user-facing strings (UI, API error messages) — **Russian**.
- Identifiers, log messages, commit messages (conventional commits) — **English**.

## Commands

```bash
make compose-infra        # postgres only (localhost:5432), for make run / make dev
make run                  # service on :8080 (reads .env; copy from .env.example)
make dev                  # hot reload via air (make tools)
make web                  # Vite on :5173, proxies /api /ws /healthz /ready to :8080
make build                # web build + Go binary bin/app with version ldflags
make up / make down       # full stack in Docker (APP_PORT / POSTGRES_PORT override ports)
make lint                 # golangci-lint v2 (config includes the `integration` build tag)
make fmt                  # gofumpt + prettier
make test                 # unit tests: go test -race -count=1 ./...  (no network, no Docker)
make test-integration     # testcontainers Postgres 17, -tags=integration ./internal/repository/...
make mocks                # go generate: gomock mocks of domain ports for usecase tests
```

Admin (no HTTP, no migrations; password from a no-echo terminal prompt or one line of stdin, never a flag/arg/env):
`go run ./cmd/app admin create-user -login anna -name "Анна" [-email …]`, `go run ./cmd/app admin reset-password -login anna` (also closes all sessions). In Docker: `docker compose exec -T app /app admin …`.

Single test: `go test -race -count=1 -run TestName ./internal/config/`.
Integration: `go test -count=1 -tags=integration -run TestName ./internal/repository/postgres/` (if the testcontainers reaper conflicts with Docker: `TESTCONTAINERS_RYUK_DISABLED=true`).

Frontend (`cd web`): `npm run dev | build | lint | typecheck | format | format:check`.

## Architecture

Clean architecture, dependencies point inward: `domain` ← `usecase` ← `repository` / `transport` ← `app`.

- `cmd/app/main.go` — thin entry: `serve` (default), `healthcheck` (GET `127.0.0.1:$HTTP_PORT/healthz`, exit 0/1, used by Docker HEALTHCHECK in distroless), `version`, `admin create-user|reset-password`.
- `internal/app` — manual wiring: config → logger → pg pool → migrations → health registry → HTTP server + routes. New dependencies are wired here explicitly.
- `internal/config` — env (+ `.env` via godotenv) → `Config`; all problems reported in one error. Mapped into `github.com/arrowwhi/infrastructure` configs elsewhere, env names are our own.
- `internal/domain/{user,chat,call}` — entities, domain errors, **ports declared on the consumer side**. Stdlib only, no struct tags.
- `internal/usecase/{auth,chat,call,guest}` — scenarios; depend on domain ports only.
- `internal/repository/postgres` — infra `connections/postgres` pool, goose migrations via infra `migrate` (applied **at app start**, embedded from `migrations/`), `errors.go` maps pgx errors to domain errors (`user_errors.go` for the user domain). Repos call `*Pool` methods with the incoming ctx; `tx.go` `Transactor.WithinTx` puts the tx into ctx (nested → SAVEPOINT; fn may be retried — DB work only). `repository/memory` — call rooms and guest tokens (in-process state, not persisted).
- `internal/transport/http` — infra `http/server` (chi; Recoverer, RequestID, RealIP, access log with `DisableBodyLogging: true`, `/healthz`, `/ready`, SIGTERM handling). `router.go` registers `/api/*` (unknown → JSON 404) and the SPA catch-all; `api_routes.go` mounts the generated strict server (`dto.HandlerWithOptions`) as a chi group with Origin + session middleware (run before param/body parsing). `handler/api.go` — root `API`: handler groups (`Auth`, `Invites`, `Users`) embedded at depth 1, `Unimplemented` (all ops → 501) at depth 2; a new group = one embedded field + filling it in `api_routes.go`. Handlers return errors, `handler/errors.go` maps them via `converter.UserError` (add a mapper per domain). `middleware/`: `Session`/`RequireSession`, `PublicOperations` (must match `security: []`, tested), `Origin`, `Cookies`.
- `internal/transport/ws` — WebSocket hub/protocol (stage 2, `coder/websocket`). Mutations go through REST; WS carries server events and ephemeral client messages.
- `internal/pkg/logger` — wrapper over infra zerolog logger; add fields with `logger.With(ctx, k, v)`, write with `logger.Info(ctx)...Msg(...)`.
- Not used on purpose: metrics, tracing, Swagger, Redis, a separate migrate binary.

Many packages are still `doc.go` stubs describing their responsibility and the PLAN.md stage that fills them.

### Frontend (`web/src`)

Feature-sliced: `app/` (root, react-router routes), `pages/`, `widgets/`, `features/`, `entities/`, `shared/` (ui, hooks, `styles/tokens.css` with DESIGN.md tokens for `[data-theme='light'|'dark']`, `theme/` — system default + localStorage, mirrored by the inline script in `index.html`), `api/` (`http.ts` fetch wrapper). CSS Modules + CSS variables only (no hex in components). React 19, Vite, TypeScript strict, ESLint + Prettier. Built `web/dist` is embedded via `web/embed.go`; only `web/dist/.gitkeep` is committed (kept by `web/public/.gitkeep`).

## Rules

- Comments and docs in Russian; package stubs keep their `doc.go` comment up to date when filled.
- Never log request/response bodies, passwords, session tokens or message text.
- Every migration needs a working `-- +goose Down`; never edit an applied migration.
- Unit tests must not need Docker or network; DB tests go under the `integration` build tag.
- Keep memory and image size in mind (target VPS has 1.9 GB RAM shared with other apps).
