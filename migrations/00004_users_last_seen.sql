-- Когда пользователь был в сети в последний раз (присутствие, api/PROTOCOL.md
-- раздел 3.1). Само «в сети» живёт в памяти сервиса; колонка нужна, чтобы
-- «был(а) в сети …» переживало рестарт. NULL — ни разу не заходил.
-- Пишется при переходе в сеть, при уходе из сети (после паузы) и при
-- остановке сервера; читается вместе с кругом видимости (chat_members).

-- +goose Up
ALTER TABLE users ADD COLUMN last_seen_at timestamptz NULL;

-- +goose Down
ALTER TABLE users DROP COLUMN last_seen_at;
