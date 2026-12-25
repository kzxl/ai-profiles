// Package cli is the command-line transport. Each command is a registered
// entry; adding one means appending to the registry, help is generated.
package cli

import (
	"bufio"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"text/tabwriter"

	"aip/internal/app"
	"aip/internal/integration"
)

type Env struct {
	Svc    *app.Service
	Stdout io.Writer
	Stderr io.Writer
	Stdin  io.Reader
}

type Command struct {
	Name    string
	Args    string // usage of positional args and flags
	Summary string
	Group   string
	// Raw commands receive args untouched (no flag parsing), e.g. run.
	Run func(env *Env, args []string) error
}

var registry = map[string]*Command{}

// Register adds a command. Call from init().
func Register(c *Command) { registry[c.Name] = c }

// ExitError carries a specific process exit code.
type ExitError struct{ Code int }

func (e ExitError) Error() string { return fmt.Sprintf("exit status %d", e.Code) }

// Main runs the CLI and returns the process exit code.
func Main(env *Env, args []string) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage(env.Stdout)
		return 0
	}
	cmd, ok := registry[args[0]]
	if !ok {
		fmt.Fprintf(env.Stderr, "unknown command %q\n\n", args[0])
		usage(env.Stderr)
		return 2
	}
	if exe, err := os.Executable(); err == nil && cmd.Name != "mcp" && !integration.IsRuntime(exe) {
		integration.RefreshRuntime(exe)
	}
	if err := cmd.Run(env, args[1:]); err != nil {
		var exit ExitError
		if errors.As(err, &exit) {
			return exit.Code
		}
		fmt.Fprintln(env.Stderr, "error:", err)
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprintf(w, "aip %s - keep several of your own AI CLI accounts apart, one isolated home per profile\n", app.Version)
	groups := map[string][]*Command{}
	for _, c := range registry {
		groups[c.Group] = append(groups[c.Group], c)
	}
	order := []string{"Profiles", "Tasks (for agents/orchestrators)", "Servers", "Other"}
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	for _, g := range order {
		cmds := groups[g]
		sort.Slice(cmds, func(i, j int) bool { return cmds[i].Name < cmds[j].Name })
		fmt.Fprintf(tw, "\n%s:\n", g)
		for _, c := range cmds {
			fmt.Fprintf(tw, "  aip %s %s\t%s\n", c.Name, c.Args, c.Summary)
		}
	}
	tw.Flush()
	fmt.Fprintln(w, "\nNo automatic account switching on usage limits, by design. See README.md.")
}

// parse parses flags anywhere among the args and returns the positionals.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return pos, nil
		}
		if rest[0] == "--" {
			return append(pos, rest[1:]...), nil
		}
		pos = append(pos, rest[0])
		args = rest[1:]
	}
}

func need(pos []string, n int, usage string) error {
	if len(pos) < n {
		return errors.New("usage: aip " + usage)
	}
	return nil
}

func printJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func table(w io.Writer, header string, rows [][]string) {
	tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
	fmt.Fprintln(tw, header)
	for _, r := range rows {
		fmt.Fprintln(tw, strings.Join(r, "\t"))
	}
	tw.Flush()
}

func confirm(env *Env, prompt string) bool {
	fmt.Fprint(env.Stderr, prompt+" [y/N] ")
	line, _ := bufio.NewReader(env.Stdin).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "y")
}

func NewEnv(svc *app.Service) *Env {
	return &Env{Svc: svc, Stdout: os.Stdout, Stderr: os.Stderr, Stdin: os.Stdin}
}
