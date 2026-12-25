package cli

import (
	"flag"
	"fmt"
	"strings"

	"aip/internal/profile"
)

func init() {
	Register(&Command{Name: "scan", Group: "Profiles", Args: "[--path dir]... [--import] [--json]", Summary: "find existing CLI homes on this PC not registered yet; --import registers all", Run: cmdScan})
	Register(&Command{Name: "import", Group: "Profiles", Args: "<tool> <name> <home> [--note s] [--tags a,b]", Summary: "register an existing home as a profile (left unchanged)", Run: cmdImport})
}

func cmdScan(env *Env, args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	var paths []string
	fs.Func("path", "", func(s string) error { paths = append(paths, s); return nil })
	doImport := fs.Bool("import", false, "")
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	found, err := env.Svc.DiscoverProfiles(paths)
	if err != nil || (*asJSON && !*doImport) {
		if err == nil {
			if found == nil {
				found = []profile.Found{}
			}
			err = printJSON(env.Stdout, found)
		}
		return err
	}
	if len(found) == 0 {
		fmt.Fprintln(env.Stdout, "No unregistered CLI homes found. Use --path to search other folders.")
		return nil
	}
	var rows [][]string
	for _, f := range found {
		rows = append(rows, []string{f.Tool, f.Name, f.Home, dash(f.Account.Account), strings.Join(f.Sources, "; ")})
	}
	table(env.Stdout, "TOOL\tNAME\tHOME\tACCOUNT\tFOUND BY", rows)
	if !*doImport {
		fmt.Fprintln(env.Stdout, "\nRegister one with: aip import <tool> <name> <home>   (or all: aip scan --import)")
		return nil
	}
	fmt.Fprintln(env.Stdout)
	for _, f := range found {
		if err := importOne(env, f.Tool, f.Name, f.Home, profile.AddOptions{}); err != nil {
			fmt.Fprintf(env.Stdout, "%s/%s: %v\n", f.Tool, f.Name, err)
		}
	}
	return nil
}

func cmdImport(env *Env, args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	note := fs.String("note", "", "")
	tags := fs.String("tags", "", "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 3, "import <tool> <name> <home>"); err != nil {
		return err
	}
	return importOne(env, pos[0], pos[1], pos[2], profile.AddOptions{Note: *note, Tags: splitTags(*tags)})
}

func importOne(env *Env, tool, name, home string, opt profile.AddOptions) error {
	p, checks, err := env.Svc.ImportProfile(tool, name, home, opt)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Imported %s/%s from %s\n", p.Tool, p.Name, p.Home)
	for _, c := range checks {
		fmt.Fprintf(env.Stdout, "  %s %s: %s\n", c.Status, c.Check, c.Detail)
	}
	if len(checks) > 0 {
		fmt.Fprintln(env.Stdout, "  Nothing was changed; fix these from the Doctor page of the Web UI if needed.")
	}
	return nil
}
