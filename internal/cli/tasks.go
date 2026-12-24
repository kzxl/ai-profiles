package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"aip/internal/task"
)

func init() {
	g := "Tasks (for agents/orchestrators)"
	Register(&Command{Name: "exec", Group: g, Args: "<tool> <name> [--cwd dir] [--sandbox s] [--model m] [--effort e] [--retries n] [--timeout sec] [--ignore-cooldown] [prompt...|-]",
		Summary: "run one headless task, print the result as JSON", Run: cmdExec})
	Register(&Command{Name: "tasks", Group: g, Args: "[--profile p] [--status s] [--limit n] [--json]", Summary: "recent tasks", Run: cmdTasks})
	Register(&Command{Name: "task", Group: g, Args: "<id> [--events n]", Summary: "task details as JSON", Run: cmdTask})
	Register(&Command{Name: "cancel", Group: g, Args: "<id>", Summary: "cancel a running task", Run: cmdCancel})
	Register(&Command{Name: "resume", Group: g, Args: "<id> [prompt...|-]", Summary: "continue a task's session with a new prompt", Run: cmdResume})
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

func cmdExec(env *Env, args []string) error {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	cwd := fs.String("cwd", ".", "")
	sandbox := fs.String("sandbox", "", "")
	model := fs.String("model", "", "")
	effort := fs.String("effort", "", "")
	retries := fs.Int("retries", 0, "")
	timeout := fs.Int("timeout", 0, "")
	ignore := fs.Bool("ignore-cooldown", false, "")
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
	return env.finishTask(env.Svc.StartTask(task.Request{Tool: pos[0], Profile: pos[1], Prompt: prompt, Cwd: *cwd,
		Sandbox: *sandbox, Model: *model, Effort: *effort, Retries: *retries, IgnoreCooldown: *ignore,
		TimeoutSec: *timeout, Source: "cli"}, true))
}

func cmdResume(env *Env, args []string) error {
	fs := flag.NewFlagSet("resume", flag.ContinueOnError)
	model := fs.String("model", "", "")
	effort := fs.String("effort", "", "")
	timeout := fs.Int("timeout", 0, "")
	ignore := fs.Bool("ignore-cooldown", false, "")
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
	return env.finishTask(env.Svc.StartTask(task.Request{ResumeTask: pos[0], Prompt: prompt, Model: *model, Effort: *effort,
		IgnoreCooldown: *ignore, TimeoutSec: *timeout, Source: "cli"}, true))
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
