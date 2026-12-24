# ai-profiles (`aip`)

Keep several of **your own, legitimately purchased** AI CLI accounts logged in on one machine, run them side by side, and let agent orchestrators run headless tasks on a chosen account.

Each profile gets its own isolated home for the CLI, selected through the CLI's official home variable (Codex: `CODEX_HOME`) and set only for the child process. One `aip.exe` provides:

- **CLI**: manage profiles, run the CLI as a profile, run headless tasks (`aip exec`)
- **Web UI + HTTP API**: `aip serve` (loopback only, token protected)
- **MCP server**: `aip mcp` for Cursor, Claude Code, Codex or any MCP client

Supported today: **Codex CLI**. Other CLIs are added with a JSON adapter file, no code (see [ARCHITECTURE.md](ARCHITECTURE.md)).

## Intended use and provider terms

For one person keeping their own accounts apart (personal, work, per client). By design aip does **not**:

- switch or rotate accounts when one hits its usage limit, or balance load across accounts. Orchestrators must choose the profile per task;
- read, copy, export or sync credentials. Each profile logs in with the CLI's own login and the CLI keeps its own tokens;
- expose profile creation, removal or login over MCP/HTTP to agents (MCP only lists profiles and runs tasks).

Sharing accounts, reselling access, or rotating accounts to get around usage limits violates the providers' terms. Check the current terms of your plans.

## Build

```powershell
go build -o bin\aip.exe ./cmd/aip      # Go 1.26+
go test ./...
```

## Profiles

```powershell
aip tools                          # supported CLIs, installed, headless support
aip add codex work                 # create profile, then run `codex login` inside it
aip add codex client --device-auth
aip add codex api --no-login       # then: aip run codex api login --with-api-key
aip list                           # login state, account email, plan, parallel limit
aip run codex work                 # interactive codex as "work"; extra args pass through
aip run codex default              # your normal ~/.codex, never modified
aip set codex work --max-parallel 3 --note "client A"
aip shim codex work                # %USERPROFILE%\.ai-profiles\bin\codex-work.cmd (+ user PATH)
aip wt                             # Windows Terminal tab per profile
aip doctor                         # install, isolation, config, links
aip remove codex work [--purge] [--force]
```

## Web UI

```powershell
aip serve                          # opens http://127.0.0.1:7878/#token=... (or the running instance)
aip serve --background             # no console window; aip serve --status / --stop
aip autostart on                   # start the background server at Windows login (HKCU Run key)
```

Live updates (server-sent events), Vietnamese/English, light/dark theme, responsive layout, keyboard shortcuts (`g o/p/r/t/d/c/s`, `/`, `?`, Ctrl+Enter).

- **Overview**: running/queued, 24h success and failures, load per profile, last error, connected orchestrators, tasks per source.
- **Profiles**: one card per account with login state, health from Doctor, parallel limit and last error. Login runs in the background and shows the sign-in URL or device code in the page. Remove asks whether to keep the folder; deleting requires typing the name.
- **Run task**: recent folders, prompt templates (stored in the browser), Ctrl+Enter. "Continue" resumes a task's Codex session on the same profile.
- **Tasks**: filters (status, profile, source), search, pagination, durations; detail with the final message as Markdown, a timeline of agent messages, commands with exit codes, file changes and token usage, the prompt and raw events. Run again, continue, edit & run, cancel, clean up old tasks.
- **Doctor**: checks with one-click fixes (relink shared assets, rewrite required settings).
- **Connect agents**: one-click MCP setup for Cursor (`~/.cursor/mcp.json`), Codex (`~/.codex/config.toml`) and Claude Code (`claude mcp add`); each file is backed up first and only changed when you click. MCP self-test, connected clients, manual snippets.
- **Settings**: default sandbox and timeout, listen address, autostart, regenerate token, stop server.

Windows has no tray icon; use `--background` + autostart, and stop from Settings or `aip serve --stop`.

## Agents and orchestrators

Headless tasks run `codex exec --json` in the chosen profile. Every task is recorded under `%USERPROFILE%\.ai-profiles\tasks\<id>\` (prompt, JSON events, stderr, final message), so the CLI, MCP and the Web UI all see the same history and can cancel any task. Each profile allows `maxParallel` concurrent tasks (default 2) across all processes; extra tasks queue. Allowed sandboxes come from the adapter (Codex: `read-only` by default, or `workspace-write`; never full access).

**MCP** (tools: `list_profiles`, `run_task`, `get_task`, `list_tasks`, `cancel_task`):

```json
{ "mcpServers": { "aip": { "command": "C:\\path\\to\\aip.exe", "args": ["mcp"] } } }
```

`run_task` waits up to `waitSec` (default 600) and returns the task with `lastMessage`; longer tasks keep running and can be polled with `get_task`. Pass `resumeTask` to continue an earlier task's session (same profile). Tasks are tagged with the client name (`mcp:cursor`, `mcp:claude-code`, ...).

Register with one command: `aip connect` (status), `aip connect install cursor|codex|claude`, `aip connect test`.

**HTTP** (while `aip serve` runs; token in `%USERPROFILE%\.ai-profiles\token`):

```bash
curl -X POST http://127.0.0.1:7878/api/tasks -H "Authorization: Bearer $TOKEN" \
  -d '{"tool":"codex","profile":"work","cwd":"E:/repo","prompt":"Summarize this repo","wait":true}'
```

Endpoints: `GET /api/profiles`, `GET|POST /api/tasks` (`?status=&profile=&source=&q=&offset=&limit=`; body `resumeTask` to continue), `GET /api/tasks/{id}?events=50`, `GET /api/tasks/{id}/stream?offset=0` (SSE), `POST /api/tasks/{id}/cancel|rerun`, `GET /api/stats`, plus the management routes used by the UI.

**CLI**:

```powershell
aip exec codex work --cwd E:\repo "Summarize this repo"     # prints the task as JSON, exit 1 on failure
Get-Content prompt.md | aip exec codex work --cwd . -       # prompt from stdin
aip resume <id> "Now add tests"                               # continue the same session
aip rerun <id>; aip tasks; aip task <id> --events 50; aip cancel <id>
aip prune --days 30                                            # delete old finished tasks
```

## Data layout

`%USERPROFILE%\.ai-profiles` (override with `AIP_HOME`):

- `profiles.json`: registered profiles
- `profiles\<tool>\<name>\`: profile homes
- `adapters\*.json`: user adapters (override built-ins by name)
- `tasks\<id>\`: task records
- `locks\`: cross-process locks (profile store, parallel slots)
- `bin\`: generated shims
- `token`: HTTP API token
- `settings.json`: defaults from the Settings page
- `serve.json`, `serve.log`: the running server (pid, address) and its output
- `clients\`: connected MCP clients (removed when they exit)

Shared between profiles (linked from the default home): adapter `sharedAssets`, for Codex `AGENTS.md` and `skills`. Never shared: credentials, sessions, history, SQLite state, `config.toml`. New Codex profiles get `cli_auth_credentials_store = "file"` because the OS keyring entry is not scoped by `CODEX_HOME`.
