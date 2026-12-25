# Architecture

```mermaid
flowchart TD
    subgraph transports [Transports]
        CLI["internal/cli"]
        HTTP["internal/httpapi + web UI"]
        MCP["internal/mcpserver"]
    end
    App["internal/app.Service"]
    Profile["internal/profile"]
    Task["internal/task"]
    Adapter["internal/adapter"]
    Account["internal/account"]
    InitCfg["internal/initcfg"]
    Platform["internal/platform"]
    Integration["internal/integration"]
    Settings["internal/settings"]
    ToolVer["internal/toolver"]
    State["internal/state"]
    Usage["internal/usage"]
    GitWS["internal/gitws"]
    Notify["internal/notify"]

    CLI --> App
    HTTP --> App
    MCP --> App
    App --> Profile
    App --> Task
    App --> Integration
    App --> Settings
    App --> Templates["internal/templates"]
    Templates --> Task
    App --> Notify
    Task --> GitWS
    Task --> Profile
    Profile --> Adapter
    Profile --> Account
    Profile --> InitCfg
    Profile --> Platform
    Task --> Platform
    Account --> Adapter
    InitCfg --> Adapter
    Profile --> ToolVer
    Task --> State
    Task --> Usage
    State --> Usage
    ToolVer --> Adapter
    Usage --> Adapter
```

Dependencies point downward only. Transports never touch profile or task internals; they call `app.Service`.

| Package | Responsibility |
|---|---|
| `platform` | Data paths, cross-process file locks and slots, junction/symlink/hardlink, env merging, process tree kill, `Command` (starts `.cmd`/`.bat` shims safely through `cmd /d /s /c`, also from paths with spaces). Knows nothing about tools. |
| `gitws` | Git plumbing for task workspaces: snapshot of the working tree through a temporary `GIT_INDEX_FILE`, worktree create/commit/remove, tree diff (name-status, numstat, binary patch), `git apply --check` + apply/revert. Honors the repository's line-ending config. |
| `notify` | Windows toast (PowerShell, text passed through env vars) and webhook (JSON POST) delivery. |
| `adapter` | Declarative description of a CLI (JSON). Built-ins embedded from `adapter/builtin/`, user adapters from `<root>/adapters/`. |
| `account` | Reads the logged-in account from local files (never tokens). Reader registry keyed by `accountInfo.kind`. |
| `toolver` | Installed CLI version (`version.args` + regex, cached by executable size/mtime), latest npm release (opt-in, cached), and the `version.min` isolation guard. |
| `usage` | Plan usage windows, credits and limit state. Readers (from files in a profile home, keyed by `usage.kind`) and parsers (from task events, keyed by `exec.usageEvent.kind`). |
| `state` | `<root>/state/<tool>-<name>.json`: cooldown after a limit or login error, last known usage. Locked updates; expired cooldowns drop on read. |
| `initcfg` | Writes and verifies required settings in new profiles. Format registry keyed by `initConfig[].format`. |
| `profile` | `profiles.json` store (locked, atomic), add/update/remove, interactive launch, shims, Windows Terminal fragment, doctor with checker and fixer registries. `discover.go`: finds existing homes (adapter `discover` globs and markers, home variables in the environment and in shell scripts, unregistered folders, extra folders) and imports one without changing it. `env.go`: per-profile environment variables (`NormalizeEnv` refuses secret-looking, system and isolation variables; `LaunchEnv` puts the isolation variables last so they always win). |
| `task` | Headless tasks: validation (profile defaults, model/effort, cooldown, version guard), on-disk records, runner with per-profile parallel slots, error classification and same-profile retries, resume by session id, filters/prune, cancel via marker file, orphan detection, change signature. Workspaces (`workspace.go`): worktree per task or in-place change recording, apply/discard/revert. Waiting for a cooldown (`NotBefore`), per-task instructions and MCP config files, token accounting from events. |
| `settings` | `<root>/settings.json` (default sandbox, timeout, loopback listen address, notifications and usage-alert threshold, task retention, MCP presets). Validated on save. |
| `templates` | `<root>/templates.json` (locked): saved task requests and schedules (`At`+`Days` or `EveryMin` ≥ 30). `Due` decides whether a schedule fires; missed runs older than `CatchUp` are skipped, not replayed. Never stores resume, cooldown-override or source fields. |
| `integration` | Registers aip's MCP server with other tools (Cursor, Codex, Claude Code). Registry of `Integration{Status, Install}`; installs back up the target first and repoint an existing entry. `runtime.go`: the runtime copy clients start (`SyncRuntime` on install, `RefreshRuntime` on every other command; a running copy is renamed aside, never overwritten). |
| `app` | Facade combining the above, plus login sessions (background `login` with URL/code capture), routing status (`ProfileStatuses`, `SuggestProfiles`, `Models`, `Tools`), stats and `StatsHistory`, tool updates, notifications (`Runner.OnFinish`, `WatchCooldowns`, usage alerts), `Maintain` (hourly retention prune that keeps unreviewed worktrees), `RunSchedules` (every 30 s; a due template runs on its own profile or is skipped with the reason recorded), `Compare` (one request on each chosen profile, linked by `task.Group`, read-only unless worktree), backup export/restore without credentials, MCP client registry, server state and autostart. The only API transports use. |
| `cli` / `httpapi` / `mcpserver` | Translate their protocol into `app.Service` calls. Each has its own command/route/tool registry. |
| `httpapi/web` | Embedded UI as ES modules: `core.js` (API, SSE, modal), `i18n.js`, `markdown.js`, `timeline.js`, one module per view in `views/` registered in `main.js`. |

## Extension points

| To add... | Do this | Code? |
|---|---|---|
| A new AI CLI | Drop `<root>/adapters/<tool>.json` (or add to `internal/adapter/builtin/`) | No |
| Headless tasks for a CLI | Add an `exec` block to its adapter (args with `{cwd}`, `{output}`, `{sandbox}`, `{model}`, `{effort}`; prompt on stdin; `sandboxModeArgs` when the CLI uses its own permission flags; `errorEvents` and `lastMessage` to read the result) | No |
| Resume for a CLI | Add `exec.resume` (same shape as the base args, plus `{session}`) and `exec.sessionEvent` (which event carries the session id; empty `type` = any event) | No |
| A CLI needing several env vars | `extraEnv` values may use `{home}`; `homeEnvVar` is then optional. `nativeDefault: true` runs the default profile without any of them, when the CLI's normal locations do not fit one home (Crush) | No |
| Finding existing homes of a CLI | `discover: {globs, markers, minMarkers, require, exclude}`: `globs` name candidate folders (`~` allowed); a folder qualifies when at least `minMarkers` of `markers` exist, one of `require` exists and none of `exclude` (files of a look-alike CLI). When two tools match the same folder, the better marker ratio wins | No |
| Version check / guard | `version` with `args`, `regex`, `min` (refuse non-default profiles below it), `npmPackage` (latest check) | No |
| Update button for a CLI | `version.updateArgs` (the CLI's own updater); without it npm-installed CLIs use `npm install -g <npmPackage>@latest` | No |
| Per-task system prompt | `exec.instructionsArgs` with `{instructionsFile}` or `{instructions}` (also in `exec.resume`); without it the instructions are prepended to the prompt | No |
| Per-task MCP servers | `exec.mcpConfigArgs` with `{mcpConfigFile}` (a `{"mcpServers": {...}}` file built from the selected presets) | No |
| Token / cost accounting | `exec.tokens: {typeField, types, input, cached, output, cost, sum}` (paths into the event; `sum` adds up every matching event instead of keeping the last) | No |
| Model and effort suggestions | `exec.models`, `exec.efforts`, and `modelsCache` to read the tool's own model cache in each profile home | No |
| Error classification | `exec.errorKinds: [{kind, pattern}]` (adapter patterns run before the built-in ones) | No |
| Plan usage | Events: `exec.usageEvent` + `usage.RegisterParser("kind", fn)`. Files: `usage: {kind}` + `usage.RegisterReader("kind", fn)` | Small |
| A UI timeline for a new event format | `exec.eventFormat` + a handler in `web/js/timeline.js` (unknown formats render raw) | Small |
| A Doctor auto-fix | Return `Check{Fix: &Fix{Kind: "x"}}` from a checker and `profile.RegisterFixer("x", fn)` | Small |
| One-click setup for another agent tool | `integration.Register("id", impl)` | Small |
| A UI page | New module in `web/js/views/` exporting `{id, icon, key, mount(root, route)}`, add it to `views` in `main.js`, add `nav.<id>` to `i18n.js` | Small |
| A UI language | Add a dictionary to `i18n.js` and an entry in `languages` | No |
| A new way to read the account | `account.Register("kind", reader)` in an `init()` | Small |
| A new config file format | `initcfg.Register("yaml", format)` implementing `Apply` and `Missing` | Small |
| A new health check | `profile.RegisterCheck(func(a, p) []profile.Check)` | Small |
| A CLI command | `cli.Register(&cli.Command{...})` | Small |
| An MCP tool | `mcpserver.Register(mcpserver.Tool{...})` | Small |
| An HTTP route | add to `httpapi.Server.routes()` | Small |
| A new transport (gRPC, webhook, tray app...) | New package calling `app.Service` | Medium |

### Adapter reference

The built-ins in `internal/adapter/builtin/` are the best reference. Abridged `claude.json`:

```json
{
  "name": "claude",
  "displayName": "Claude Code",
  "executable": "claude",
  "homeEnvVar": "CLAUDE_CONFIG_DIR",
  "defaultHome": "~/.claude",
  "loginArgs": ["auth", "login"],
  "sharedAssets": ["CLAUDE.md", "skills", "agents", "commands"],
  "neverShare": [".credentials.json", ".claude.json", "settings.json", "projects", "history.jsonl"],
  "accountInfo": { "kind": "claude-config", "file": ".claude.json" },
  "version": { "args": ["--version"], "npmPackage": "@anthropic-ai/claude-code" },
  "exec": {
    "args": ["-p", "--output-format", "stream-json", "--verbose"],
    "sandboxModeArgs": { "read-only": ["--permission-mode", "plan"], "workspace-write": ["--permission-mode", "acceptEdits"] },
    "modelArgs": ["--model", "{model}"],
    "effortArgs": ["--effort", "{effort}"],
    "resume": { "args": ["-p", "--output-format", "stream-json", "--verbose", "--resume", "{session}"] },
    "sandboxes": ["read-only", "workspace-write"],
    "efforts": ["low", "medium", "high", "xhigh", "max"],
    "models": ["opus", "sonnet", "haiku"],
    "eventFormat": "claude",
    "sessionEvent": { "typeField": "type", "type": "system", "path": "session_id" },
    "errorEvents": { "typeField": "type", "types": ["result", "error"], "messagePaths": ["result", "error.message", "message"] },
    "lastMessage": { "typeField": "type", "types": ["result"], "path": "result" },
    "usageEvent": { "typeField": "type", "type": "rate_limit_event", "path": "rate_limit_info", "kind": "claude-rate-limit" }
  }
}
```

OpenCode shows the multi-variable form: `"extraEnv": { "XDG_CONFIG_HOME": "{home}/.config", "XDG_DATA_HOME": "{home}/.local/share", ... }` with `"loginInteractive": true`. Gemini shows `"version": { "min": "0.25.0" }`, the first release that honors `GEMINI_CLI_HOME`.

Only CLIs with an official way to relocate their whole state (login included) through environment variables fit this model; aip never copies tokens around. That is why GitHub Copilot CLI (token in the Windows Credential Manager) and Cursor CLI (credentials outside `CURSOR_CONFIG_DIR`) are not built in. `Parse` rejects adapters that offer a full-access sandbox.

## Concurrency model

- `profiles.json` updates take the `profiles` file lock, then write atomically (temp file + rename).
- Each profile has `maxParallel` slot locks (`locks/<tool>-<name>.<n>.lock`), held by whichever process runs the task. Limits therefore hold across `aip serve`, any number of `aip mcp` processes and `aip exec`.
- Locks are files opened without sharing (Windows) or `flock` (Unix), so they are released automatically if a process dies.
- A task stuck in `queued`/`running` whose runner process is gone is reported as `lost`.
- Cancel writes a `cancel` marker; the owning runner polls it and kills the process tree.
- The UI's `/api/stream` compares cheap signatures every second (task file mtimes, profile views, client files, login version) and pushes only which data set changed; views refetch that set. `/api/tasks/{id}/stream` tails `events.jsonl` from a byte offset.

## Security

- HTTP binds to loopback only, rejects foreign `Host` headers (DNS rebinding), requires a bearer token for `/api`, sets a strict CSP. The UI gets the token via the URL fragment, which never reaches server logs.
- MCP and HTTP expose task execution only on existing profiles, with adapter-restricted sandboxes. Profile creation, import, removal and login are exposed to the local UI only (HTTP with token), never to MCP.
- Account info is decoded locally (email, plan); tokens are never returned. Usage is read from the CLI's own logs/events, never by calling provider APIs with the profile's credentials.
- No automatic account rotation: cooldowns refuse new tasks on the limited profile, retries stay on the same profile, `suggest_profile` ignores remaining quota, and MCP cannot override a cooldown.
- Non-default profiles are refused when the installed CLI is older than `version.min` (it would silently use the normal home).
- When the executable is a `.cmd`/`.bat` shim, arguments containing `cmd.exe` metacharacters are refused (the prompt always goes through stdin).
- Per-task MCP servers come only from presets the user defined in Settings and are referenced by name; MCP servers run outside the CLI's sandbox, so agents can never supply a command line.
- Workspaces never touch the user's index (snapshots use a temporary `GIT_INDEX_FILE`); apply and revert run `git apply --check` first and change nothing when it fails; a worktree is not removed while a task still runs in it. Worktree commits use a fixed `aip` identity with hooks disabled.
- Scanning only checks that marker files exist and reads the usual account fields; shell scripts are read only to find the home variable (files over 256 KB are skipped). Import is local UI/CLI only, registers the folder unchanged, and `remove --purge` never deletes homes outside aip's profile root.
- Tool updates run only from the local UI/CLI (never MCP), refuse while a task of that tool runs, and have a timeout.
- Webhook URLs must be http(s); notifications carry task metadata and one line of the error, the result or (if neither exists) the prompt preview, never credentials.
- Login sessions only capture the CLI's console output (URL, device code); the CLI stores its own credentials in the profile home.
- Integrations modify another tool's config only on explicit user action, after writing a timestamped backup next to it.
- Token regeneration takes effect immediately for the running server; the UI keeps the new token.
