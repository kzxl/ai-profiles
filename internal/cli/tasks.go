package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"aip/internal/task"
)

func init() {
	g := "Tasks (for agents/orchestrators)"
	Register(&Command{Name: "exec", Group: g, Args: "<tool> <name> [flags] [prompt...|-]",
		Summary: "run one headless task, print the result as JSON\n" +
			"      flags: --cwd dir --sandbox s --model m --effort e --worktree --instructions s|@file --mcp a,b\n" +
			"             --retries n --timeout sec --wait-cooldown | --ignore-cooldown\n" +
			"             --stream: print the CLI's events as JSON lines while it runs, then one {\"type\":\"aip.result\"} line", Run: cmdExec})
	Register(&Command{Name: "compare", Group: g, Args: "<tool/name,tool/name,...> [--cwd dir] [--worktree] [--timeout sec] [prompt...|-]",
		Summary: "run one prompt on each listed profile (2-6) and print the results side by side as JSON;\n" +
			"      read-only unless --worktree; a profile that cannot run is reported, never replaced", Run: cmdCompare})
	Register(&Command{Name: "changes", Group: g, Args: "<id> [--patch]", Summary: "files a task changed (and the diff)", Run: cmdChanges})
	Register(&Command{Name: "apply", Group: g, Args: "<id>", Summary: "apply a worktree task's changes to the repository, remove the worktree", Run: cmdApply})
	Register(&Command{Name: "discard", Group: g, Args: "<id>", Summary: "delete a worktree task's worktree and branch", Run: cmdDiscard})
	Register(&Command{Name: "revert", Group: g, Args: "<id>", Summary: "undo an in-place task's recorded changes", Run: cmdRevert})
	Register(&Command{Name: "stats", Group: g, Args: "[--days 30] [--json]", Summary: "tasks, tokens and cost per profile", Run: cmdStats})
	Register(&Command{Name: "tasks", Group: g, Args: "[--profile p] [--status s] [--limit n] [--json]", Summary: "recent tasks", Run: cmdTasks})
	Register(&Command{Name: "task", Group: g, Args: "<id> [--events n]", Summary: "task details as JSON", Run: cmdTask})
	Register(&Command{Name: "cancel", Group: g, Args: "<id>", Summary: "cancel a running task", Run: cmdCancel})
	Register(&Command{Name: "resume", Group: g, Args: "<id> [--stream] [prompt...|-]", Summary: "continue a task's session with a new prompt", Run: cmdResume})
	Register(&Command{Name: "rerun", Group: g, Args: "<id>", Summary: "run a task again with the same prompt and options", Run: cmdRerun})
	Register(&Command{Name: "prune", Group: g, Args: "[--days 30]", Summary: "delete finished tasks older than N days", Run: cmdPrune})
}

func readPrompt(env *Env, parts []string) (string, error) {
	prompt := strings.Join(parts, " ")
	if prompt == "" || prompt == "-" {
		data, err := io.ReadAll(env.Stdin)
		if err != nil {
			return "", err
		}
		prompt = string(data)
	}
	return prompt, nil
}

func (env *Env) finishTask(t task.Task, err error) error {
	if err != nil {
		return err
	}
	if err := printJSON(env.Stdout, t); err != nil {
		return err
	}
	if t.Status != task.Succeeded {
		return ExitError{1}
	}
	return nil
}

// runTask runs req and prints the task as JSON, or with stream the CLI's events
// as JSON lines followed by one {"type":"aip.result"} line.
func (env *Env) runTask(req task.Request, stream bool) error {
	if !stream {
		return env.finishTask(env.Svc.StartTask(req, true))
	}
	out := json.NewEncoder(env.Stdout)
	out.SetEscapeHTML(false)
	t, err := env.Svc.StartTask(req, false)
	if err != nil {
		res := map[string]any{"type": "aip.result", "status": "refused", "error": err.Error()}
		var cd *task.CooldownError
		if errors.As(err, &cd) {
			res["errorKind"], res["retryAfterSec"] = cd.Cooldown.Kind, cd.RetryAfterSec
			if cd.Cooldown.Until != nil {
				res["retryAt"] = cd.Cooldown.Until
			}
		}
		_ = out.Encode(res)
		return ExitError{1}
	}
	_ = out.Encode(map[string]any{"type": "aip.task", "task": t})
	var offset int64
	lastOutput := time.Now()
	for {
		lines, next, err := env.Svc.ReadTaskEvents(t.ID, offset)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Fprintln(env.Stdout, l)
		}
		if len(lines) > 0 {
			offset, lastOutput = next, time.Now()
		}
		cur, err := env.Svc.Task(t.ID)
		if err != nil {
			return err
		}
		if cur.Status.Done() {
			if lines, _, _ := env.Svc.ReadTaskEvents(t.ID, offset); len(lines) > 0 {
				for _, l := range lines {
					fmt.Fprintln(env.Stdout, l)
				}
			}
			_ = out.Encode(map[string]any{"type": "aip.result", "status": cur.Status, "task": cur})
			if cur.Status != task.Succeeded {
				return ExitError{1}
			}
			return nil
		}
		// Keeps callers with an idle watchdog from killing a quietly working CLI.
		if time.Since(lastOutput) >= streamHeartbeat {
			_ = out.Encode(map[string]any{"type": "aip.heartbeat", "status": cur.Status})
			lastOutput = time.Now()
		}
		time.Sleep(300 * time.Millisecond)
	}
}

const streamHeartbeat = 30 * time.Second

func cmdExec(env *Env, args []string) error {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	cwd := fs.String("cwd", ".", "")
	sandbox := fs.String("sandbox", "", "")
	model := fs.String("model", "", "")
	effort := fs.String("effort", "", "")
	retries := fs.Int("retries", 0, "")
	timeout := fs.Int("timeout", 0, "")
	ignore := fs.Bool("ignore-cooldown", false, "")
	waitCD := fs.Bool("wait-cooldown", false, "")
	worktree := fs.Bool("worktree", false, "")
	instr := fs.String("instructions", "", "")
	mcp := fs.String("mcp", "", "")
	stream := fs.Bool("stream", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 2, "exec <tool> <name> [prompt...|-]"); err != nil {
		return err
	}
	prompt, err := readPrompt(env, pos[2:])
	if err != nil {
		return err
	}
	instructions, err := readArgOrFile(*instr)
	if err != nil {
		return err
	}
	return env.runTask(task.Request{Tool: pos[0], Profile: pos[1], Prompt: prompt, Cwd: *cwd,
		Sandbox: *sandbox, Model: *model, Effort: *effort, Retries: *retries, IgnoreCooldown: *ignore, WaitCooldown: *waitCD,
		Worktree: *worktree, Instructions: instructions, MCPServers: splitTags(*mcp), TimeoutSec: *timeout, Source: "cli"}, *stream)
}

// cmdCompare runs one prompt on the listed profiles, waits, and prints every result.
func cmdCompare(env *Env, args []string) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	cwd := fs.String("cwd", ".", "")
	worktree := fs.Bool("worktree", false, "")
	timeout := fs.Int("timeout", 0, "")
	instr := fs.String("instructions", "", "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 1, "compare <tool/name,tool/name,...> [prompt...|-]"); err != nil {
		return err
	}
	prompt, err := readPrompt(env, pos[1:])
	if err != nil {
		return err
	}
	instructions, err := readArgOrFile(*instr)
	if err != nil {
		return err
	}
	sandbox := ""
	if *worktree {
		sandbox = "workspace-write"
	}
	res, err := env.Svc.Compare(task.Request{Prompt: prompt, Cwd: *cwd, Sandbox: sandbox, Worktree: *worktree,
		Instructions: instructions, TimeoutSec: *timeout, Source: "cli"}, splitTags(pos[0]))
	if err != nil {
		return err
	}
	// The runs live in this process, so wait for all of them.
	for i, r := range res.Runs {
		for r.Task != nil && !r.Task.Status.Done() {
			time.Sleep(time.Second)
			t, err := env.Svc.Task(r.Task.ID)
			if err != nil {
				return err
			}
			r.Task = &t
		}
		res.Runs[i] = r
	}
	return printJSON(env.Stdout, res)
}

// readArgOrFile returns s, or the contents of the file when s is "@path".
func readArgOrFile(s string) (string, error) {
	if path, ok := strings.CutPrefix(s, "@"); ok {
		data, err := os.ReadFile(path)
		return string(data), err
	}
	return s, nil
}

func cmdChanges(env *Env, args []string) error {
	fs := flag.NewFlagSet("changes", flag.ContinueOnError)
	withPatch := fs.Bool("patch", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 1, "changes <id> [--patch]"); err != nil {
		return err
	}
	t, err := env.Svc.Task(pos[0])
	if err != nil {
		return err
	}
	if *withPatch {
		p, err := env.Svc.TaskPatch(t.ID)
		if err == nil {
			_, err = io.WriteString(env.Stdout, p)
		}
		return err
	}
	if ws := t.Workspace; ws != nil {
		state := ws.State
		if state == "" {
			state = "pending"
		}
		fmt.Fprintf(env.Stdout, "%s · %s · %s", ws.Mode, ws.Repo, state)
		if ws.Branch != "" {
			fmt.Fprintf(env.Stdout, " · branch %s", ws.Branch)
		}
		fmt.Fprintln(env.Stdout)
	}
	if t.Changes == nil || len(t.Changes.Files) == 0 {
		fmt.Fprintln(env.Stdout, "no recorded changes")
		return nil
	}
	var rows [][]string
	for _, f := range t.Changes.Files {
		stat := fmt.Sprintf("+%d -%d", f.Added, f.Deleted)
		if f.Binary {
			stat = "binary"
		}
		rows = append(rows, []string{f.Status, stat, f.Path})
	}
	table(env.Stdout, "ST\tLINES\tPATH", rows)
	fmt.Fprintf(env.Stdout, "%d file(s), +%d -%d\n", len(t.Changes.Files), t.Changes.Added, t.Changes.Deleted)
	return nil
}

func cmdApply(env *Env, args []string) error {
	if err := need(args, 1, "apply <id>"); err != nil {
		return err
	}
	t, err := env.Svc.ApplyTaskChanges(args[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Applied the changes of %s to %s and removed its worktree.\n", t.ID, t.Workspace.Repo)
	return nil
}

func cmdDiscard(env *Env, args []string) error {
	if err := need(args, 1, "discard <id>"); err != nil {
		return err
	}
	t, err := env.Svc.DiscardTaskChanges(args[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Removed the worktree and branch of %s.\n", t.ID)
	return nil
}

func cmdRevert(env *Env, args []string) error {
	if err := need(args, 1, "revert <id>"); err != nil {
		return err
	}
	t, err := env.Svc.RevertTaskChanges(args[0])
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "Reverted the changes of %s in %s.\n", t.ID, t.Workspace.Repo)
	return nil
}

func cmdStats(env *Env, args []string) error {
	fs := flag.NewFlagSet("stats", flag.ContinueOnError)
	days := fs.Int("days", 30, "")
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	rows, err := env.Svc.StatsHistory(*days)
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, rows)
		}
		return err
	}
	type agg struct {
		tasks, ok, fail, limited int
		in, out                  int64
		cost                     float64
	}
	byProfile := map[string]*agg{}
	var keys []string
	for _, r := range rows {
		a := byProfile[r.Profile]
		if a == nil {
			a = &agg{}
			byProfile[r.Profile] = a
			keys = append(keys, r.Profile)
		}
		a.tasks += r.Tasks
		a.ok += r.Succeeded
		a.fail += r.Failed
		a.limited += r.Limited
		a.in += r.Input
		a.out += r.Output
		a.cost += r.CostUSD
	}
	slices.Sort(keys)
	var out [][]string
	for _, k := range keys {
		a := byProfile[k]
		out = append(out, []string{k, strconv.Itoa(a.tasks), strconv.Itoa(a.ok), strconv.Itoa(a.fail), strconv.Itoa(a.limited),
			strconv.FormatInt(a.in, 10), strconv.FormatInt(a.out, 10), fmt.Sprintf("%.4f", a.cost)})
	}
	table(env.Stdout, "PROFILE\tTASKS\tOK\tFAILED\tLIMITED\tTOKENS IN\tTOKENS OUT\tCOST USD", out)
	fmt.Fprintf(env.Stdout, "last %d day(s)\n", *days)
	return nil
}

func cmdResume(env *Env, args []string) error {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	model := fs.String("model", "", "")
	effort := fs.String("effort", "", "")
	timeout := fs.Int("timeout", 0, "")
	ignore := fs.Bool("ignore-cooldown", false, "")
	waitCD := fs.Bool("wait-cooldown", false, "")
	stream := fs.Bool("stream", false, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 1, "resume <id> [prompt...|-]"); err != nil {
		return err
	}
	prompt, err := readPrompt(env, pos[1:])
	if err != nil {
		return err
	}
	return env.runTask(task.Request{ResumeTask: pos[0], Prompt: prompt, Model: *model, Effort: *effort,
		IgnoreCooldown: *ignore, WaitCooldown: *waitCD, TimeoutSec: *timeout, Source: "cli"}, *stream)
}

func cmdRerun(env *Env, args []string) error {
	if err := need(args, 1, "rerun <id>"); err != nil {
		return err
	}
	return env.finishTask(env.Svc.RerunTask(args[0], "cli", true))
}

func cmdPrune(env *Env, args []string) error {
	fs := flag.NewFlagSet("prune", flag.ContinueOnError)
	days := fs.Int("days", 30, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	n, err := env.Svc.PruneTasks(*days)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.Stdout, "deleted %d finished task(s) older than %d day(s)\n", n, *days)
	return nil
}

func cmdTasks(env *Env, args []string) error {
	fs := flag.NewFlagSet("tasks", flag.ContinueOnError)
	var f task.Filter
	fs.StringVar(&f.Profile, "profile", "", "")
	fs.StringVar(&f.Tool, "tool", "", "")
	status := fs.String("status", "", "")
	fs.IntVar(&f.Limit, "limit", 20, "")
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	f.Status = task.Status(*status)
	tasks, err := env.Svc.Tasks(f)
	if err != nil || *asJSON {
		if err == nil {
			err = printJSON(env.Stdout, tasks)
		}
		return err
	}
	var rows [][]string
	for _, t := range tasks {
		rows = append(rows, []string{t.ID, t.Tool + "/" + t.Profile, string(t.Status), t.Source, t.Created.Format("01-02 15:04:05"), t.PromptPreview})
	}
	table(env.Stdout, "ID\tPROFILE\tSTATUS\tSOURCE\tCREATED\tPROMPT", rows)
	return nil
}

func cmdTask(env *Env, args []string) error {
	fs := flag.NewFlagSet("task", flag.ContinueOnError)
	n := fs.Int("events", 0, "")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if err := need(pos, 1, "task <id>"); err != nil {
		return err
	}
	t, err := env.Svc.Task(pos[0])
	if err != nil {
		return err
	}
	out := map[string]any{"task": t}
	if *n > 0 {
		events, err := env.Svc.TaskEvents(pos[0], *n)
		if err != nil {
			return err
		}
		out["events"] = events
	}
	return printJSON(env.Stdout, out)
}

func cmdCancel(env *Env, args []string) error {
	if err := need(args, 1, "cancel <id>"); err != nil {
		return err
	}
	if err := env.Svc.CancelTask(args[0]); err != nil {
		return err
	}
	fmt.Fprintln(env.Stdout, "Cancel requested for", args[0])
	return nil
}
