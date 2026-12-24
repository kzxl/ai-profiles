package app

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"aip/internal/platform"
)

// Client is an orchestrator connected to `aip mcp` (one stdio process each).
type Client struct {
	PID       int       `json:"pid"`
	Name      string    `json:"name"`
	Version   string    `json:"version,omitempty"`
	Protocol  string    `json:"protocol,omitempty"`
	Connected time.Time `json:"connected"`
}

func clientsDir() string { return filepath.Join(platform.Root(), "clients") }

// RegisterClient records this MCP process as connected; call the returned func on exit.
func (s *Service) RegisterClient(c Client) func() {
	c.PID, c.Connected = os.Getpid(), time.Now()
	if err := os.MkdirAll(clientsDir(), 0o700); err != nil {
		return func() {}
	}
	path := filepath.Join(clientsDir(), strconv.Itoa(c.PID)+".json")
	data, _ := json.Marshal(c)
	if os.WriteFile(path, data, 0o600) != nil {
		return func() {}
	}
	return func() { _ = os.Remove(path) }
}

// Clients lists connected MCP clients and drops entries of dead processes.
func (s *Service) Clients() []Client {
	out := []Client{}
	entries, _ := os.ReadDir(clientsDir())
	for _, e := range entries {
		path := filepath.Join(clientsDir(), e.Name())
		data, err := os.ReadFile(path)
		var c Client
		if err != nil || json.Unmarshal(data, &c) != nil || !platform.ProcessAlive(c.PID) {
			_ = os.Remove(path)
			continue
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Connected.After(out[j].Connected) })
	return out
}

// ClientsSignature changes when clients connect or disconnect.
func (s *Service) ClientsSignature() string {
	entries, _ := os.ReadDir(clientsDir())
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	h := fnv.New64a()
	fmt.Fprint(h, strings.Join(names, ","))
	return strconv.FormatUint(h.Sum64(), 36)
}
