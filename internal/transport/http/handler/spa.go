package handler

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// Cache-Control для файлов фронтенда. Vite кладёт в assets/ файлы с хешем
// содержимого в имени — их можно кэшировать навсегда. index.html и прочие
// файлы без хеша браузер обязан перепроверять, иначе после выкатки
// пользователь останется на старой версии.
const (
	cacheImmutable = "public, max-age=31536000, immutable"
	cacheNoCache   = "no-cache"
)

// notBuiltMessage показывается, если бинарник собран без фронтенда
// (в web/dist только .gitkeep) — например, при go run без make build.
const notBuiltMessage = "Фронтенд не собран. Соберите его командой make build " +
	"(или запустите Vite: make web) — API и /healthz при этом работают.\n"

// SPA отдаёт встроенный фронтенд: существующие файлы — как есть, остальные
// пути — index.html, чтобы клиентский роутер открывал любую страницу по
// прямой ссылке и после перезагрузки. Несуществующие пути, похожие на файлы
// (looksLikeFile), — 404.
//
// Служебные адреса (/api/*, /ws, /healthz, /ready) SPA не перехватывает:
// если до неё дошёл такой запрос, значит обработчика нет, и ответ — 404.
type SPA struct {
	files fs.FS
	index []byte // nil — фронтенд не собран
}

// NewSPA создаёт обработчик поверх содержимого web/dist.
func NewSPA(files fs.FS) *SPA {
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		index = nil
	}
	return &SPA{files: files, index: index}
}

// Built сообщает, есть ли во встроенных файлах собранный фронтенд.
func (s *SPA) Built() bool { return s.index != nil }

func (s *SPA) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
		return
	}

	urlPath := path.Clean("/" + r.URL.Path)

	switch {
	case isAPIPath(urlPath):
		APINotFound(w, r)
		return
	case isReservedPath(urlPath):
		http.NotFound(w, r)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")

	if s.index == nil {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(notBuiltMessage))
		return
	}

	name := strings.TrimPrefix(urlPath, "/")
	if name == "" || name == "index.html" {
		s.serveIndex(w, r)
		return
	}

	if info, err := fs.Stat(s.files, name); err == nil && !info.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", cacheImmutable)
		} else {
			w.Header().Set("Cache-Control", cacheNoCache)
		}
		// name очищен path.Clean, а fs.FS (embed) не выпускает за пределы dist.
		http.ServeFileFS(w, r, s.files, name) //nolint:gosec // см. комментарий выше
		return
	}

	// Несуществующий ассет — 404, а не index.html: иначе браузер получит HTML
	// вместо скрипта старой сборки и упадёт с непонятной ошибкой.
	if strings.HasPrefix(name, "assets/") || looksLikeFile(name) {
		http.NotFound(w, r)
		return
	}

	s.serveIndex(w, r)
}

func (s *SPA) serveIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", cacheNoCache)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(s.index))
}

// looksLikeFile — путь похож на запрос файла, а не страницы: в последнем
// сегменте есть точка (/.env, /dump.sql, /wp-login.php), какой-то сегмент
// начинается с точки (/.git/config) или путь начинается с /wp- (сканеры
// WordPress). Маршруты фронтенда (/chats/123,
// /register/<код>, /g/<токен>, /settings) точек не содержат, поэтому такой
// несуществующий путь получает 404, а не index.html: сканер не принимает
// ответ 200 за найденный файл.
func looksLikeFile(name string) bool {
	return strings.HasPrefix(name, "wp-") || strings.HasPrefix(name, ".") ||
		strings.Contains(name, "/.") || strings.Contains(path.Base(name), ".")
}

// isAPIPath — адреса REST API. Неизвестные из них получают JSON-ошибку.
func isAPIPath(p string) bool {
	return p == "/api" || strings.HasPrefix(p, "/api/")
}

// reservedPaths — служебные адреса вне /api, которые не должны превращаться
// в страницу фронтенда.
var reservedPaths = []string{"/ws", "/healthz", "/ready"}

func isReservedPath(p string) bool {
	for _, reserved := range reservedPaths {
		if p == reserved || strings.HasPrefix(p, reserved+"/") {
			return true
		}
	}
	return false
}
