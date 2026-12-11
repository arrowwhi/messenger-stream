package postgres

import "context"

// Transactor выполняет функцию в транзакции. Удовлетворяет портам Transactor
// доменных пакетов (user, chat): каждый объявляет порт у своего потребителя.
//
// Транзакция едет в контексте: запросы репозиториев с этим ctx идут в неё.
// Вложенный вызов создаёт SAVEPOINT. fn может быть вызвана повторно при
// serialization failure и deadlock, поэтому внутри — только работа с базой,
// без побочных эффектов наружу (рассылка событий, счётчики в памяти).
type Transactor struct {
	pool *Pool
}

// NewTransactor создаёт Transactor поверх пула.
func NewTransactor(pool *Pool) *Transactor {
	return &Transactor{pool: pool}
}

// WithinTx выполняет fn в транзакции; ошибка fn откатывает её.
func (t *Transactor) WithinTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return t.pool.InTx(ctx, fn)
}
