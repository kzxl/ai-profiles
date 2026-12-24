package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"aip/internal/app"
	"aip/internal/profile"
	"aip/internal/task"
	"aip/internal/testutil"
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

func TestLiveServerStreamTokenAndStop(t *testing.T) {
	t.Setenv("AIP_HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	urlCh := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- ListenAndServe(ctx, app.New(ctx), "127.0.0.1:0", func(u string) { urlCh <- u })
	}()
	var base, tok string
	select {
	case u := <-urlCh:
		base, tok, _ = strings.Cut(u, "#token=")
	case err := <-done:
		t.Fatal(err)
	}
	if st, err := app.RunningServer(); err != nil || st.URL != base {
		t.Fatalf("server state = %+v, %v", st, err)
	}
	req := func(method, path, token string) *http.Response {
		r, _ := http.NewRequest(method, base+strings.TrimPrefix(path, "/"), nil)
		r.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	stream := req("GET", "/api/stream", tok)
	line, _ := bufio.NewReader(stream.Body).ReadString('\n')
	if stream.Header.Get("Content-Type") != "text/event-stream" || line != "event: hello\n" {
		t.Fatalf("stream: %s %q", stream.Header.Get("Content-Type"), line)
	}
	stream.Body.Close()

	resp := req("POST", "/api/token/regenerate", tok)
	var out struct{ Token string }
	json.NewDecoder(resp.Body).Decode(&out)
	resp.Body.Close()
	if len(out.Token) != 64 || out.Token == tok {
		t.Fatalf("new token = %q", out.Token)
	}
	if code := req("GET", "/api/info", tok).StatusCode; code != http.StatusUnauthorized {
		t.Fatalf("old token still works: %d", code)
	}
	if code := req("POST", "/api/server/stop", out.Token).StatusCode; code != http.StatusOK {
		t.Fatalf("stop: %d", code)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not stop")
	}
	if _, err := app.RunningServer(); err == nil {
		t.Fatal("serve.json not cleared")
	}
}

func TestTaskStreamSendsEventsAndEnd(t *testing.T) {
	testutil.Setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := app.New(ctx)
	if _, err := svc.AddProfile("fake", "work", profile.AddOptions{}); err != nil {
		t.Fatal(err)
	}
	tk, err := svc.StartTask(task.Request{Tool: "fake", Profile: "work", Prompt: "hi", Cwd: t.TempDir()}, true)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := Token()
	s := &Server{svc: svc, token: tok, port: "7878"}
	r := httptest.NewRequest("GET", "/api/tasks/"+tk.ID+"/stream", nil)
	r.Host = "127.0.0.1:7878"
	r.Header.Set("Authorization", "Bearer "+tok)
	w := httptest.NewRecorder()
	s.routes().ServeHTTP(w, r)
	out := w.Body.String()
	for _, want := range []string{"event: task\n", "event: events\n", `thread.started`, "event: end\n", `"status":"succeeded"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("stream missing %q:\n%s", want, out)
		}
	}
}

func TestRefusesNonLoopback(t *testing.T) {
	err := ListenAndServe(context.Background(), app.New(context.Background()), "0.0.0.0:0", nil)
	if err == nil || !strings.Contains(err.Error(), "loopback") {
		t.Fatalf("expected loopback error, got %v", err)
	}
}
