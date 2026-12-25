package app

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"aip/internal/integration"
	"aip/internal/platform"
)

// SelfTestClient is the MCP clientInfo name used by TestMCP; it is not registered as a client.
const SelfTestClient = "aip-selftest"

func (s *Service) Integrations() []integration.Status {
	return integration.List(integration.RuntimePath())
}

// InstallIntegration registers the runtime copy of aip (see integration.RuntimePath).
func (s *Service) InstallIntegration(id string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = integration.SyncRuntime(exe); err != nil {
		return "", fmt.Errorf("copy aip to %s: %w", integration.RuntimePath(), err)
	}
	return integration.Install(id, exe)
}

type MCPTest struct {
	OK         bool     `json:"ok"`
	Server     string   `json:"server,omitempty"`
	Protocol   string   `json:"protocol,omitempty"`
	Tools      []string `json:"tools,omitempty"`
	DurationMs int64    `json:"durationMs"`
	Error      string   `json:"error,omitempty"`
}

// TestMCP starts `aip mcp` like an orchestrator would and lists its tools.
func (s *Service) TestMCP() MCPTest {
	start := time.Now()
	res := s.testMCP()
	res.DurationMs = time.Since(start).Milliseconds()
	return res
}

func (s *Service) testMCP() (res MCPTest) {
	fail := func(err error) MCPTest { return MCPTest{Error: err.Error()} }
	exe, err := os.Executable()
	if err != nil {
		return fail(err)
	}
	if _, err := os.Stat(integration.RuntimePath()); err == nil {
		exe = integration.RuntimePath()
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "mcp")
	platform.HideWindow(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fail(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fail(err)
	}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	defer func() { _ = stdin.Close(); _ = cmd.Wait() }()

	send := func(v any) error {
		data, _ := json.Marshal(v)
		_, err := stdin.Write(append(data, '\n'))
		return err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	recv := func(into any) error {
		if !sc.Scan() {
			if ctx.Err() != nil {
				return errors.New("timed out waiting for the MCP server")
			}
			return errors.New("MCP server closed the connection")
		}
		return json.Unmarshal(sc.Bytes(), into)
	}

	if err := send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": SelfTestClient, "version": Version}}}); err != nil {
		return fail(err)
	}
	var init struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct{ Name, Version string }
		}
		Error *struct{ Message string }
	}
	if err := recv(&init); err != nil {
		return fail(err)
	}
	if init.Error != nil {
		return fail(errors.New(init.Error.Message))
	}
	_ = send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if err := send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"}); err != nil {
		return fail(err)
	}
	var list struct {
		Result struct {
			Tools []struct{ Name string }
		}
	}
	if err := recv(&list); err != nil {
		return fail(err)
	}
	res = MCPTest{OK: true, Protocol: init.Result.ProtocolVersion,
		Server: fmt.Sprintf("%s %s", init.Result.ServerInfo.Name, init.Result.ServerInfo.Version)}
	for _, t := range list.Result.Tools {
		res.Tools = append(res.Tools, t.Name)
	}
	return res
}
