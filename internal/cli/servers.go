package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"aip/internal/app"
	"aip/internal/httpapi"
	"aip/internal/mcpserver"
	"aip/internal/platform"
	"aip/internal/settings"
)

func init() {
	g := "Servers"
	Register(&Command{Name: "serve", Group: g, Args: "[--addr host:port] [--no-open] [--background|--stop|--status]",
		Summary: "Web UI + HTTP API (loopback only, token protected)", Run: cmdServe})
	Register(&Command{Name: "mcp", Group: g, Summary: "MCP server on stdio for agent orchestrators", Run: cmdMCP})
	Register(&Command{Name: "autostart", Group: g, Args: "on|off|status", Summary: "start the background server at login (Windows)", Run: cmdAutostart})
	Register(&Command{Name: "connect", Group: g, Args: "[install <id>|test]", Summary: "register aip's MCP server with Cursor / Codex / Claude Code", Run: cmdConnect})
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func cmdServe(env *Env, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "", "")
	noOpen := fs.Bool("no-open", false, "")
	background := fs.Bool("background", false, "")
	stop := fs.Bool("stop", false, "")
	status := fs.Bool("status", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	switch {
	case *stop:
		return stopServer(env)
	case *status:
		st, err := app.RunningServer()
		if err != nil {
			fmt.Fprintln(env.Stdout, "not running")
			return ExitError{1}
		}
		fmt.Fprintf(env.Stdout, "running: %s (pid %d, since %s)\n", st.URL, st.PID, st.Started.Format(time.DateTime))
		return nil
	}
	if *addr == "" {
		st, err := settings.Load()
		if err != nil {
			return err
		}
		*addr = st.Addr()
	}
	if st, err := app.RunningServer(); err == nil {
		url, err := uiURL(st)
		if err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "aip is already running (pid %d): %s\n", st.PID, url)
		if !*noOpen && !*background {
			openBrowser(url)
		}
		return nil
	}
	if *background {
		return startBackground(env, *addr)
	}
	ctx, cancel := signalContext()
	defer cancel()
	return httpapi.ListenAndServe(ctx, env.Svc, *addr, func(url string) {
		fmt.Fprintf(env.Stdout, "aip UI: %s\nPress Ctrl+C to stop (running tasks started here are canceled).\n", url)
		if !*noOpen {
			openBrowser(url)
		}
	})
}

func uiURL(st app.ServerState) (string, error) {
	tok, err := httpapi.Token()
	if err != nil {
		return "", err
	}
	return st.URL + "#token=" + tok, nil
}

// startBackground re-launches `serve` detached, without a console window.
func startBackground(env *Env, addr string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(app.ServeLog()), 0o700); err != nil {
		return err
	}
	logf, err := os.OpenFile(app.ServeLog(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer logf.Close()
	cmd := exec.Command(self, "serve", "--no-open", "--addr", addr)
	cmd.Stdout, cmd.Stderr = logf, logf
	platform.Detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	for i := 0; i < 50; i++ {
		time.Sleep(100 * time.Millisecond)
		if st, err := app.RunningServer(); err == nil {
			url, err := uiURL(st)
			if err != nil {
				return err
			}
			fmt.Fprintf(env.Stdout, "aip running in background (pid %d): %s\nStop with: aip serve --stop\n", st.PID, url)
			return nil
		}
	}
	data, _ := os.ReadFile(app.ServeLog())
	return fmt.Errorf("background server did not start: %s", string(data))
}

func stopServer(env *Env) error {
	st, err := app.RunningServer()
	if err != nil {
		fmt.Fprintln(env.Stdout, "not running")
		return nil
	}
	tok, err := httpapi.Token()
	if err == nil {
		req, _ := http.NewRequest(http.MethodPost, st.URL+"api/server/stop", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		if resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req); err == nil {
			resp.Body.Close()
			for i := 0; i < 50 && platform.ProcessAlive(st.PID); i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}
	if platform.ProcessAlive(st.PID) {
		p, err := os.FindProcess(st.PID)
		if err != nil {
			return err
		}
		if err := p.Kill(); err != nil {
			return err
		}
	}
	fmt.Fprintf(env.Stdout, "stopped (pid %d)\n", st.PID)
	return nil
}

func openBrowser(url string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
	case "darwin":
		_ = exec.Command("open", url).Start()
	default:
		_ = exec.Command("xdg-open", url).Start()
	}
}

func cmdMCP(env *Env, _ []string) error {
	ctx, cancel := signalContext()
	defer cancel()
	return mcpserver.Serve(ctx, env.Svc, env.Stdin, env.Stdout, env.Stderr)
}

func cmdAutostart(env *Env, args []string) error {
	if err := need(args, 1, "autostart on|off|status"); err != nil {
		return err
	}
	switch args[0] {
	case "on", "off":
		if err := env.Svc.SetAutostart(args[0] == "on"); err != nil {
			return err
		}
	case "status":
	default:
		return errors.New("usage: aip autostart on|off|status")
	}
	on, err := env.Svc.Autostart()
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, map[bool]string{true: "autostart: on", false: "autostart: off"}[on])
	return nil
}

func cmdConnect(env *Env, args []string) error {
	if len(args) >= 1 && args[0] == "test" {
		res := env.Svc.TestMCP()
		if err := printJSON(env.Stdout, res); err != nil {
			return err
		}
		if !res.OK {
			return ExitError{1}
		}
		return nil
	}
	if len(args) >= 2 && args[0] == "install" {
		msg, err := env.Svc.InstallIntegration(args[1])
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, msg)
		return nil
	}
	if len(args) > 0 {
		return errors.New("usage: aip connect [install <id>|test]")
	}
	var rows [][]string
	outdated := false
	for _, st := range env.Svc.Integrations() {
		connected := yes(st.Installed)
		if st.Outdated {
			connected, outdated = "old path", true
		}
		rows = append(rows, []string{st.ID, st.Name, yes(st.Available), connected, st.Target})
	}
	table(env.Stdout, "ID\tTOOL\tDETECTED\tCONNECTED\tTARGET", rows)
	if outdated {
		fmt.Fprintln(env.Stdout, "\n'old path' starts aip from its install folder, which locks it against updates;")
		fmt.Fprintln(env.Stdout, "run `aip connect install <id>` to switch to the runtime copy, then restart that tool.")
	}
	return nil
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "-"
}
