package ui

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuard(t *testing.T) {
	s := &Server{token: "secret", host: "127.0.0.1:5000", out: t.TempDir(), jobs: map[string]*job{}, quit: make(chan struct{})}
	h := s.routes()
	do := func(method, target, host, token, origin string) int {
		r := httptest.NewRequest(method, target, strings.NewReader("{}"))
		r.Host = host
		if token != "" {
			r.Header.Set("X-Token", token)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	cases := []struct {
		name                          string
		method, target, host, tok, or string
		want                          int
	}{
		{"page with token in URL", "GET", "/?t=secret", "127.0.0.1:5000", "", "", 200},
		{"config", "GET", "/api/config", "localhost:5000", "secret", "", 200},
		{"no token", "GET", "/api/config", "127.0.0.1:5000", "", "", 403},
		{"wrong token", "GET", "/api/config", "127.0.0.1:5000", "nope", "", 403},
		{"rebinding host", "GET", "/api/config", "evil.example:5000", "secret", "", 403},
		{"foreign origin", "POST", "/api/scan", "127.0.0.1:5000", "secret", "http://evil.example", 403},
		{"scan of a missing folder", "POST", "/api/scan", "127.0.0.1:5000", "secret", "http://127.0.0.1:5000", 400},
	}
	for _, c := range cases {
		if got := do(c.method, c.target, c.host, c.tok, c.or); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}
