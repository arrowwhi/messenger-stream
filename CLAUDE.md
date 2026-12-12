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
make test-integration     # testcontainers Postgres 17, -tags=integration ./internal/...
make mocks                # go generate: gomock mocks of domain ports for usecase tests
make e2e                  # Playwright e2e from scratch: two builds, stand (Docker pg + :18080/:18081), run, cleanup; manual only, see e2e/README.md
make e2e-stand / e2e-clean  # bring the e2e stand up / tear it down (then: cd e2e && E2E_REUSE_STAND=1 npx playwright test)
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
- `internal/domain/{user,chat,call}` — entities, domain errors, **ports declared on the consumer side**. Stdlib only, no struct tags. `internal/domain/realtime` — the event publishing port (`Publisher`).
- `internal/usecase/{auth,chat,call,guest,ice}` — scenarios; depend on domain ports only. `ice` — ICE config for `GET /api/calls/ice` with TURN REST API credentials (coturn itself: `docs/COTURN.md`).
- `internal/repository/postgres` — infra `connections/postgres` pool, goose migrations via infra `migrate` (applied **at app start**, embedded from `migrations/`), `errors.go` maps pgx errors to domain errors (`user_errors.go` for the user domain). Repos call `*Pool` methods with the incoming ctx; `tx.go` `Transactor.WithinTx` puts the tx into ctx (nested → SAVEPOINT; fn may be retried — DB work only). `repository/memory` — call rooms and guest tokens (in-process state, not persisted).
- `internal/transport/http` — infra `http/server` (chi; Recoverer, RequestID, RealIP with `TrustedProxyHops` = `TRUSTED_PROXY_HOPS`, access log with `DisableBodyLogging: true`, `/healthz`, `/ready`, SIGTERM handling). `router.go` registers `/api/*` (unknown → JSON 404), `GET /ws` and `GET /ws/guest` (both behind `middleware.RequireOrigin`, 403 before upgrade) and the SPA catch-all; `api_routes.go` mounts the generated strict server (`dto.HandlerWithOptions`) as a chi group with Origin + session middleware (run before param/body parsing). `handler/api.go` — root `API`: handler groups (`Auth`, `Invites`, `Users`, `ICE`) embedded at depth 1, `Unimplemented` (all ops → 501) at depth 2; a new group = one embedded field + filling it in `api_routes.go`. Handlers return errors, `handler/errors.go` maps them via `converter.UserError` (add a mapper per domain). `middleware/`: `Session`/`RequireSession`, `PublicOperations` (must match `security: []`, tested), `GuestOperations` (must match `guestBearer`, tested; guest via the `GuestAuthenticator` port, nil until stage 7 → 401), `Origin`, `RequireOrigin`, `Cookies`.
- `internal/transport/ws` — WebSocket hub (`coder/websocket`): `/ws` (session cookie) and `/ws/guest` (`guest.auth`), in-memory registry, bounded per-connection outgoing queue with one writer, limits in `HubConfig`, command routing via `Hub.Handle` (ack/error by the hub), built-in `ping` and `typing`, `CloseSession` on logout, `Shutdown` as the server shutdown hook. Implements `domain/realtime.Publisher` (events → frames in `ws/converter.Event`). Mutations go through REST; WS carries server events and ephemeral client messages.
- `internal/pkg/logger` — wrapper over infra zerolog logger; add fields with `logger.With(ctx, k, v)`, write with `logger.Info(ctx)...Msg(...)`.
- Not used on purpose: metrics, tracing, Swagger, Redis, a separate migrate binary.

Many packages are still `doc.go` stubs describing their responsibility and the PLAN.md stage that fills them.

### Frontend (`web/src`)

Feature-sliced, full description in `docs/ARCHITECTURE.md` (Фронтенд): `app/` (root, react-router routes in `router.tsx`, layouts `AppShell` / `AuthLayout` / `GuestLayout`), `pages/<section>/` (one folder per section; `dev-ui/` is the dev-only showcase at `/__ui`, never in the prod bundle), `widgets/`, `features/`, `entities/` (screen tasks), `shared/` (`ui/` kit, `styles/` tokens, `theme/`, `hooks/`, `lib/`, `config/`), `api/` (`http.ts`). Import alias `@/` → `src`.

- UI kit: `shared/ui/<Name>/{Name.tsx,Name.module.css,index.ts}`, imported only via `@/shared/ui`. Props are a stable contract — only additions, no changes. Chat and call components do not go into `shared/ui` (they live in `entities/`/`widgets/`).
- Styling: CSS Modules (camelCase classes) + CSS variables only, no hex in components. Variants via `data-variant`/`data-size`, states via pseudo-classes and `aria-*`; interactive components also accept `data-preview="hover|pressed|focus"` for the showcase.
- Tokens: `styles/tokens.css` (DESIGN.md §1.1–1.4, `bg/app` → `--bg-app`, themes via `[data-theme]` on `<html>`), `styles/accent.css` (everything derived from the accent — change the accent there), `styles/typography.css` (Inter Variable from `@fontsource-variable/inter`, latin + cyrillic). Breakpoints: `shared/config/breakpoints.ts` + `useMediaQuery` / `useBreakpoint`.
- Icons: `Icon` with a typed registry in `shared/ui/Icon/icons.ts`; never import `lucide-react` elsewhere.
- Product name: `VITE_APP_NAME` in `web/.env` (committed) → `shared/config/brand.ts` and `<title>`.

React 19, Vite, TypeScript strict, ESLint + Prettier. Built `web/dist` is embedded via `web/embed.go`; only `web/dist/.gitkeep` is committed (kept by `web/public/.gitkeep`).

## Rules

- Comments and docs in Russian; package stubs keep their `doc.go` comment up to date when filled.
- Never log request/response bodies, passwords, session tokens or message text.
- Every migration needs a working `-- +goose Down`; never edit an applied migration.
- Unit tests must not need Docker or network; DB tests go under the `integration` build tag.
- Keep memory and image size in mind (target VPS has 1.9 GB RAM shared with other apps).
