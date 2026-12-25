package cli

import (
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"aip/internal/templates"
)

func init() {
	Register(&Command{Name: "template", Group: "Tasks (for agents/orchestrators)", Args: "list [--json] | run <name> | remove <name>",
		Summary: "saved tasks (create and schedule them in the Web UI); schedules run while aip serve runs", Run: cmdTemplate})
}

func scheduleText(s *templates.Schedule) string {
	if s == nil {
		return "-"
	}
	txt := ""
	if s.EveryMin > 0 {
		txt = fmt.Sprintf("every %dm", s.EveryMin)
	} else {
		txt = "at " + s.At
		if len(s.Days) > 0 {
			txt += " " + strings.Join(s.Days, ",")
		}
	}
	if !s.Enabled {
		txt += " (off)"
	}
	return txt
}

func cmdTemplate(env *Env, args []string) error {
	if len(args) == 0 {
		args = []string{"list"}
	}
	switch args[0] {
	case "list":
		fs := flag.NewFlagSet("template list", flag.ContinueOnError)
		asJSON := fs.Bool("json", false, "")
		if _, err := parse(fs, args[1:]); err != nil {
			return err
		}
		list, err := env.Svc.Templates()
		if err != nil || *asJSON {
			if err == nil {
				err = printJSON(env.Stdout, list)
			}
			return err
		}
		var rows [][]string
		for _, t := range list {
			prof := "-"
			if t.Request.Tool != "" {
				prof = t.Request.Tool + "/" + t.Request.Profile
			}
			last := "-"
			if t.LastRun != nil {
				last = t.LastRun.Local().Format(time.DateTime)
				if t.LastError != "" {
					last += " (" + t.LastError + ")"
				} else if t.LastTask != "" {
					last += " " + t.LastTask
				}
			}
			rows = append(rows, []string{t.Name, prof, scheduleText(t.Schedule), last})
		}
		table(env.Stdout, "NAME\tPROFILE\tSCHEDULE\tLAST RUN", rows)
		return nil
	case "run":
		if err := need(args[1:], 1, "template run <name>"); err != nil {
			return err
		}
		tk, err := env.Svc.RunTemplate(args[1], "cli")
		if err != nil {
			return err
		}
		fmt.Fprintf(env.Stdout, "Started %s on %s/%s (aip task %s)\n", tk.ID, tk.Tool, tk.Profile, tk.ID)
		return nil
	case "remove":
		if err := need(args[1:], 1, "template remove <name>"); err != nil {
			return err
		}
		return env.Svc.DeleteTemplate(args[1])
	}
	return errors.New("usage: aip template list | run <name> | remove <name>")
}
