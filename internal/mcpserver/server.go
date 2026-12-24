// Package mcpserver exposes app.Service to agent orchestrators over the Model
// Context Protocol (JSON-RPC 2.0, newline-delimited, on stdio). Tools are
// registered entries; profile management and logins are intentionally not
// exposed, only running tasks on profiles the user already set up.
package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"slices"
	"sort"
	"strings"
	"sync"
	"unicode"

	"aip/internal/app"
)

type Tool struct {
	Name        string
	Description string
	Schema      map[string]any
	Handler     func(ctx context.Context, svc *app.Service, args json.RawMessage) (any, error)
}

var tools = map[string]Tool{}

// Register adds an MCP tool. Call from init().
func Register(t Tool) { tools[t.Name] = t }

var supportedVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type Server struct {
	svc        *app.Service
	out        io.Writer
	mu         sync.Mutex
	log        *log.Logger
	client     string
	unregister func()
}

type clientKey struct{}

// ClientName returns the connected orchestrator's name inside a tool handler.
func ClientName(ctx context.Context) string {
	if s, ok := ctx.Value(clientKey{}).(*Server); ok {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.client
	}
	return ""
}

// Serve handles requests until in is closed or ctx ends.
func Serve(ctx context.Context, svc *app.Service, in io.Reader, out io.Writer, logw io.Writer) error {
	s := &Server{svc: svc, out: out, log: log.New(logw, "aip-mcp: ", log.LstdFlags)}
	ctx = context.WithValue(ctx, clientKey{}, s)
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.unregister != nil {
			s.unregister()
		}
	}()
	r := bufio.NewReaderSize(in, 1<<20)
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		line, err := r.ReadBytes('\n')
		line = bytes.TrimSpace(bytes.TrimPrefix(line, []byte("\xef\xbb\xbf")))
		if len(line) > 0 {
			var req request
			if jerr := json.Unmarshal(line, &req); jerr != nil {
				s.write(response{JSONRPC: "2.0", ID: json.RawMessage("null"), Error: &rpcError{-32700, "parse error"}})
			} else {
				wg.Add(1)
				go func() {
					defer wg.Done()
					s.handle(ctx, req)
				}()
			}
		}
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

func (s *Server) write(resp response) {
	data, _ := json.Marshal(resp)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.out.Write(append(data, '\n'))
}

func (s *Server) handle(ctx context.Context, req request) {
	isNotification := len(req.ID) == 0
	result, rerr := s.dispatch(ctx, req)
	if isNotification {
		return
	}
	resp := response{JSONRPC: "2.0", ID: req.ID}
	if rerr != nil {
		resp.Error = rerr
	} else {
		resp.Result = result
	}
	s.write(resp)
}

func (s *Server) dispatch(ctx context.Context, req request) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &p)
		version := supportedVersions[0]
		if slices.Contains(supportedVersions, p.ProtocolVersion) {
			version = p.ProtocolVersion
		}
		s.mu.Lock()
		s.client = sanitizeClient(p.ClientInfo.Name)
		if s.unregister == nil && p.ClientInfo.Name != app.SelfTestClient {
			s.unregister = s.svc.RegisterClient(app.Client{Name: s.client, Version: p.ClientInfo.Version, Protocol: version})
		}
		s.mu.Unlock()
		return map[string]any{
			"protocolVersion": version,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "aip", "version": app.Version},
			"instructions": "Runs headless coding-agent tasks (Codex, Claude Code, Grok, OpenCode, Gemini CLI) on the user's own isolated account profiles. " +
				"Pick the profile that fits the task explicitly (list_profiles shows tags, load, cooldown and usage; suggest_profile filters by tags). " +
				"When a profile reports a limit (cooldown / retryAfterSec), wait or ask the user; do not rotate accounts to get around usage limits.",
		}, nil
	case "notifications/initialized", "notifications/cancelled":
		return nil, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		names := make([]string, 0, len(tools))
		for n := range tools {
			names = append(names, n)
		}
		sort.Strings(names)
		list := []map[string]any{}
		for _, n := range names {
			t := tools[n]
			list = append(list, map[string]any{"name": t.Name, "description": t.Description, "inputSchema": t.Schema})
		}
		return map[string]any{"tools": list}, nil
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, &rpcError{-32602, "invalid params"}
		}
		t, ok := tools[p.Name]
		if !ok {
			return nil, &rpcError{-32602, fmt.Sprintf("unknown tool %q", p.Name)}
		}
		if len(p.Arguments) == 0 {
			p.Arguments = json.RawMessage("{}")
		}
		value, err := t.Handler(ctx, s.svc, p.Arguments)
		if err != nil {
			s.log.Printf("%s: %v", p.Name, err)
			return toolResult(map[string]any{"error": err.Error()}, true), nil
		}
		return toolResult(value, false), nil
	default:
		return nil, &rpcError{-32601, "method not found: " + req.Method}
	}
}

func sanitizeClient(name string) string {
	var b strings.Builder
	for _, r := range name {
		if b.Len() >= 40 {
			break
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_. ", r) {
			b.WriteRune(r)
		}
	}
	if s := strings.TrimSpace(b.String()); s != "" {
		return s
	}
	return "unknown"
}

func toolResult(v any, isError bool) map[string]any {
	data, _ := json.MarshalIndent(v, "", "  ")
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": string(data)}},
		"isError": isError,
	}
}
