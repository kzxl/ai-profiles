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
aip serve                          # opens http://127.0.0.1:7878/#token=...
```

Tabs: Profiles (add, log in, open terminal, parallel limit, remove), Run task, Tasks (live status, final message, events, cancel), Doctor, Connect agents (copy-paste config).

## Agents and orchestrators

Headless tasks run `codex exec --json` in the chosen profile. Every task is recorded under `%USERPROFILE%\.ai-profiles\tasks\<id>\` (prompt, JSON events, stderr, final message), so the CLI, MCP and the Web UI all see the same history and can cancel any task. Each profile allows `maxParallel` concurrent tasks (default 2) across all processes; extra tasks queue. Allowed sandboxes come from the adapter (Codex: `read-only` by default, or `workspace-write`; never full access).

**MCP** (tools: `list_profiles`, `run_task`, `get_task`, `list_tasks`, `cancel_task`):

```json
{ "mcpServers": { "aip": { "command": "C:\\path\\to\\aip.exe", "args": ["mcp"] } } }
```

`run_task` waits up to `waitSec` (default 600) and returns the task with `lastMessage`; longer tasks keep running and can be polled with `get_task`.

**HTTP** (while `aip serve` runs; token in `%USERPROFILE%\.ai-profiles\token`):

```bash
curl -X POST http://127.0.0.1:7878/api/tasks -H "Authorization: Bearer $TOKEN" \
  -d '{"tool":"codex","profile":"work","cwd":"E:/repo","prompt":"Summarize this repo","wait":true}'
```

Endpoints: `GET /api/profiles`, `GET|POST /api/tasks`, `GET /api/tasks/{id}?events=50`, `POST /api/tasks/{id}/cancel`, plus profile management used by the UI.

**CLI**:

```powershell
aip exec codex work --cwd E:\repo "Summarize this repo"     # prints the task as JSON, exit 1 on failure
Get-Content prompt.md | aip exec codex work --cwd . -       # prompt from stdin
aip tasks; aip task <id> --events 50; aip cancel <id>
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

Shared between profiles (linked from the default home): adapter `sharedAssets`, for Codex `AGENTS.md` and `skills`. Never shared: credentials, sessions, history, SQLite state, `config.toml`. New Codex profiles get `cli_auth_credentials_store = "file"` because the OS keyring entry is not scoped by `CODEX_HOME`.
