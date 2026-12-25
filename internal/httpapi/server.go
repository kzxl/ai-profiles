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
	"sync"
	"time"

	"aip/internal/app"
	"aip/internal/platform"
	"aip/internal/templates"
)

//go:embed web
var webFS embed.FS

func tokenPath() string { return filepath.Join(platform.Root(), "token") }

// Token returns the API token, creating it on first use.
func Token() (string, error) {
	if data, err := os.ReadFile(tokenPath()); err == nil && len(strings.TrimSpace(string(data))) >= 32 {
		return strings.TrimSpace(string(data)), nil
	}
	return newToken()
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	if err := os.MkdirAll(platform.Root(), 0o700); err != nil {
		return "", err
	}
	return tok, os.WriteFile(tokenPath(), []byte(tok), 0o600)
}

type Server struct {
	svc  *app.Service
	port string
	stop context.CancelFunc

	mu    sync.RWMutex
	token string
}

// ListenAndServe runs until ctx ends or the UI stops the server. addr must be loopback.
func ListenAndServe(ctx context.Context, svc *app.Service, addr string, onReady func(url string)) error {
	host, _, err := net.SplitHostPort(addr)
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
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	s := &Server{svc: svc, token: tok, port: port, stop: stop}
	srv := &http.Server{Handler: s.routes(), ReadHeaderTimeout: 10 * time.Second,
		BaseContext: func(net.Listener) context.Context { return ctx }}

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	go svc.WatchCooldowns(ctx)
	go svc.Maintain(ctx)
	go svc.RunSchedules(ctx)
	base := "http://127.0.0.1:" + port + "/"
	_ = app.WriteServerState(app.ServerState{PID: os.Getpid(), Addr: ln.Addr().String(), URL: base, Started: time.Now()})
	defer app.ClearServerState()
	if onReady != nil {
		onReady(base + "#token=" + tok)
	}
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) currentToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.token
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
	stream := func(pattern string, h func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if !s.authorized(r) {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or invalid token"})
				return
			}
			h(w, r)
		})
	}

	api("GET /api/info", s.info)
	api("GET /api/stats", func(*http.Request) (any, error) { return s.svc.Stats() })
	api("GET /api/tools", func(r *http.Request) (any, error) {
		return s.svc.Tools(r.Context(), r.URL.Query().Get("latest") == "1")
	})
	api("POST /api/tools/{tool}/version", func(r *http.Request) (any, error) { return s.svc.RefreshToolVersion(r.PathValue("tool")) })
	api("POST /api/tools/{tool}/update", func(r *http.Request) (any, error) {
		out, info, err := s.svc.UpdateTool(r.Context(), r.PathValue("tool"))
		return map[string]any{"output": out, "versionInfo": info, "error": errString(err)}, nil
	})
	api("GET /api/stats/history", func(r *http.Request) (any, error) {
		days, _ := strconv.Atoi(r.URL.Query().Get("days"))
		if days == 0 {
			days = 30
		}
		return s.svc.StatsHistory(days)
	})
	api("POST /api/notify/test", func(*http.Request) (any, error) { return ok(s.svc.TestNotify()) })
	api("GET /api/models", func(r *http.Request) (any, error) { return s.svc.Models(r.URL.Query().Get("tool")) })
	api("GET /api/suggest", s.suggest)

	api("GET /api/profiles", func(r *http.Request) (any, error) { return s.svc.ProfileStatuses(r.URL.Query().Get("tool")) })
	api("POST /api/profiles", s.addProfile)
	api("GET /api/profiles/discover", s.discoverProfiles)
	api("POST /api/profiles/import", s.importProfile)
	api("GET /api/templates", func(*http.Request) (any, error) { return s.svc.Templates() })
	api("PUT /api/templates/{name}", func(r *http.Request) (any, error) {
		in, err := body[templates.Template](r)
		if err != nil {
			return nil, err
		}
		in.Name = r.PathValue("name")
		return s.svc.SaveTemplate(in)
	})
	api("DELETE /api/templates/{name}", func(r *http.Request) (any, error) { return ok(s.svc.DeleteTemplate(r.PathValue("name"))) })
	api("POST /api/templates/{name}/run", func(r *http.Request) (any, error) { return s.svc.RunTemplate(r.PathValue("name"), "http") })
	api("GET /api/backup", func(*http.Request) (any, error) { return s.svc.ExportBackup() })
	api("POST /api/backup/restore", s.restoreBackup)
	api("PATCH /api/profiles/{tool}/{name}", s.updateProfile)
	api("DELETE /api/profiles/{tool}/{name}", s.removeProfile)
	api("DELETE /api/profiles/{tool}/{name}/cooldown", func(r *http.Request) (any, error) {
		return ok(s.svc.ClearCooldown(r.PathValue("tool"), r.PathValue("name")))
	})
	api("POST /api/profiles/{tool}/{name}/login", s.login)
	api("POST /api/profiles/{tool}/{name}/terminal", s.terminal)
	api("POST /api/profiles/{tool}/{name}/probe", func(r *http.Request) (any, error) {
		return s.svc.Probe(r.PathValue("tool"), r.PathValue("name"), false)
	})

	api("GET /api/logins", func(*http.Request) (any, error) { return s.svc.Logins(), nil })
	api("GET /api/logins/{id}", func(r *http.Request) (any, error) { return s.svc.Login(r.PathValue("id")) })
	api("POST /api/logins/{id}/cancel", func(r *http.Request) (any, error) { return ok(s.svc.CancelLogin(r.PathValue("id"))) })

	api("GET /api/doctor", func(*http.Request) (any, error) { return s.svc.Doctor() })
	api("POST /api/doctor/fix", s.doctorFix)

	api("GET /api/tasks", s.listTasks)
	api("POST /api/tasks", s.startTask)
	api("POST /api/tasks/prune", s.pruneTasks)
	api("POST /api/compare", s.compareTasks)
	api("GET /api/tasks/{id}", s.getTask)
	api("POST /api/tasks/{id}/cancel", func(r *http.Request) (any, error) { return ok(s.svc.CancelTask(r.PathValue("id"))) })
	api("POST /api/tasks/{id}/rerun", func(r *http.Request) (any, error) { return s.svc.RerunTask(r.PathValue("id"), "http", false) })
	api("GET /api/tasks/{id}/patch", func(r *http.Request) (any, error) {
		p, err := s.svc.TaskPatch(r.PathValue("id"))
		return map[string]string{"patch": p}, err
	})
	api("POST /api/tasks/{id}/apply", func(r *http.Request) (any, error) { return s.svc.ApplyTaskChanges(r.PathValue("id")) })
	api("POST /api/tasks/{id}/discard", func(r *http.Request) (any, error) { return s.svc.DiscardTaskChanges(r.PathValue("id")) })
	api("POST /api/tasks/{id}/revert", func(r *http.Request) (any, error) { return s.svc.RevertTaskChanges(r.PathValue("id")) })
	stream("GET /api/tasks/{id}/stream", s.taskStream)
	stream("GET /api/stream", s.changes)

	api("GET /api/clients", func(*http.Request) (any, error) { return s.svc.Clients(), nil })
	api("GET /api/integrations", func(*http.Request) (any, error) { return s.svc.Integrations(), nil })
	api("POST /api/integrations/{id}/install", s.installIntegration)
	api("POST /api/mcp/test", func(*http.Request) (any, error) { return s.svc.TestMCP(), nil })

	api("GET /api/settings", func(*http.Request) (any, error) { return s.svc.Settings() })
	api("PUT /api/settings", s.saveSettings)
	api("GET /api/autostart", func(*http.Request) (any, error) { return s.autostart() })
	api("PUT /api/autostart", s.setAutostart)
	api("POST /api/token/regenerate", s.regenerateToken)
	api("POST /api/server/stop", s.stopServer)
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
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) authorized(r *http.Request) bool {
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.currentToken())) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func ok(err error) (any, error) { return map[string]bool{"ok": err == nil}, err }

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func body[T any](r *http.Request) (T, error) {
	var v T
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	if err := dec.Decode(&v); err != nil {
		return v, fmt.Errorf("invalid JSON body: %w", err)
	}
	return v, nil
}
