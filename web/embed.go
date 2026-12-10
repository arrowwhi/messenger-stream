// Package web встраивает собранный фронтенд (web/dist) в бинарник, чтобы
// образ был одним артефактом без отдельного веб-сервера.
//
// В git лежит только пустой dist/.gitkeep: так Go собирается в свежем клоне
// и без сборки фронтенда. Тогда сервис отдаёт вместо страниц понятную
// заглушку «фронтенд не собран» (см. internal/transport/http/handler/spa.go).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var assets embed.FS

// Dist возвращает содержимое каталога dist.
func Dist() fs.FS {
	dist, err := fs.Sub(assets, "dist")
	if err != nil {
		// fs.Sub падает только на некорректном имени каталога — это ошибка в коде.
		panic(err)
	}
	return dist
}
