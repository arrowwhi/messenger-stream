package weborigin_test

import (
	"testing"

	"github.com/arrowwhi/messenger-stream/internal/pkg/weborigin"
)

func TestNormalize(t *testing.T) {
	tests := map[string]string{
		"https://example.com":            "https://example.com",
		"https://example.com:443":        "https://example.com",
		"HTTPS://Example.COM:443/path?q": "https://example.com",
		"http://example.com:80":          "http://example.com",
		"http://example.com:443":         "http://example.com:443",
		"https://example.com:8443/":      "https://example.com:8443",
		"http://localhost:8080":          "http://localhost:8080",
		"https://[::1]:443":              "https://[::1]",
		"https://[::1]:8443":             "https://[::1]:8443",
		"":                               "",
		"null":                           "",
		"ftp://example.com":              "",
		"/relative":                      "",
	}
	for in, want := range tests {
		got, ok := weborigin.Normalize(in)
		if got != want || ok != (want != "") {
			t.Errorf("Normalize(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
}
