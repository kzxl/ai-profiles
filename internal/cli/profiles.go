package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"

	"aip/internal/app"
	"aip/internal/platform"
	"aip/internal/profile"
	"aip/internal/task"
)

func init() {
	Register(&Command{Name: "tools", Group: "Profiles", Args: "[--latest] [--refresh] [--json] | update <tool>", Summary: "supported CLIs and installed versions (--latest asks npm); update one", Run: cmdTools})
	Register(&Command{Name: "notify", Group: "Other", Args: "test", Summary: "send a test notification (configure in the Web UI settings)", Run: func(env *Env, args []string) error {
		if err := need(args, 1, "notify test"); err != nil || args[0] != "test" {
			return errors.New("usage: aip notify test")
		}
		if err := env.Svc.TestNotify(); err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, "Test notification sent.")
		return nil
	}})
	Register(&Command{Name: "list", Group: "Profiles", Args: "[tool] [--json]", Summary: "profiles with login, tags, load, cooldown and usage", Run: cmdList})
	Register(&Command{Name: "add", Group: "Profiles", Args: "<tool> <name> [--note s] [--tags a,b] [--model m] [--effort e] [--max-parallel n] [--device-auth] [--no-login]", Summary: "create a profile, then log in", Run: cmdAdd})
	Register(&Command{Name: "login", Group: "Profiles", Args: "<tool> <name> [--device-auth]", Summary: "run the CLI's login inside the profile", Run: cmdLogin})
	Register(&Command{Name: "run", Group: "Profiles", Args: "<tool> <name> [args...]", Summary: "run the CLI as the profile ('default' = its normal home)", Run: cmdRun})
	Register(&Command{Name: "set", Group: "Profiles", Args: "<tool> <name> [--note s] [--tags a,b] [--model m] [--effort e] [--max-parallel n] [--env NAME=value] [--unset-env NAME]", Summary: "update profile settings (also for 'default')", Run: cmdSet})
	Register(&Command{Name: "suggest", Group: "Profiles", Args: "[--tool t] [--tags a,b] [--json]", Summary: "profiles matching tags, available first", Run: cmdSuggest})
	Register(&Command{Name: "cooldown", Group: "Profiles", Args: "clear <tool> <name>", Summary: "forget a limit/login cooldown", Run: cmdCooldown})
	Register(&Command{Name: "remove", Group: "Profiles", Args: "<tool> <name> [--purge] [--force]", Summary: "unregister; --purge also deletes the folder", Run: cmdRemove})
	Register(&Command{Name: "doctor", Group: "Profiles", Args: "[--json] [--probe tool/name,...]", Summary: "check install, isolation and config; --probe sends a tiny real prompt", Run: cmdDoctor})
	Register(&Command{Name: "shim", Group: "Other", Args: "<tool> <name> [--bin dir] [--no-path]", Summary: "create <tool>-<name>.cmd launcher", Run: cmdShim})
	Register(&Command{Name: "wt", Group: "Other", Args: "[--tool t] [--path file]", Summary: "Windows Terminal tab per profile", Run: cmdWT})
	Register(&Command{Name: "version", Group: "Other", Summary: "print version", Run: func(env *Env, _ []string) error {
		fmt.Fprintln(env.Stdout, "aip", app.Version)
		return nil
	}})
}

func cmdTools(env *Env, args []string) error {
	if len(args) > 0 && args[0] == "update" {
		if err := need(args, 2, "tools update <tool>"); err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Updating %s...\n", args[1])
		out, info, err := env.Svc.UpdateTool(context.Background(), args[1])
		if out != "" {
			fmt.Fprintln(env.Stdout, out)
		}
		if err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "%s is now %s\n", args[1], dash(info.Version))
		return nil
	}
	fs := flag.NewFlagSet("tools", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "")
	latest := fs.Bool("latest", false, "")
	refresh := fs.Bool("refresh", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if *refresh {
		list, err := env.Svc.Tools(context.Background(), false)
		if err != nil {
			return err
		}
		for _, t := range list {
			if t.Installed {
				_, _ = env.Svc.RefreshToolVersion(t.Name)
			}
		}
	}
	tools, err := env.Svc.Tools(context.Background(), *latest)
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, tools)
		}
		return err
	}
	var rows [][]string
	for _, t := range tools {
		v := t.VersionInfo
		version := dash(v.Version)
		if !t.Installed {
			version = "not installed"
		}
		if v.Min != "" && t.Installed && !v.MeetsMin {
			version += " (needs >= " + v.Min + ")"
		}
		latestCol := dash(v.Latest)
		if v.UpdateAvailable {
			latestCol += " (update)"
		}
		home := t.HomeEnvVar
		if home == "" {
			var keys []string
			for k, v := range t.ExtraEnv {
				if strings.Contains(v, "{home}") {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			if len(keys) > 0 {
				home = keys[0]
				if len(keys) > 1 {
					home += fmt.Sprintf(" +%d", len(keys)-1)
				}
			}
		}
		row := []string{t.Name, version}
		if *latest {
			row = append(row, latestCol)
		}
		rows = append(rows, append(row, home, strconv.FormatBool(t.Exec != nil), dash(v.Path)))
	}
	header := "TOOL\tVERSION\t"
	if *latest {
		header += "LATEST\t"
	}
	table(env.Stdout, header+"HOME VAR\tHEADLESS\tPATH", rows)
	return nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func splitTags(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

func cmdSuggest(env *Env, args []string) error {
	fs := flag.NewFlagSet("suggest", flag.ContinueOnError)
	tool := fs.String("tool", "", "")
	tags := fs.String("tags", "", "")
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	list, err := env.Svc.SuggestProfiles(*tool, splitTags(*tags))
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, list)
		}
		return err
	}
	var rows [][]string
	for _, s := range list {
		state := "available"
		if !s.Available {
			state = s.Reason
		}
		rows = append(rows, []string{s.Tool + "/" + s.Profile, state, strconv.Itoa(s.FreeSlots), strings.Join(s.Tags, ","), dash(s.DefaultModel), s.Account})
	}
	table(env.Stdout, "PROFILE\tSTATE\tFREE\tTAGS\tMODEL\tACCOUNT", rows)
	return nil
}

func cmdCooldown(env *Env, args []string) error {
	if len(args) != 3 || args[0] != "clear" {
		return fmt.Errorf("usage: aip cooldown clear <tool> <name>")
	}
	if err := env.Svc.ClearCooldown(args[1], args[2]); err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Cleared the cooldown of %s/%s\n", args[1], args[2])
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
	views, err := env.Svc.ProfileStatuses(tool)
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, views)
		}
		return err
	}
	var rows [][]string
	for _, v := range views {
		state := "ready"
		if !v.Available {
			state = v.Unavailable
		}
		if v.RetryAfterSec > 0 {
			state += fmt.Sprintf(" (%ds)", v.RetryAfterSec)
		}
		usage := "-"
		if v.Usage != nil {
			var parts []string
			for _, w := range v.Usage.Windows {
				parts = append(parts, fmt.Sprintf("%s %.0f%%", w.Name, w.UsedPercent))
			}
			if v.Usage.Limited && v.Usage.Reason != "" {
				parts = append(parts, "limited: "+v.Usage.Reason)
			}
			if v.Usage.Credits != "" {
				parts = append(parts, "credits: "+v.Usage.Credits)
			}
			if len(parts) > 0 {
				usage = strings.Join(parts, ", ")
			}
		}
		rows = append(rows, []string{v.Tool, v.Name, state, v.Account.Account, v.Account.Plan,
			fmt.Sprintf("%d/%d", v.Running, v.MaxParallel), strings.Join(v.Tags, ","), dash(v.DefaultModel), usage})
	}
	table(env.Stdout, "TOOL\tNAME\tSTATE\tACCOUNT\tPLAN\tRUNNING\tTAGS\tMODEL\tUSAGE", rows)
	return nil
}

func cmdAdd(env *Env, args []string) error {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	note := fs.String("note", "", "")
	maxPar := fs.Int("max-parallel", 0, "")
	tags := fs.String("tags", "", "")
	model := fs.String("model", "", "")
	effort := fs.String("effort", "", "")
	device := fs.Bool("device-auth", false, "")
	noLogin := fs.Bool("no-login", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "add <tool> <name>"); err != nil {
		return err
	}
	p, err := env.Svc.AddProfile(pos[0], pos[1], profile.AddOptions{Note: *note, MaxParallel: *maxPar,
		Tags: splitTags(*tags), DefaultModel: *model, DefaultEffort: *effort})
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
	fs.Func("tags", "", func(s string) error { t := splitTags(s); opt.Tags = &t; return nil })
	fs.Func("model", "", func(s string) error { opt.DefaultModel = &s; return nil })
	fs.Func("effort", "", func(s string) error { opt.DefaultEffort = &s; return nil })
	setEnv, unsetEnv := map[string]string{}, []string{}
	fs.Func("env", "", func(s string) error {
		k, v, ok := strings.Cut(s, "=")
		if !ok {
			return fmt.Errorf("--env wants NAME=value")
		}
		setEnv[k] = v
		return nil
	})
	fs.Func("unset-env", "", func(s string) error { unsetEnv = append(unsetEnv, s); return nil })
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "set <tool> <name> [--note s] [--tags a,b] [--model m] [--effort e] [--max-parallel n] [--env NAME=value] [--unset-env NAME]"); err != nil {
		return err
	}
	if len(setEnv) > 0 || len(unsetEnv) > 0 {
		views, err := env.Svc.Profiles(pos[0])
		if err != nil {
			return err
		}
		next := map[string]string{}
		for _, v := range views {
			if v.Name == pos[1] {
				next = maps.Clone(v.Env)
			}
		}
		for _, k := range unsetEnv {
			delete(next, k)
		}
		maps.Copy(next, setEnv)
		opt.Env = &next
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
	probe := fs.String("probe", "", "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	if *probe != "" {
		return probeProfiles(env, *probe, *asJSON)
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

// probeProfiles checks the listed tool/name profiles one after another with a tiny real prompt.
func probeProfiles(env *Env, list string, asJSON bool) error {
	var results []task.Task
	var rows [][]string
	failed := false
	for _, key := range strings.Split(list, ",") {
		tool, name, ok := strings.Cut(strings.TrimSpace(key), "/")
		if !ok {
			return fmt.Errorf("--probe wants tool/name[,tool/name...], got %q", key)
		}
		if !asJSON {
			fmt.Fprintf(env.Stderr, "probing %s/%s...\n", tool, name)
		}
		tk, err := env.Svc.Probe(tool, name, true)
		if err != nil {
			tk = task.Task{Tool: tool, Profile: name, Status: task.Failed, Error: err.Error()}
		}
		results = append(results, tk)
		status, detail := "OK", strings.TrimSpace(tk.LastMessage)
		if tk.Status != task.Succeeded {
			status, detail = "FAIL", tk.Error
			if tk.ErrorKind != "" {
				detail = tk.ErrorKind + ": " + detail
			}
			failed = true
		}
		detail = strings.Join(strings.Fields(detail), " ")
		if r := []rune(detail); len(r) > 120 {
			detail = string(r[:117]) + "..."
		}
		rows = append(rows, []string{status, tool + "/" + name, tk.ID, detail})
	}
	if asJSON {
		return printJSON(env.Stdout, results)
	}
	table(env.Stdout, "STATUS\tPROFILE\tTASK\tDETAIL", rows)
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
