package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"aip/internal/app"
)

func TestGuardAndAuth(t *testing.T) {
	t.Setenv("AIP_HOME", t.TempDir())
	tok, err := Token()
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{svc: app.New(context.Background()), token: tok, port: "7878"}
	h := s.routes()

	do := func(host, auth, path string) int {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = host
		if auth != "" {
			r.Header.Set("Authorization", "Bearer "+auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	cases := []struct {
		host, auth, path string
		want             int
	}{
		{"evil.example:7878", tok, "/api/info", http.StatusForbidden},
		{"127.0.0.1:7878", "", "/api/info", http.StatusUnauthorized},
		{"127.0.0.1:7878", "wrong", "/api/info", http.StatusUnauthorized},
		{"127.0.0.1:7878", tok, "/api/info", http.StatusOK},
		{"localhost:7878", "", "/", http.StatusOK},
	}
	for _, c := range cases {
		if got := do(c.host, c.auth, c.path); got != c.want {
			t.Errorf("%s %s auth=%v: got %d, want %d", c.host, c.path, c.auth != "", got, c.want)
		}
	}
}

func TestRefusesNonLoopback(t *testing.T) {
	err := ListenAndServe(context.Background(), app.New(context.Background()), "0.0.0.0:0", nil)
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("expected loopback error, got %v", err)
	}
}
