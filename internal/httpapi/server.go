// Package httpapi serves the local Web UI and a JSON API over app.Service.
// It binds to loopback only, checks the Host header (DNS rebinding) and
// requires a bearer token for every /api call.
package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"aip/internal/app"
	"aip/internal/platform"
	"aip/internal/profile"
	"aip/internal/task"
)

//go:embed web
var webFS embed.FS

// Token returns the API token, creating it on first use.
func Token() (string, error) {
	path := filepath.Join(platform.Root(), "token")
	if data, err := os.ReadFile(path); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		return strings.TrimSpace(string(data)), nil
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	if err := os.MkdirAll(platform.Root(), 0o700); err != nil {
		return "", err
	}
	return tok, os.WriteFile(path, []byte(tok), 0o600)
}

type Server struct {
	svc   *app.Service
	token string
	port  string
}

// ListenAndServe runs until ctx ends. addr must be a loopback address.
func ListenAndServe(ctx context.Context, svc *app.Service, addr string, onReady func(url string)) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("refusing to listen on %s: only loopback addresses are allowed", host)
	}
	tok, err := Token()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	port = strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	s := &Server{svc: svc, token: tok, port: port}
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if onReady != nil {
		onReady(fmt.Sprintf("http://127.0.0.1:%s/#token=%s", port, tok))
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServerFS(static))

	api := func(pattern string, h func(r *http.Request) (any, error)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !s.authorized(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid token"})
				return
			}
			v, err := h(r)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, v)
		})
	}

	api("GET /api/info", s.info)
	api("GET /api/tools", func(*http.Request) (any, error) { return s.svc.Tools() })
	api("GET /api/profiles", func(r *http.Request) (any, error) { return s.svc.Profiles(r.URL.Query().Get("tool")) })
	api("POST /api/profiles", s.addProfile)
	api("PATCH /api/profiles/{tool}/{name}", s.updateProfile)
	api("DELETE /api/profiles/{tool}/{name}", s.removeProfile)
	api("POST /api/profiles/{tool}/{name}/login", s.login)
	api("POST /api/profiles/{tool}/{name}/terminal", s.terminal)
	api("GET /api/doctor", func(*http.Request) (any, error) { return s.svc.Doctor() })
	api("GET /api/tasks", s.listTasks)
	api("POST /api/tasks", s.startTask)
	api("GET /api/tasks/{id}", s.getTask)
	api("POST /api/tasks/{id}/cancel", s.cancelTask)
	return s.guard(mux)
}

// guard rejects requests whose Host is not this loopback server (DNS rebinding).
func (s *Server) guard(next http.Handler) http.Handler {
	allowed := map[string]bool{"127.0.0.1:" + s.port: true, "localhost:" + s.port: true, "[::1]:" + s.port: true}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "invalid host", http.StatusForbidden)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorized(r *http.Request) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func body[T any](r *http.Request) (T, error) {
	var v T
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("invalid JSON body: %w", err)
	}
	return v, nil
}

func (s *Server) info(*http.Request) (any, error) {
	exe, _ := os.Executable()
	return map[string]any{"version": app.Version, "dataRoot": s.svc.DataRoot(), "executable": exe, "port": s.port}, nil
}

func (s *Server) addProfile(r *http.Request) (any, error) {
	in, err := body[struct {
		Tool       string `json:"tool"`
		Name       string `json:"name"`
		Login      bool   `json:"login"`
		DeviceAuth bool   `json:"deviceAuth"`
		profile.AddOptions
	}](r)
	if err != nil {
		return nil, err
	}
	p, err := s.svc.AddProfile(in.Tool, in.Name, in.AddOptions)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"profile": p}
	if in.Login {
		if err := s.openLogin(in.Tool, in.Name, in.DeviceAuth); err != nil {
			out["loginError"] = err.Error()
		}
	}
	return out, nil
}

func (s *Server) updateProfile(r *http.Request) (any, error) {
	in, err := body[profile.UpdateOptions](r)
	if err != nil {
		return nil, err
	}
	return map[string]bool{"ok": true}, s.svc.UpdateProfile(r.PathValue("tool"), r.PathValue("name"), in)
}

func (s *Server) removeProfile(r *http.Request) (any, error) {
	purge := r.URL.Query().Get("purge") == "1"
	home, err := s.svc.RemoveProfile(r.PathValue("tool"), r.PathValue("name"), purge)
	return map[string]any{"home": home, "purged": purge}, err
}

func (s *Server) openLogin(tool, name string, device bool) error {
	args, err := s.svc.LoginArgs(tool, name, device)
	if err != nil {
		return s.svc.OpenWindow(tool, name)
	}
	return s.svc.OpenWindow(tool, name, args...)
}

func (s *Server) login(r *http.Request) (any, error) {
	in, _ := body[struct {
		DeviceAuth bool `json:"deviceAuth"`
	}](r)
	return map[string]bool{"ok": true}, s.openLogin(r.PathValue("tool"), r.PathValue("name"), in.DeviceAuth)
}

func (s *Server) terminal(r *http.Request) (any, error) {
	return map[string]bool{"ok": true}, s.svc.OpenWindow(r.PathValue("tool"), r.PathValue("name"))
}

func (s *Server) listTasks(r *http.Request) (any, error) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	return s.svc.Tasks(task.Filter{Tool: q.Get("tool"), Profile: q.Get("profile"), Status: task.Status(q.Get("status")), Limit: limit})
}

func (s *Server) startTask(r *http.Request) (any, error) {
	in, err := body[struct {
		task.Request
		Wait bool `json:"wait"`
	}](r)
	if err != nil {
		return nil, err
	}
	in.Request.Source = "http"
	return s.svc.StartTask(in.Request, in.Wait)
}

func (s *Server) getTask(r *http.Request) (any, error) {
	id := r.PathValue("id")
	t, err := s.svc.Task(id)
	if err != nil {
		return nil, err
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("events"))
	if n <= 0 {
		return t, nil
	}
	events, err := s.svc.TaskEvents(id, n)
	return map[string]any{"task": t, "events": events, "stderr": s.svc.TaskStderr(id)}, err
}

func (s *Server) cancelTask(r *http.Request) (any, error) {
	return map[string]bool{"ok": true}, s.svc.CancelTask(r.PathValue("id"))
}
