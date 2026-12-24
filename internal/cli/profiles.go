package cli

import (
	"flag"
	"fmt"
	"strconv"

	"aip/internal/app"
	"aip/internal/platform"
	"aip/internal/profile"
)

func init() {
	Register(&Command{Name: "tools", Group: "Profiles", Args: "[--json]", Summary: "supported CLIs", Run: cmdTools})
	Register(&Command{Name: "list", Group: "Profiles", Args: "[tool] [--json]", Summary: "profiles with login state and account", Run: cmdList})
	Register(&Command{Name: "add", Group: "Profiles", Args: "<tool> <name> [--note s] [--max-parallel n] [--device-auth] [--no-login]", Summary: "create a profile, then log in", Run: cmdAdd})
	Register(&Command{Name: "login", Group: "Profiles", Args: "<tool> <name> [--device-auth]", Summary: "run the CLI's login inside the profile", Run: cmdLogin})
	Register(&Command{Name: "run", Group: "Profiles", Args: "<tool> <name> [args...]", Summary: "run the CLI as the profile ('default' = its normal home)", Run: cmdRun})
	Register(&Command{Name: "set", Group: "Profiles", Args: "<tool> <name> [--note s] [--max-parallel n]", Summary: "update profile settings", Run: cmdSet})
	Register(&Command{Name: "remove", Group: "Profiles", Args: "<tool> <name> [--purge] [--force]", Summary: "unregister; --purge also deletes the folder", Run: cmdRemove})
	Register(&Command{Name: "doctor", Group: "Profiles", Args: "[--json]", Summary: "check install, isolation and config", Run: cmdDoctor})
	Register(&Command{Name: "shim", Group: "Other", Args: "<tool> <name> [--bin dir] [--no-path]", Summary: "create <tool>-<name>.cmd launcher", Run: cmdShim})
	Register(&Command{Name: "wt", Group: "Other", Args: "[--tool t] [--path file]", Summary: "Windows Terminal tab per profile", Run: cmdWT})
	Register(&Command{Name: "version", Group: "Other", Summary: "print version", Run: func(env *Env, _ []string) error {
		fmt.Fprintln(env.Stdout, "aip", app.Version)
		return nil
	}})
}

func cmdTools(env *Env, args []string) error {
	fs := flag.NewFlagSet("tools", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	tools, err := env.Svc.Tools()
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, tools)
		}
		return err
	}
	var rows [][]string
	for _, t := range tools {
		rows = append(rows, []string{t.Name, t.Executable, t.HomeEnvVar, t.DefaultHome, strconv.FormatBool(t.Installed), strconv.FormatBool(t.Exec != nil)})
	}
	table(env.Stdout, "TOOL\tEXECUTABLE\tHOME VAR\tDEFAULT HOME\tINSTALLED\tHEADLESS", rows)
	return nil
}

func cmdList(env *Env, args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	tool := ""
	if len(pos) > 0 {
		tool = pos[0]
	}
	views, err := env.Svc.Profiles(tool)
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, views)
		}
		return err
	}
	var rows [][]string
	for _, v := range views {
		rows = append(rows, []string{v.Tool, v.Name, strconv.FormatBool(v.Account.LoggedIn), v.Account.Account,
			v.Account.Plan, strconv.Itoa(v.MaxParallel), v.Note, v.Home})
	}
	table(env.Stdout, "TOOL\tNAME\tLOGGED IN\tACCOUNT\tPLAN\tPARALLEL\tNOTE\tHOME", rows)
	return nil
}

func cmdAdd(env *Env, args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	note := fs.String("note", "", "")
	maxPar := fs.Int("max-parallel", 0, "")
	device := fs.Bool("device-auth", false, "")
	noLogin := fs.Bool("no-login", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "add <tool> <name>"); err != nil {
		return err
	}
	p, err := env.Svc.AddProfile(pos[0], pos[1], profile.AddOptions{Note: *note, MaxParallel: *maxPar})
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Created profile %s/%s at %s\n", p.Tool, p.Name, p.Home)
	if *noLogin {
		return nil
	}
	return login(env, pos[0], pos[1], *device)
}

func login(env *Env, tool, name string, device bool) error {
	loginArgs, err := env.Svc.LoginArgs(tool, name, device)
	if err != nil {
		fmt.Fprintln(env.Stdout, err.Error()+": aip run", tool, name)
		return nil
	}
	code, err := env.Svc.RunInteractive(tool, name, loginArgs)
	if err == nil && code != 0 {
		err = ExitError{code}
	}
	return err
}

func cmdLogin(env *Env, args []string) error {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	device := fs.Bool("device-auth", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "login <tool> <name>"); err != nil {
		return err
	}
	return login(env, pos[0], pos[1], *device)
}

func cmdRun(env *Env, args []string) error {
	if err := need(args, 2, "run <tool> <name> [args...]"); err != nil {
		return err
	}
	code, err := env.Svc.RunInteractive(args[0], args[1], args[2:])
	if err == nil && code != 0 {
		err = ExitError{code}
	}
	return err
}

func cmdSet(env *Env, args []string) error {
	fs := flag.NewFlagSet("set", flag.ContinueOnError)
	var opt profile.UpdateOptions
	fs.Func("note", "", func(s string) error { opt.Note = &s; return nil })
	fs.Func("max-parallel", "", func(s string) error {
		n, err := strconv.Atoi(s)
		opt.MaxParallel = &n
		return err
	})
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "set <tool> <name> [--note s] [--max-parallel n]"); err != nil {
		return err
	}
	return env.Svc.UpdateProfile(pos[0], pos[1], opt)
}

func cmdRemove(env *Env, args []string) error {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	purge := fs.Bool("purge", false, "")
	force := fs.Bool("force", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "remove <tool> <name> [--purge] [--force]"); err != nil {
		return err
	}
	if *purge && !*force && !confirm(env, fmt.Sprintf("Delete %s/%s including its login, sessions and history?", pos[0], pos[1])) {
		return fmt.Errorf("aborted")
	}
	home, err := env.Svc.RemoveProfile(pos[0], pos[1], *purge)
	if err != nil {
		return err
	}
	if *purge {
		fmt.Fprintf(env.Stdout, "Removed %s/%s and deleted %s\n", pos[0], pos[1], home)
	} else {
		fmt.Fprintf(env.Stdout, "Unregistered %s/%s (folder kept: %s)\n", pos[0], pos[1], home)
	}
	return nil
}

func cmdDoctor(env *Env, args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	checks, err := env.Svc.Doctor()
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, checks)
		}
		return err
	}
	var rows [][]string
	failed := false
	for _, c := range checks {
		rows = append(rows, []string{c.Status, c.Check, c.Detail})
		failed = failed || c.Status == "FAIL"
	}
	table(env.Stdout, "STATUS\tCHECK\tDETAIL", rows)
	if failed {
		return ExitError{1}
	}
	return nil
}

func cmdShim(env *Env, args []string) error {
	fs := flag.NewFlagSet("shim", flag.ContinueOnError)
	bin := fs.String("bin", "", "")
	noPath := fs.Bool("no-path", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "shim <tool> <name>"); err != nil {
		return err
	}
	path, err := env.Svc.Shim(pos[0], pos[1], *bin)
	if err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, "Created", path)
	if *noPath {
		return nil
	}
	dir := *bin
	if dir == "" {
		dir = platform.BinRoot()
	}
	added, err := platform.AddToUserPath(dir)
	if err != nil {
		return fmt.Errorf("add %s to PATH: %w", dir, err)
	}
	if added {
		fmt.Fprintf(env.Stdout, "Added %s to the user PATH (new terminals pick it up)\n", dir)
	}
	return nil
}

func cmdWT(env *Env, args []string) error {
	fs := flag.NewFlagSet("wt", flag.ContinueOnError)
	tool := fs.String("tool", "", "")
	path := fs.String("path", "", "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	out, err := env.Svc.TerminalFragment(*path, *tool)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Wrote %s (restart Windows Terminal to load)\n", out)
	return nil
}
