-- Схема мессенджера: пользователи, сессии, инвайты, чаты, участники, сообщения,
-- реакции. Контракт API — api/openapi.yaml, описание — api/README.md.
-- Звонки, гостевые ссылки и чат звонка в базе не хранятся (только в памяти).
--
-- Удаление пользователей приложением не предусмотрено; ON DELETE выбраны так,
-- чтобы ручное удаление администратором не оставляло висячих ссылок, а там,
-- где удаление сломало бы чужую переписку (автор сообщения, владелец группы),
-- оно запрещено (RESTRICT).

-- +goose Up
CREATE TABLE users (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    -- Логин хранится в нижнем регистре, поэтому обычная уникальность = без учёта регистра.
    login         text        NOT NULL,
    name          text        NOT NULL,
    email         text        NULL,
    password_hash text        NOT NULL,
    created_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT users_login_key UNIQUE (login),
    CONSTRAINT users_login_check CHECK (login ~ '^[a-z0-9_]{3,32}$'),
    CONSTRAINT users_name_check CHECK (char_length(name) BETWEEN 1 AND 64),
    CONSTRAINT users_email_check CHECK (email IS NULL OR char_length(email) BETWEEN 3 AND 254)
);

CREATE TABLE sessions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id      bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    -- SHA-256 случайного токена из cookie; сам токен не хранится.
    token_hash   bytea       NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL,
    CONSTRAINT sessions_token_hash_key UNIQUE (token_hash),
    CONSTRAINT sessions_token_hash_check CHECK (octet_length(token_hash) = 32)
);
CREATE INDEX sessions_user_id_idx ON sessions (user_id);
-- Для фоновой чистки просроченных сессий.
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE invites (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    code       text        NOT NULL,
    created_by bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Кто зарегистрировался; при ручном удалении пользователя инвайт остаётся использованным.
    used_by    bigint      NULL REFERENCES users (id) ON DELETE SET NULL,
    used_at    timestamptz NULL,
    revoked_at timestamptz NULL,
    CONSTRAINT invites_code_key UNIQUE (code),
    CONSTRAINT invites_used_by_key UNIQUE (used_by),
    CONSTRAINT invites_code_check CHECK (code ~ '^[A-Za-z0-9_-]{16,64}$'),
    -- used_by без used_at не бывает (обратное возможно после SET NULL).
    CONSTRAINT invites_used_check CHECK (used_by IS NULL OR used_at IS NOT NULL),
    -- Использованный инвайт не отзывается.
    CONSTRAINT invites_used_or_revoked_check CHECK (used_at IS NULL OR revoked_at IS NULL)
);
-- Список своих инвайтов и подсчёт активных (лимит 20).
CREATE INDEX invites_created_by_idx ON invites (created_by, id DESC);

CREATE TABLE chats (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    type            text        NOT NULL,
    title           text        NULL,
    -- Владелец группы; у личного чата — кто его создал (виден ему до первого сообщения).
    owner_id        bigint      NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    -- Упорядоченная пара личного чата: один чат на пару.
    direct_user_lo  bigint      NULL REFERENCES users (id) ON DELETE CASCADE,
    direct_user_hi  bigint      NULL REFERENCES users (id) ON DELETE CASCADE,
    -- Внешний ключ на messages добавляется ниже, после создания таблицы.
    last_message_id bigint      NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT chats_type_check CHECK (type IN ('direct', 'group')),
    CONSTRAINT chats_title_check CHECK (
        (type = 'group' AND title IS NOT NULL AND char_length(title) BETWEEN 1 AND 64)
        OR (type = 'direct' AND title IS NULL)
    ),
    CONSTRAINT chats_direct_pair_check CHECK (
        (type = 'direct' AND direct_user_lo IS NOT NULL AND direct_user_hi IS NOT NULL
            AND direct_user_lo < direct_user_hi AND owner_id IN (direct_user_lo, direct_user_hi))
        OR (type = 'group' AND direct_user_lo IS NULL AND direct_user_hi IS NULL)
    ),
    CONSTRAINT chats_direct_pair_key UNIQUE (direct_user_lo, direct_user_hi)
);
-- Сортировка списка чатов по последнему сообщению (пустые — сверху).
CREATE INDEX chats_last_message_id_idx ON chats (last_message_id DESC NULLS FIRST);

CREATE TABLE chat_members (
    chat_id              bigint      NOT NULL REFERENCES chats (id) ON DELETE CASCADE,
    user_id              bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    joined_at            timestamptz NOT NULL DEFAULT now(),
    -- Указатель прочтения: id последнего прочитанного сообщения, 0 — ничего.
    last_read_message_id bigint      NOT NULL DEFAULT 0,
    PRIMARY KEY (chat_id, user_id),
    CONSTRAINT chat_members_last_read_check CHECK (last_read_message_id >= 0)
);
-- Чаты пользователя.
CREATE INDEX chat_members_user_id_idx ON chat_members (user_id);

CREATE TABLE messages (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    chat_id        bigint      NOT NULL REFERENCES chats (id) ON DELETE CASCADE,
    -- Автор; у системного сообщения — действующее лицо. Удаление автора сломало бы переписку.
    author_id      bigint      NOT NULL REFERENCES users (id) ON DELETE RESTRICT,
    kind           text        NOT NULL,
    text           text        NULL,
    -- Тот же чат и текстовое сообщение — проверяет приложение.
    reply_to_id    bigint      NULL REFERENCES messages (id) ON DELETE SET NULL,
    system_event   text        NULL,
    system_payload jsonb       NULL,
    -- Идентификатор, присвоенный клиентом, для идемпотентной отправки.
    client_id      uuid        NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT messages_kind_check CHECK (kind IN ('text', 'system')),
    CONSTRAINT messages_text_kind_check CHECK (
        (kind = 'text'
            AND text IS NOT NULL AND char_length(text) BETWEEN 1 AND 4000
            AND system_event IS NULL AND system_payload IS NULL)
        OR (kind = 'system'
            AND text IS NULL AND reply_to_id IS NULL AND client_id IS NULL
            AND system_event IS NOT NULL)
    ),
    CONSTRAINT messages_system_event_check CHECK (
        system_event IS NULL OR system_event IN (
            'group_created', 'members_added', 'member_removed', 'member_left',
            'group_renamed', 'owner_changed', 'call_ended', 'call_missed'
        )
    ),
    CONSTRAINT messages_system_payload_check CHECK (
        system_payload IS NULL OR jsonb_typeof(system_payload) = 'object'
    ),
    -- NULL client_id не конфликтуют между собой.
    CONSTRAINT messages_author_client_id_key UNIQUE (author_id, client_id)
);
-- История чата по id (подгрузка вверх/вниз, «вокруг»), непрочитанные.
CREATE INDEX messages_chat_id_id_idx ON messages (chat_id, id DESC);
-- ON DELETE SET NULL у reply_to_id ищет ответы на удаляемое сообщение.
CREATE INDEX messages_reply_to_id_idx ON messages (reply_to_id) WHERE reply_to_id IS NOT NULL;

ALTER TABLE chats
    ADD CONSTRAINT chats_last_message_id_fkey
    FOREIGN KEY (last_message_id) REFERENCES messages (id) ON DELETE SET NULL;

CREATE TABLE reactions (
    message_id bigint      NOT NULL REFERENCES messages (id) ON DELETE CASCADE,
    user_id    bigint      NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    emoji      text        NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    -- Одна реакция пользователя на сообщение: новая заменяет прежнюю.
    PRIMARY KEY (message_id, user_id),
    -- 👍 ❤️ (с U+FE0F) 😂 😮 😢 🔥 — как в api/schemas/Emoji.yaml.
    CONSTRAINT reactions_emoji_check CHECK (emoji IN (
        U&'\+01F44D', U&'\2764\FE0F', U&'\+01F602', U&'\+01F62E', U&'\+01F622', U&'\+01F525'
    ))
);
-- ON DELETE CASCADE от users.
CREATE INDEX reactions_user_id_idx ON reactions (user_id);

-- +goose Down
DROP TABLE reactions;
ALTER TABLE chats DROP CONSTRAINT chats_last_message_id_fkey;
DROP TABLE messages;
DROP TABLE chat_members;
DROP TABLE chats;
DROP TABLE invites;
DROP TABLE sessions;
DROP TABLE users;
