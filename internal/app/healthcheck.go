package app

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/arrowwhi/messenger-stream/internal/config"
)

// healthcheckTimeout меньше таймаута HEALTHCHECK в Dockerfile, чтобы проверка
// завершалась сама, а не убивалась Docker'ом.
const healthcheckTimeout = 3 * time.Second

// Healthcheck опрашивает /healthz запущенного рядом сервиса. Нужен для
// HEALTHCHECK в образе distroless, где нет ни curl, ни wget.
// Порт берётся из HTTP_PORT; остальная конфигурация не нужна.
func Healthcheck(ctx context.Context) error {
	return checkHealth(ctx, "http://127.0.0.1:"+config.HTTPPortFromEnv()+"/healthz")
}

func checkHealth(ctx context.Context, url string) error {
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, http.NoBody)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s: unexpected status %d", url, resp.StatusCode)
	}

	return nil
}
