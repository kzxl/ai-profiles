package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"

	"aip/internal/httpapi"
	"aip/internal/mcpserver"
)

func init() {
	Register(&Command{Name: "serve", Group: "Servers", Args: "[--addr 127.0.0.1:7878] [--no-open]",
		Summary: "Web UI + HTTP API (loopback only, token protected)", Run: cmdServe})
	Register(&Command{Name: "mcp", Group: "Servers", Summary: "MCP server on stdio for agent orchestrators", Run: cmdMCP})
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt)
}

func cmdServe(env *Env, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:7878", "")
	noOpen := fs.Bool("no-open", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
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
