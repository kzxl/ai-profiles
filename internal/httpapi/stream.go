package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"aip/internal/task"
)

type sse struct {
	w http.ResponseWriter
	f http.Flusher
}

func newSSE(w http.ResponseWriter) (*sse, bool) {
	f, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return nil, false
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	f.Flush()
	return &sse{w, f}, true
}

func (s *sse) send(event string, v any) error {
	data, _ := json.Marshal(v)
	if _, err := fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", event, data); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

func (s *sse) ping() error {
	if _, err := fmt.Fprint(s.w, ": ping\n\n"); err != nil {
		return err
	}
	s.f.Flush()
	return nil
}

// changes pushes which data sets changed so the UI refetches only those.
func (s *Server) changes(w http.ResponseWriter, r *http.Request) {
	out, ok := newSSE(w)
	if !ok {
		return
	}
	sig := func() map[string]string {
		return map[string]string{
			"tasks":    task.Signature(),
			"profiles": s.svc.ProfilesSignature(),
			"clients":  s.svc.ClientsSignature(),
			"logins":   strconv.Itoa(s.svc.LoginsVersion()),
		}
	}
	last := sig()
	if out.send("hello", map[string]any{"keys": []string{"tasks", "profiles", "clients", "logins"}}) != nil {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	quiet := 0
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
		cur := sig()
		changed := map[string]bool{}
		for k, v := range cur {
			if last[k] != v {
				changed[k] = true
			}
		}
		last = cur
		var err error
		if len(changed) > 0 {
			quiet = 0
			err = out.send("change", changed)
		} else if quiet++; quiet >= 15 {
			quiet = 0
			err = out.ping()
		}
		if err != nil {
			return
		}
	}
}

// taskStream sends new event lines (from byte offset) and status updates until the task ends.
func (s *Server) taskStream(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	t, err := s.svc.Task(id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	out, ok := newSSE(w)
	if !ok {
		return
	}
	if out.send("task", t) != nil {
		return
	}
	lastStatus := t.Status
	quiet := 0
	for {
		lines, next, err := s.svc.ReadTaskEvents(id, offset)
		if err != nil {
			_ = out.send("error", map[string]string{"error": err.Error()})
			return
		}
		if len(lines) > 0 {
			offset = next
			quiet = 0
			if out.send("events", map[string]any{"lines": lines, "offset": offset}) != nil {
				return
			}
		}
		if t, err = s.svc.Task(id); err != nil {
			return
		}
		if t.Status != lastStatus || t.Status.Done() {
			lastStatus = t.Status
			if out.send("task", t) != nil {
				return
			}
		}
		if t.Status.Done() {
			if lines, next, _ := s.svc.ReadTaskEvents(id, offset); len(lines) > 0 {
				_ = out.send("events", map[string]any{"lines": lines, "offset": next})
			}
			_ = out.send("end", map[string]string{"status": string(t.Status)})
			return
		}
		if quiet++; quiet >= 30 {
			quiet = 0
			if out.ping() != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}
