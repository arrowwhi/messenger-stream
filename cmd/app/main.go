// Команда app — единственный бинарник сервиса.
//
//	app [-env .env] [serve]   запустить сервис (по умолчанию)
//	app healthcheck           проверить /healthz запущенного сервиса (код выхода 0/1)
//	app version               показать версию
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/arrowwhi/messenger-stream/internal/app"
)

func main() {
	envFile := flag.String("env", ".env", "path to the env file (ignored if missing)")
	flag.Parse()

	ctx := context.Background()

	var err error
	switch cmd := flag.Arg(0); cmd {
	case "", "serve":
		err = app.Run(ctx, *envFile)
	case "healthcheck":
		err = app.Healthcheck(ctx)
	case "version":
		fmt.Println(app.Version())
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q; usage: app [-env FILE] [serve|healthcheck|version]\n", cmd)
		os.Exit(2)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}
