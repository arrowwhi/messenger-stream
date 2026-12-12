#!/usr/bin/env bash
# Локальный стенд для e2e-тестов (e2e/README.md).
#
#   stand.sh build   две сборки: bin/e2e-chats (VITE_CALLS_ENABLED=0) и bin/e2e-calls (=1)
#   stand.sh up      Postgres 17 в отдельном контейнере (tmpfs) + два сервера, ждёт /ready
#   stand.sh down    остановить серверы, удалить контейнер и временные файлы стенда
#
# Обычный make up / make compose-infra и их volume не трогаются: у стенда свой
# контейнер, свои базы и свои порты. Состояние (pid, логи, stand.env) — во временной
# папке вне репозитория (E2E_STATE_DIR).
# -E: trap ERR из up срабатывает и при ошибке внутри функций (start_server, wait_ready).
set -Eeuo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
STATE_DIR="${E2E_STATE_DIR:-${TMPDIR:-/tmp}/stream-e2e}"
STATE_DIR="${STATE_DIR%/}"
CONTAINER="${E2E_PG_CONTAINER:-stream-e2e-pg}"
PG_IMAGE="${E2E_PG_IMAGE:-postgres:17-alpine}"
CHATS_PORT="${E2E_CHATS_PORT:-18080}"
CALLS_PORT="${E2E_CALLS_PORT:-18081}"

log() { printf '[stand] %s\n' "$*" >&2; }

# --- сборка ---

build() {
  cd "$ROOT"
  [ -d web/node_modules ] || (cd web && npm ci --no-audit --no-fund)
  # web/dist один на обе сборки: собираем по очереди, а прежнее содержимое
  # (сборку разработчика) возвращаем на место, чтобы make run не получил сборку стенда.
  local backup
  backup="$(mktemp -d "${TMPDIR:-/tmp}/stream-e2e-dist.XXXXXX")"
  cp -R web/dist/. "$backup/"
  trap 'rm -rf "$ROOT/web/dist" && mkdir -p "$ROOT/web/dist" && cp -R "'"$backup"'/." "$ROOT/web/dist/" && rm -rf "'"$backup"'"' EXIT
  mkdir -p bin
  local flag name
  for pair in 0:chats 1:calls; do
    flag="${pair%%:*}"
    name="${pair#*:}"
    log "build web (VITE_CALLS_ENABLED=$flag) -> bin/e2e-$name"
    # Переменная процесса важнее web/.env, сам файл не меняется.
    (cd web && VITE_CALLS_ENABLED="$flag" npm run build --silent >/dev/null)
    CGO_ENABLED=0 go build -trimpath -o "bin/e2e-$name" ./cmd/app
  done
}

# --- остановка ---

down() {
  if [ -d "$STATE_DIR" ]; then
    for pidfile in "$STATE_DIR"/*.pid; do
      [ -f "$pidfile" ] || continue
      local pid
      pid="$(cat "$pidfile")"
      if kill -0 "$pid" 2>/dev/null; then
        kill "$pid" 2>/dev/null || true
        for _ in $(seq 1 50); do kill -0 "$pid" 2>/dev/null || break; sleep 0.1; done
        kill -9 "$pid" 2>/dev/null || true
      fi
      rm -f "$pidfile"
    done
  fi
  if docker ps -aq --filter "name=^/${CONTAINER}$" | grep -q .; then
    docker rm -f "$CONTAINER" >/dev/null
    log "container $CONTAINER removed"
  fi
  # Логи серверов оставляем при E2E_KEEP_LOGS=1 (разбор упавшего прогона).
  if [ "${E2E_KEEP_LOGS:-0}" = "1" ]; then
    rm -f "$STATE_DIR/stand.env"
  else
    rm -rf "$STATE_DIR"
  fi
}

# --- запуск ---

port_busy() { lsof -nP -iTCP:"$1" -sTCP:LISTEN >/dev/null 2>&1; }

wait_ready() {
  local url="$1" name="$2" pidfile="$3"
  for _ in $(seq 1 120); do
    if curl -fsS -o /dev/null "$url/ready" 2>/dev/null; then return 0; fi
    if ! kill -0 "$(cat "$pidfile")" 2>/dev/null; then
      log "server $name exited, log: $STATE_DIR/$name.log"
      tail -n 30 "$STATE_DIR/$name.log" >&2 || true
      return 1
    fi
    sleep 0.5
  done
  log "server $name is not ready after 60s, log: $STATE_DIR/$name.log"
  return 1
}

start_server() {
  local name="$1" port="$2" db="$3"
  local bin="$ROOT/bin/e2e-$name"
  [ -x "$bin" ] || { log "no $bin: run 'stand.sh build' first"; return 1; }
  # Только нужные переменные: .env разработчика не читается (-env=), ICE пустой —
  # на одной машине хватает host-кандидатов; лимиты частоты включены, как в бою.
  env -i PATH="$PATH" HOME="$HOME" TMPDIR="${TMPDIR:-/tmp}" \
    APP_ENV=dev LOG_LEVEL="${E2E_LOG_LEVEL:-info}" \
    HTTP_HOST=127.0.0.1 HTTP_PORT="$port" PUBLIC_URL= \
    POSTGRES_DSN="$PG_DSN_BASE/$db?sslmode=disable" \
    STUN_URLS= TURN_URLS= TURN_SECRET= \
    RATE_LIMIT_ENABLED="${E2E_RATE_LIMIT_ENABLED:-true}" \
    "$bin" -env= serve >"$STATE_DIR/$name.log" 2>&1 &
  echo $! >"$STATE_DIR/$name.pid"
  wait_ready "http://127.0.0.1:$port" "$name" "$STATE_DIR/$name.pid"
  log "server $name: http://127.0.0.1:$port (db $db)"
}

up() {
  # Подчистить остатки упавшего прогона (контейнер с тем же именем, старые процессы).
  down
  mkdir -p "$STATE_DIR"
  chmod 700 "$STATE_DIR"
  trap 'trap - ERR INT TERM; log "stand failed, cleaning up"; down' ERR INT TERM

  for p in "$CHATS_PORT" "$CALLS_PORT"; do
    if port_busy "$p"; then log "port $p is busy (E2E_CHATS_PORT / E2E_CALLS_PORT)"; false; fi
  done

  # Пароль базы — случайный на каждый запуск, контейнер слушает только 127.0.0.1.
  local pg_password
  pg_password="$(openssl rand -hex 16)"
  docker run -d --name "$CONTAINER" \
    --label stream-e2e=1 \
    --tmpfs /var/lib/postgresql/data:rw \
    -e POSTGRES_USER=stream -e POSTGRES_PASSWORD="$pg_password" -e POSTGRES_DB=stream \
    -p "127.0.0.1:${E2E_PG_PORT:-0}:5432" \
    "$PG_IMAGE" >/dev/null
  local pg_port
  pg_port="$(docker port "$CONTAINER" 5432/tcp | head -n1 | sed 's/.*://')"
  log "postgres: container $CONTAINER, 127.0.0.1:$pg_port"

  # Образ перезапускает postgres после инициализации: ждём, пока запрос пройдёт по TCP.
  local ok=0
  for _ in $(seq 1 120); do
    if docker exec "$CONTAINER" psql -h 127.0.0.1 -U stream -d stream -tAc 'select 1' >/dev/null 2>&1; then
      ok=1
      break
    fi
    sleep 0.5
  done
  [ "$ok" = 1 ] || { log "postgres is not ready"; false; }
  for db in e2e_chats e2e_calls; do
    docker exec "$CONTAINER" psql -h 127.0.0.1 -U stream -d stream -qc "CREATE DATABASE $db" >/dev/null
  done

  PG_DSN_BASE="postgres://stream:${pg_password}@127.0.0.1:${pg_port}"
  start_server chats "$CHATS_PORT" e2e_chats
  start_server calls "$CALLS_PORT" e2e_calls

  umask 077
  cat >"$STATE_DIR/stand.env" <<EOF
E2E_ROOT=$ROOT
E2E_PG_CONTAINER=$CONTAINER
E2E_CHATS_URL=http://127.0.0.1:$CHATS_PORT
E2E_CALLS_URL=http://127.0.0.1:$CALLS_PORT
E2E_CHATS_DSN=$PG_DSN_BASE/e2e_chats?sslmode=disable
E2E_CALLS_DSN=$PG_DSN_BASE/e2e_calls?sslmode=disable
EOF
  trap - ERR INT TERM
  log "stand is up, state: $STATE_DIR"
}

case "${1:-}" in
  build) build ;;
  up) up ;;
  down) down ;;
  *)
    echo "usage: $0 build|up|down" >&2
    exit 2
    ;;
esac
