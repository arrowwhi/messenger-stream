# Образ сервиса: фронтенд и миграции встроены в один статический бинарник.
# Сборка: make docker (или docker build -f deployments/docker/Dockerfile .)

# --- 1. фронтенд ---
FROM node:24-alpine AS web
WORKDIR /src/web

# Зависимости отдельным слоем: они меняются реже исходников.
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund

COPY web/ ./
RUN npm run build

# --- 2. бинарник ---
FROM golang:1.27-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=web /src/web/dist ./web/dist

ARG VERSION=dev
ARG COMMIT=none
ARG BUILD_TIME=unknown

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags "-s -w \
      -X 'github.com/arrowwhi/messenger-stream/internal/app.version=${VERSION}' \
      -X 'github.com/arrowwhi/messenger-stream/internal/app.commit=${COMMIT}' \
      -X 'github.com/arrowwhi/messenger-stream/internal/app.buildTime=${BUILD_TIME}'" \
    -o /out/app ./cmd/app

# --- 3. итоговый образ ---
# distroless/static: только CA-сертификаты, tzdata и пользователь nonroot — ни shell, ни curl.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/app /app

# Мягкий лимит памяти Go-рантайма: на VPS с 1,9 ГБ GC начинает работать
# активнее, не дожидаясь, пока процесс разрастётся. Переопределяется в Coolify.
ENV GOMEMLIMIT=96MiB \
    APP_ENV=prod \
    HTTP_PORT=8080

USER nonroot:nonroot
EXPOSE 8080

# В distroless нет curl, поэтому проверку делает сам бинарник.
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=3 \
    CMD ["/app", "healthcheck"]

ENTRYPOINT ["/app"]
CMD ["serve"]
