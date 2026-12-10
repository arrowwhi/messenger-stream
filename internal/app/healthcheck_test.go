package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckHealth(t *testing.T) {
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer ok.Close()

	if err := checkHealth(context.Background(), ok.URL+"/healthz"); err != nil {
		t.Errorf("healthy server: %v", err)
	}

	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer unhealthy.Close()

	err := checkHealth(context.Background(), unhealthy.URL+"/healthz")
	if err == nil || !strings.Contains(err.Error(), "503") {
		t.Errorf("unhealthy server: err = %v, want status 503", err)
	}
}

func TestHealthcheck_NoServer(t *testing.T) {
	// Свободный порт: слушатель открывается и сразу закрывается.
	srv := httptest.NewServer(http.NotFoundHandler())
	port := srv.Listener.Addr().String()[strings.LastIndex(srv.Listener.Addr().String(), ":")+1:]
	srv.Close()

	t.Setenv("HTTP_PORT", port)
	if err := Healthcheck(context.Background()); err == nil {
		t.Error("Healthcheck without a running server: want error")
	}
}
