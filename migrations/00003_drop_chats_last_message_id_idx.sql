-- Убирает индекс chats_last_message_id_idx (00002_schema.sql).
--
-- Ни один запрос его не использует: список чатов строится от участия
-- пользователя (chat_members_user_id_idx) и сортирует десятки его чатов в
-- памяти, а не обходит все чаты по last_message_id. Зато каждое сообщение
-- обновляет chats.last_message_id, и пока по этой колонке есть индекс, такое
-- обновление не может быть HOT: на каждую вставку сообщения — новая версия
-- строки чата и запись во все индексы таблицы.

-- +goose Up
DROP INDEX chats_last_message_id_idx;

-- +goose Down
CREATE INDEX chats_last_message_id_idx ON chats (last_message_id DESC NULLS FIRST);
