package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"aip/internal/app"
)

func init() {
	Register(&Command{Name: "backup", Group: "Other", Args: "export [file] | restore <file> [--create] [--settings]",
		Summary: "aip metadata (profile tags/notes/defaults, settings) without credentials or homes", Run: cmdBackup})
}

func cmdBackup(env *Env, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: aip backup export [file] | aip backup restore <file> [--create] [--settings]")
	}
	switch args[0] {
	case "export":
		b, err := env.Svc.ExportBackup()
		if err != nil {
			return err
		}
		data, _ := json.MarshalIndent(b, "", "  ")
		if len(args) < 2 || args[1] == "-" {
			_, err = env.Stdout.Write(append(data, '\n'))
			return err
		}
		if err := os.WriteFile(args[1], data, 0o600); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Wrote %d profiles to %s\n", len(b.Profiles), args[1])
		if len(b.Redacted) > 0 {
			fmt.Fprintf(env.Stdout, "Left out (may contain secrets): %s\n", strings.Join(b.Redacted, ", "))
		}
		return nil
	case "restore":
		fs := flag.NewFlagSet("backup restore", flag.ContinueOnError)
		create := fs.Bool("create", false, "")
		withSettings := fs.Bool("settings", false, "")
		pos, err := parse(fs, args[1:])
		if err != nil {
			return err
		}
		if err := need(pos, 1, "backup restore <file>"); err != nil {
			return err
		}
		data, err := os.ReadFile(pos[0])
		if err != nil {
			return err
		}
		var b app.Backup
		if err := json.Unmarshal(data, &b); err != nil {
			return fmt.Errorf("%s: %w", pos[0], err)
		}
		res, err := env.Svc.RestoreBackup(b, app.RestoreOptions{Create: *create, Settings: *withSettings})
		if err != nil {
			return err
		}
		for label, list := range map[string][]string{"Updated": res.Updated, "Created (log in next)": res.Created, "Skipped (not on this PC; use --create or aip scan)": res.Skipped} {
			if len(list) > 0 {
				fmt.Fprintf(env.Stdout, "%s: %s\n", label, strings.Join(list, ", "))
			}
		}
		if res.Settings {
			fmt.Fprintln(env.Stdout, "Settings restored.")
		}
		for _, e := range res.Errors {
			fmt.Fprintln(env.Stdout, "Error:", e)
		}
		return nil
	}
	return fmt.Errorf("unknown backup action %q", args[0])
}
