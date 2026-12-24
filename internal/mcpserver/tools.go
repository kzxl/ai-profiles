package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"aip/internal/app"
	"aip/internal/task"
)

func obj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }
func num(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func decode[T any](raw json.RawMessage) (T, error) {
	var v T
	err := json.Unmarshal(raw, &v)
	return v, err
}

const defaultWaitSec = 600

func init() {
	Register(Tool{
		Name: "list_tools",
		Description: "List supported CLIs: installed version, whether headless tasks work, sandboxes, reasoning efforts and model suggestions. " +
			"Model lists are hints; any model the CLI accepts may be passed to run_task.",
		Schema: obj(map[string]any{"tool": str("Only this tool")}),
		Handler: func(ctx context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct{ Tool string }](raw)
			if err != nil {
				return nil, err
			}
			tools, err := svc.Tools(ctx, false)
			if err != nil {
				return nil, err
			}
			out := []map[string]any{}
			for _, t := range tools {
				if a.Tool != "" && t.Name != a.Tool {
					continue
				}
				item := map[string]any{"tool": t.Name, "name": t.Label(), "installed": t.Installed,
					"version": t.VersionInfo.Version, "headless": t.Exec != nil}
				if t.VersionInfo.Min != "" {
					item["minVersion"], item["meetsMinVersion"] = t.VersionInfo.Min, t.VersionInfo.MeetsMin
				}
				if t.Exec != nil {
					item["sandboxes"], item["resume"] = t.Exec.Sandboxes, t.Exec.Resume != nil
					item["systemInstructions"] = len(t.Exec.InstructionsArgs) > 0
					item["mcpServers"] = len(t.Exec.MCPConfigArgs) > 0
					if m, err := svc.Models(t.Name); err == nil {
						item["models"], item["efforts"] = m.Models, m.Efforts
					}
				}
				out = append(out, item)
			}
			presets := []string{}
			if st, err := svc.Settings(); err == nil {
				for name := range st.MCPPresets {
					presets = append(presets, name)
				}
			}
			slices.Sort(presets)
			return map[string]any{"tools": out, "mcpPresets": presets}, nil
		},
	})

	Register(Tool{
		Name: "list_profiles",
		Description: "List the user's account profiles per tool: login state, account, tags, default model/effort, " +
			"load (running/queued/freeSlots), last error with its kind, cooldown (retryAfterSec) and plan usage when the CLI records it. " +
			"Use the profile name in run_task.",
		Schema: obj(map[string]any{"tool": str("Filter by tool, e.g. codex")}),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct{ Tool string }](raw)
			if err != nil {
				return nil, err
			}
			return svc.ProfileStatuses(a.Tool)
		},
	})

	Register(Tool{
		Name: "suggest_profile",
		Description: "Find profiles whose tags include all given tags (e.g. [\"frontend\"] or [\"review\",\"cheap\"]). " +
			"Available profiles come first, then those with free slots. Unavailable ones are listed with the reason " +
			"(not logged in, cooldown + retryAfterSec). Usage levels are not used for ranking; choose explicitly.",
		Schema: obj(map[string]any{
			"tags": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Required tags"},
			"tool": str("Only this tool"),
		}),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct {
				Tool string   `json:"tool"`
				Tags []string `json:"tags"`
			}](raw)
			if err != nil {
				return nil, err
			}
			return svc.SuggestProfiles(a.Tool, a.Tags)
		},
	})

	Register(Tool{
		Name: "run_task",
		Description: "Run a headless coding-agent task as the given profile in cwd (codex exec, claude -p, grok -p, opencode run, gemini). " +
			"Waits up to waitSec (default 600) and returns the task with lastMessage; if still running, poll get_task. " +
			"Tasks per profile are limited by its maxParallel; extra tasks queue. Model/effort default to the profile's defaults. " +
			"Set resumeTask to an earlier task id to continue its conversation (same profile; cwd/sandbox inherited). " +
			"Failed tasks carry errorKind (rate_limited, out_of_credits, auth, timeout, error) and retryAt. " +
			"A profile in cooldown is refused with retryAfterSec: wait (or set waitCooldown to queue on the same profile), " +
			"or pick another profile only if the user's routing allows it. " +
			"worktree=true runs in a private git worktree so parallel tasks on one repo don't collide; the result carries " +
			"changes (files, +/-); review with get_task_changes, then apply_task_changes or discard_task_changes. " +
			"workspace-write tasks in a git repo also record their changes.",
		Schema: obj(map[string]any{
			"worktree":     map[string]any{"type": "boolean", "description": "Run in a private git worktree of cwd's repository"},
			"waitCooldown": map[string]any{"type": "boolean", "description": "If the profile is in cooldown, queue until it ends (max 6h) instead of failing"},
			"instructions": str("Extra system instructions for this task (role, constraints, output format)"),
			"mcpServers":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "MCP presets to enable (names from list_tools.mcpPresets; tools with mcpServers support only)"},
			"profile":      str("Profile name from list_profiles ('default' = the tool's normal login)"),
			"prompt":       str("Instructions for the agent"),
			"cwd":          str("Absolute working directory (optional when resumeTask is set)"),
			"resumeTask":   str("Continue the session of this earlier task id"),
			"tool":         str("Tool name: codex (default), claude, grok, opencode, gemini"),
			"sandbox":      str("read-only (default) or workspace-write"),
			"model":        str("Optional model override (see list_tools)"),
			"effort":       str("Optional reasoning effort, e.g. low | medium | high (see list_tools)"),
			"retries":      num("Retry on the same profile after a short transient rate limit (0-3, default 0)"),
			"timeoutSec":   num("Kill the task after this many seconds (default 3600)"),
			"waitSec":      num("Seconds to wait for completion before returning (0 = return immediately)"),
		}, "prompt"),
		Handler: func(ctx context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct {
				task.Request
				WaitSec *int `json:"waitSec"`
			}](raw)
			if err != nil {
				return nil, err
			}
			a.Request.Source = "mcp:" + ClientName(ctx)
			a.Request.IgnoreCooldown = false
			t, err := svc.StartTask(a.Request, false)
			if err != nil {
				return nil, err
			}
			wait := defaultWaitSec
			if a.WaitSec != nil {
				wait = *a.WaitSec
			}
			return waitFor(ctx, svc, t.ID, time.Duration(wait)*time.Second)
		},
	})

	Register(Tool{
		Name:        "get_task",
		Description: "Get a task's status and lastMessage; optionally the last N JSON events and stderr.",
		Schema:      obj(map[string]any{"id": str("Task id"), "events": num("Include the last N events")}, "id"),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct {
				ID     string `json:"id"`
				Events int    `json:"events"`
			}](raw)
			if err != nil {
				return nil, err
			}
			t, err := svc.Task(a.ID)
			if err != nil {
				return nil, err
			}
			if a.Events <= 0 {
				return t, nil
			}
			events, err := svc.TaskEvents(a.ID, a.Events)
			return map[string]any{"task": t, "events": events, "stderr": svc.TaskStderr(a.ID)}, err
		},
	})

	Register(Tool{
		Name:        "list_tasks",
		Description: "List recent tasks, newest first.",
		Schema: obj(map[string]any{
			"tool": str("Filter by tool"), "profile": str("Filter by profile"),
			"status": str("queued | running | succeeded | failed | canceled | lost"), "limit": num("Max results (default 20)"),
			"query": str("Search prompt text"), "source": str("cli | mcp | http"),
		}),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct {
				Tool, Profile, Status, Query, Source string
				Limit                                int
			}](raw)
			if err != nil {
				return nil, err
			}
			if a.Limit == 0 {
				a.Limit = 20
			}
			return svc.Tasks(task.Filter{Tool: a.Tool, Profile: a.Profile, Status: task.Status(a.Status),
				Query: a.Query, Source: a.Source, Limit: a.Limit})
		},
	})

	Register(Tool{
		Name:        "get_task_changes",
		Description: "Get the files changed by a task and its unified diff (worktree or workspace-write tasks in a git repository).",
		Schema:      obj(map[string]any{"id": str("Task id"), "maxBytes": num("Truncate the patch (default 200000)")}, "id"),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct {
				ID       string `json:"id"`
				MaxBytes int    `json:"maxBytes"`
			}](raw)
			if err != nil {
				return nil, err
			}
			t, err := svc.Task(a.ID)
			if err != nil {
				return nil, err
			}
			patch, err := svc.TaskPatch(a.ID)
			if err != nil {
				return nil, err
			}
			limit := a.MaxBytes
			if limit <= 0 {
				limit = 200000
			}
			truncated := len(patch) > limit
			if truncated {
				patch = patch[:limit]
			}
			return map[string]any{"id": t.ID, "workspace": t.Workspace, "changes": t.Changes, "patch": patch, "patchTruncated": truncated}, nil
		},
	})

	Register(Tool{
		Name: "apply_task_changes",
		Description: "Apply a worktree task's changes (including resumed follow-ups) to the repository's working tree and remove the worktree. " +
			"Refuses without changing anything if the files changed in the meantime.",
		Schema: obj(map[string]any{"id": str("Task id")}, "id"),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct{ ID string }](raw)
			if err != nil {
				return nil, err
			}
			return svc.ApplyTaskChanges(a.ID)
		},
	})

	Register(Tool{
		Name:        "discard_task_changes",
		Description: "Delete a worktree task's worktree and branch without applying anything.",
		Schema:      obj(map[string]any{"id": str("Task id")}, "id"),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct{ ID string }](raw)
			if err != nil {
				return nil, err
			}
			return svc.DiscardTaskChanges(a.ID)
		},
	})

	Register(Tool{
		Name:        "cancel_task",
		Description: "Cancel a queued or running task.",
		Schema:      obj(map[string]any{"id": str("Task id")}, "id"),
		Handler: func(_ context.Context, svc *app.Service, raw json.RawMessage) (any, error) {
			a, err := decode[struct{ ID string }](raw)
			if err != nil {
				return nil, err
			}
			if err := svc.CancelTask(a.ID); err != nil {
				return nil, err
			}
			return map[string]any{"id": a.ID, "cancelRequested": true}, nil
		},
	})
}

func waitFor(ctx context.Context, svc *app.Service, id string, d time.Duration) (task.Task, error) {
	deadline := time.Now().Add(d)
	for {
		t, err := svc.Task(id)
		if err != nil || t.Status.Done() || time.Now().After(deadline) {
			return t, err
		}
		select {
		case <-ctx.Done():
			return t, errors.New("server shutting down")
		case <-time.After(time.Second):
		}
	}
}
