-- Базовая миграция: проверяет, что цепочка goose работает на чистой базе.
-- Таблиц пока нет — схема (users, sessions, invites…) появится на этапе 1 PLAN.md
-- новыми миграциями; см. docs/ARCHITECTURE.md, раздел «Модель данных».

-- +goose Up
SELECT 1;

-- +goose Down
SELECT 1;
