// Package logger — тонкая обёртка над логгером инфраструктуры
// (github.com/arrowwhi/infrastructure/observability/logger, zerolog).
//
// Логгер глобальный и берёт поля из контекста: свои поля (user_id, chat_id…)
// добавляются в контекст через With и попадают во все записи ниже по стеку —
// нижним слоям не нужно получать логгер отдельным параметром. request_id в
// access-лог пишет middleware HTTP-сервера инфраструктуры.
package logger

import (
	"context"

	"github.com/rs/zerolog"

	infra "github.com/arrowwhi/infrastructure/observability/logger"
)

// Config — то, что сервису нужно настроить в логгере.
type Config struct {
	Service string
	Version string
	Env     string
	Level   string
	// Pretty — читаемый цветной вывод для разработки; в проде — JSON.
	Pretty bool
}

type fieldsKey struct{}

type field struct {
	value any
	key   string
}

// Init настраивает глобальный логгер. Вызывается один раз на старте;
// повторные вызовы инфраструктура игнорирует.
func Init(cfg Config) {
	infra.Init(&infra.Config{
		Level:        cfg.Level,
		PrettyOutput: cfg.Pretty,
		// Маскирование скрывает e-mail, телефоны и пароли, если они всё же попадут в запись.
		Masking: true,
	}, cfg.Service, cfg.Version, cfg.Env)

	infra.SetContextExtractor(func(evt *zerolog.Event, ctx context.Context) *zerolog.Event {
		fields, _ := ctx.Value(fieldsKey{}).([]field)
		for _, f := range fields {
			evt = evt.Interface(f.key, f.value)
		}

		return evt
	})
}

// With возвращает контекст, записи из которого будут содержать поле key=value.
func With(ctx context.Context, key string, value any) context.Context {
	prev, _ := ctx.Value(fieldsKey{}).([]field)

	fields := make([]field, 0, len(prev)+1)
	fields = append(fields, prev...)
	fields = append(fields, field{key: key, value: value})

	return context.WithValue(ctx, fieldsKey{}, fields)
}

func Debug(ctx context.Context) *zerolog.Event { return infra.Debug(ctx) }
func Info(ctx context.Context) *zerolog.Event  { return infra.Info(ctx) }
func Warn(ctx context.Context) *zerolog.Event  { return infra.Warn(ctx) }
func Error(ctx context.Context) *zerolog.Event { return infra.Error(ctx) }
