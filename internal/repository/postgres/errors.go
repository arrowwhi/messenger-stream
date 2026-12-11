package postgres

// mapError — заготовка общего перевода ошибок драйвера, не используется.
//
// Ошибки pgx в доменные переводятся по доменам: user_errors.go (аккаунты,
// сессии, инвайты) и chat_errors.go (переписка). Usecase от pgx не зависит;
// всё, что не распознано, уходит наверх обёрнутым и становится 500 на
// транспорте.
//
//nolint:unused // заготовка
func mapError(err error) error {
	return err
}
