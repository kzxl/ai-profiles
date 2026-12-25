# ai-profiles (`aip`)

[Tiếng Việt](README.vi.md) · [Architecture](ARCHITECTURE.md) · [Changelog](CHANGELOG.md)

Keep several of **your own, legitimately purchased** AI CLI accounts logged in on one machine, run them side by side, and let agent orchestrators run headless tasks on a chosen account.

Each profile gets its own isolated home for the CLI, selected through the CLI's official home variables and set only for the child process. One `aip.exe` provides:

- **CLI**: manage profiles, run the CLI as a profile, run headless tasks (`aip exec`)
- **Web UI + HTTP API**: `aip serve` (loopback only, token protected)
- **MCP server**: `aip mcp` for Cursor, Claude Code, Codex or any MCP client

Built-in adapters (other CLIs are added with a JSON adapter file, no code; see [ARCHITECTURE.md](ARCHITECTURE.md)):

| CLI | Isolation | Headless tasks | Notes |
|---|---|---|---|
| OpenAI Codex | `CODEX_HOME` | `codex exec --json`, resume, effort | usage windows and credits read from session logs |
| Claude Code | `CLAUDE_CONFIG_DIR` | `claude -p --output-format stream-json`, resume, effort | 5-hour / 7-day usage from `rate_limit_event` |
| Grok | `GROK_HOME` | `grok -p --output-format stream-json`, resume, effort | device login supported |
| OpenCode | `XDG_CONFIG_HOME`, `XDG_DATA_HOME`, `XDG_STATE_HOME`, `XDG_CACHE_HOME` | `opencode run --format json`, resume, variant | login is interactive (opens a console window) |
| Gemini CLI | `GEMINI_CLI_HOME` | `gemini -o stream-json`, resume | profiles need Gemini CLI >= 0.25.0; login is interactive |
| Qwen Code | `QWEN_HOME` | `qwen --output-format stream-json`, resume, system prompt | profiles need Qwen Code >= 0.15.10; login is interactive (`/auth`); adapter built from the docs, not yet run live |
| Kimi Code CLI | `KIMI_SHARE_DIR` | — (profile only) | profiles need Kimi >= 1.4.0; `kimi login` opens a console. No headless tasks: `--print` implies `--afk`, which also auto-approves leaving plan mode, so there is no trustworthy read-only mode. Built from the docs and source, not yet run live |
| Charm Crush | `CRUSH_GLOBAL_CONFIG`, `CRUSH_GLOBAL_DATA` (+ `CRUSH_CLIENT_SERVER=false` so a profile never attaches to a shared Crush server) | — (profile only) | the default profile runs Crush with its own locations (`nativeDefault`). Logins made with `crush login` are per profile, but the GitHub Copilot provider also reads the global `%LOCALAPPDATA%\github-copilot\apps.json`, so a Copilot login is shared by all profiles. Not yet run live |

Not built in, because their login is not scoped by a documented home variable: **GitHub Copilot CLI** (`COPILOT_HOME` moves settings, but the OAuth token goes to the Windows Credential Manager, shared by all profiles) and **Cursor CLI** (`CURSOR_CONFIG_DIR` moves config, but credentials stay elsewhere). Adding them would mix accounts.

aip checks each CLI's installed version (`--version`, cached by executable) and refuses to create or run non-default profiles when the installed version is older than the adapter's minimum, because older versions would ignore the home variable and use your normal account. `aip tools --latest` (or "Check for updates" in the UI) compares with the latest npm release. `aip tools update <tool>` (or "Update" in the UI) runs the CLI's own updater (`claude update`, `codex update`, `grok update`, `opencode upgrade`) or `npm install -g <package>@latest` for npm-installed CLIs; it refuses while a task of that tool is running and never runs from MCP.

## Intended use and provider terms

For one person keeping their own accounts apart (personal, work, per client). By design aip does **not**:

- switch or rotate accounts when one hits its usage limit, or balance load across accounts. Orchestrators must choose the profile per task;
- read, copy, export or sync credentials. Each profile logs in with the CLI's own login and the CLI keeps its own tokens;
- expose profile creation, removal or login over MCP/HTTP to agents (MCP only lists profiles and runs tasks).

Sharing accounts, reselling access, or rotating accounts to get around usage limits violates the providers' terms. Check the current terms of your plans.

## Install

Download `aip.exe` from the [latest release](https://github.com/kzxl/ai-profiles/releases/latest) and put it in a folder on your `PATH`, or build it:

```powershell
go build -o bin\aip.exe ./cmd/aip      # Go 1.26+
go test ./...
```

Windows is the main target (Web UI, notifications, console windows, Windows Terminal); the core also builds on Linux and macOS. Data lives in `%USERPROFILE%\.ai-profiles` (see [Data layout](#data-layout)). Quick start:

```powershell
aip add claude work        # new isolated profile, then log in inside it
aip list                   # every profile with its account, login state and usage
aip serve                  # Web UI
aip connect install cursor # let Cursor's agent run tasks on your profiles (MCP)
```

## Profiles

```powershell
aip tools [--latest] [--refresh]   # supported CLIs, installed version, min version, headless support
aip add codex work                 # create profile, then run `codex login` inside it
aip add claude work --tags frontend,review --model sonnet --effort high
aip add codex client --device-auth
aip add codex api --no-login       # then: aip run codex api login --with-api-key
aip scan [--path D:\ai-homes]      # existing, unregistered CLI homes on this PC (see below)
aip import codex old C:\Users\me\.codex-old   # register one as is; or: aip scan --import
aip list                           # login, account, plan, load, tags, default model, cooldown, usage
aip run codex work                 # interactive codex as "work"; extra args pass through
aip run codex default              # your normal ~/.codex, never modified
aip set codex work --max-parallel 3 --note "client A" --tags backend
aip set claude default --tags personal   # metadata for the default profile; its home is untouched
aip set gemini default --env GOOGLE_CLOUD_PROJECT=my-proj   # plain settings the CLI needs; --unset-env NAME
aip suggest --tags review          # matching profiles, available ones first (information only)
aip cooldown clear claude work     # forget a recorded limit/login cooldown
aip shim codex work                # %USERPROFILE%\.ai-profiles\bin\codex-work.cmd (+ user PATH)
aip wt                             # Windows Terminal tab per profile
aip doctor                         # install, isolation, config, links
aip doctor --probe grok/default,claude/work   # send "reply OK" to confirm the login really works (uses a little quota)
aip remove codex work [--purge] [--force]
```

**Environment variables per profile.** Some accounts need a plain setting, for example Gemini with a Google Workspace account needs `GOOGLE_CLOUD_PROJECT`. Set it with `aip set ... --env NAME=value` or in the profile's Edit dialog; it is passed to the CLI for runs, logins, terminals and shims of that profile only. Names that look like secrets (`*TOKEN*`, `*KEY*`, `*SECRET*`, `*PASSWORD*`, `*AUTH*`, ...), system variables and the variables aip uses to isolate the home are refused: log in with the tool instead.

**Checking a login.** "Logged in" only means the CLI's files are there. **Check login** on a profile card (or `aip doctor --probe tool/name`) sends one tiny prompt and shows whether it really works. It runs only when you ask, even during a cooldown, and a success clears that cooldown.

### Importing homes that already exist

If you already keep extra accounts in their own homes (for example `~/.claude-work` with `CLAUDE_CONFIG_DIR` set by a script), **Profiles → Scan this PC** (or `aip scan`) finds them and registers the ones you pick. It looks at:

- folders named like a profile (`~/.claude-*`, `~/.codex-*`, `~/.grok-*`, `~/.gemini-*`, `~/.qwen-*`) that contain the CLI's files;
- the CLI's home variable in the current environment;
- assignments of that variable in PowerShell profiles, `.bashrc`/`.zshrc`/`.profile` and `.cmd`/`.bat`/`.ps1` launchers on your `PATH` inside your user folder;
- folders in aip's profile root that are not registered (e.g. after reinstalling aip);
- any folder you add (searched two levels deep; known homes are not entered).

A folder counts as a home when enough of the adapter's `discover.markers` exist (existence only; nothing is read except the same account fields `aip list` shows). The normal homes and already registered ones are skipped. Import registers the folder **as is**: no settings are written, nothing is linked, copied or moved. Anything aip would normally set up (Codex's file credential store, shared `AGENTS.md`/skills links) is reported and can be fixed from the Doctor page. Imported homes are never deleted by aip (`remove --purge` refuses folders outside its profile root), and importing is not available over MCP.

## Web UI

```powershell
aip serve                          # opens http://127.0.0.1:7878/#token=... (or the running instance)
aip serve --background             # no console window; aip serve --status / --stop
aip autostart on                   # start the background server at Windows login (HKCU Run key)
```

Live updates (server-sent events), Vietnamese/English, light/dark theme, responsive layout, keyboard shortcuts (`g o/p/r/t/k/m/x/d/c/s`, `/`, `?`, Ctrl+Enter).

- **Overview**: running/queued, 24h success and failures, load per profile, cooldowns, last error, connected orchestrators, tasks per source, installed CLI versions with "Check for updates" and "Update".
- **Profiles**: one card per account with login state, health from Doctor, tags, default model/effort, cooldown (with Clear), plan usage bars and reset times, parallel limit and last error. Edit (✎) works for the default profile too (metadata only). Login runs in the background and shows the sign-in URL or device code in the page; CLIs with interactive-only login open a console window. Remove asks whether to keep the folder; deleting requires typing the name.
- **Run task**: model and effort suggestions (from the tool's model cache), retries, private git worktree, "wait for the cooldown" or "run anyway" for a profile in cooldown, extra instructions and MCP presets, recent folders, templates (saved on the server with the profile and options, or the prompt only), Ctrl+Enter. "Continue" resumes a task's session on the same profile.
- **Tasks**: filters (status, profile, source), search, pagination, durations; detail with the final message as Markdown, error kind and retry time, tokens and cost, a timeline per CLI format (Codex, Claude/Grok/Qwen, OpenCode, Gemini: messages, thinking, tools, commands, file changes, rate-limit notices, retries, token usage), **Changes** (files with +/−, colored diff, Apply / Discard for worktrees, Revert for in-place edits), the prompt with its instructions, and raw events. Run again, continue, edit & run, cancel, clean up old tasks.
- **Compare**: tick 2–6 profiles, run one prompt on each and read the answers side by side (status, duration, tokens, changed files). Read-only unless each run gets its own worktree. A profile that is cooling down or busy is reported, never swapped for another.
- **Templates**: saved tasks with Run now, Open in the Run form, and a schedule (at HH:MM on chosen days, or every N ≥ 30 minutes). Schedules run while `aip serve` runs, only on the template's own profile: if it is cooling down or the previous run is still going, that run is skipped and the reason is shown. Missed runs older than an hour are not replayed.
- **Statistics**: tasks, failures, limits, tokens, cost and run time per day and per profile (7/30/90 days).
- **Doctor**: checks with one-click fixes (relink shared assets, rewrite required settings).
- **Connect agents**: one-click MCP setup for Cursor (`~/.cursor/mcp.json`), Codex (`~/.codex/config.toml`) and Claude Code (`claude mcp add`); each file is backed up first and only changed when you click. MCP self-test, connected clients, manual snippets.
- **Settings**: default sandbox and timeout, listen address (loopback only), notifications, plan-usage alert threshold, automatic cleanup of tasks older than N days (worktrees with unreviewed changes are kept), MCP presets, backup/restore, autostart, regenerate token, stop server.

**Backup.** Settings → Backup (or `aip backup export [file]`, `aip backup restore <file> [--create] [--settings]`) saves aip's own metadata: profile tags, notes, default model/effort, environment variables (never secrets, see above), parallel limits and settings. It never contains logins, tokens or profile folders; the webhook URL and MCP preset `env`/`headers` are left out. Restore updates matching profiles, optionally creates missing ones (empty, log in again) and keeps this PC's secrets.

Windows has no tray icon; use `--background` + autostart, and stop from Settings or `aip serve --stop`.

## Agents and orchestrators

Headless tasks run the CLI's non-interactive mode (see the table above) in the chosen profile. Every task is recorded under `%USERPROFILE%\.ai-profiles\tasks\<id>\` (prompt, JSON events, stderr, final message), so the CLI, MCP and the Web UI all see the same history and can cancel any task. Each profile allows `maxParallel` concurrent tasks (default 2) across all processes; extra tasks queue. Allowed sandboxes come from the adapter: `read-only` (default) or `workspace-write`, mapped to each CLI's own permission mode; never full access.

**Routing.** aip gives orchestrators the information to pick a profile; it never picks or switches accounts by itself.

- Profiles carry `tags` (for example `frontend`, `review`, `cheap`). `list_profiles` returns per profile: running, queued, free slots, 24h results, last error and its kind, cooldown, plan usage, and `available` with an `unavailableReason`.
- `suggest_profile` filters by tool and tags and orders by availability and free slots. It does not rank by remaining quota.
- Each profile can have a `defaultModel` and `defaultEffort`, used when a task doesn't set them. `list_tools` returns supported sandboxes, efforts and the models found in the tool's model cache.

**Usage limits.** Failures are classified as `rate_limited`, `out_of_credits`, `auth`, `timeout`, `canceled` or `error`, with a `retryAt` parsed from the CLI's message when present. A limit puts that profile in cooldown (until the reported reset, otherwise 15 minutes for rate limits, 1 hour for credits; login errors until the next success). New tasks on a cooling profile are refused with `retryAfterSec`; the orchestrator waits or explicitly chooses another profile. With `waitCooldown` the task is queued on the **same** profile and starts when the reported reset time passes (only when that time is known and at most 6 hours away). The CLI and UI can override (`--ignore-cooldown`), MCP cannot. `retries` (0-3) re-runs on the **same** profile only after a short rate limit (2 minutes or less).

**Changes and worktrees.** With `worktree` the task runs in its own git worktree (`.ai-profiles\worktrees\<id>`, branch `aip/<id>`), created from your current state including uncommitted files, so parallel tasks never touch your checkout. When it finishes, aip records the changed files and the diff (`changes.patch`). **Apply** puts the changes into your working tree with `git apply` (refused without changing anything if they don't apply cleanly) and removes the worktree; **Discard** deletes it. Continuing a worktree task reuses the same worktree, and Apply takes all of its turns. Tasks with `workspace-write` that run directly in a git repository also record their diff (from a snapshot taken through a temporary index, so your index is never touched) and can be **reverted**. Your `core.autocrlf` and `.gitattributes` apply as usual.

**Instructions and MCP servers.** `instructions` adds a system prompt for one task (Claude `--append-system-prompt-file`, Grok `--rules`, Qwen `--append-system-prompt`; other CLIs get it in front of the prompt). `mcpServers` enables MCP servers by name, **only from the presets you define in Settings** (Claude-style `{"name": {"command": ..., "args": [...]}}` or `{"url": ...}`), because MCP servers run outside the CLI's sandbox; agents cannot pass their own commands. Supported by Claude Code (`--mcp-config`).

**Notifications.** Windows notification and/or a webhook (JSON POST) when a task succeeds or fails and when a cooldown ends, and optionally when a profile's plan usage passes a threshold (the last two while `aip serve` runs). The usage alert only informs you; aip does not switch profiles. Configure in Settings; `aip notify test`.

**Tokens and cost.** Read from each CLI's own events (Codex, Claude, Grok, OpenCode, Gemini, Qwen; cost only where the CLI reports it) and stored on the task. `aip stats` or the Statistics page.

**MCP** (tools: `list_tools`, `list_profiles`, `suggest_profile`, `run_task`, `get_task`, `list_tasks`, `cancel_task`, `get_task_changes`, `apply_task_changes`, `discard_task_changes`):

```json
{ "mcpServers": { "aip": { "command": "C:\\Users\\<you>\\.ai-profiles\\runtime\\aip.exe", "args": ["mcp"] } } }
```

`aip connect install` registers a **runtime copy** (`.ai-profiles\runtime\aip.exe`) instead of the file you run. MCP clients keep their server running, which would otherwise lock aip against rebuilds and updates. Every other `aip` command refreshes the copy when aip changed (a running copy is moved aside first); restart the client to load the new one. `aip connect` shows `old path` for a client that still starts aip from its install folder.

`run_task` waits up to `waitSec` (default 600) and returns the task with `lastMessage`; longer tasks keep running and can be polled with `get_task`. Optional `model`, `effort`, `sandbox`, `retries`, `worktree`, `waitCooldown`, `instructions`, `mcpServers` (preset names from `list_tools.mcpPresets`). Pass `resumeTask` to continue an earlier task's session (same profile). Tasks are tagged with the client name (`mcp:cursor`, `mcp:claude-code`, ...).

Register with one command: `aip connect` (status), `aip connect install cursor|codex|claude`, `aip connect test`.

**HTTP** (while `aip serve` runs; token in `%USERPROFILE%\.ai-profiles\token`):

```bash
curl -X POST http://127.0.0.1:7878/api/tasks -H "Authorization: Bearer $TOKEN" \
  -d '{"tool":"codex","profile":"work","cwd":"E:/repo","prompt":"Summarize this repo","wait":true}'
```

Endpoints: `GET /api/tools?latest=1`, `GET /api/models?tool=`, `GET /api/profiles` (with routing status), `GET /api/suggest?tool=&tags=a,b`, `DELETE /api/profiles/{tool}/{name}/cooldown`, `GET|POST /api/tasks` (`?status=&profile=&source=&q=&offset=&limit=`; body `resumeTask` to continue), `GET /api/tasks/{id}?events=50`, `GET /api/tasks/{id}/stream?offset=0` (SSE), `POST /api/tasks/{id}/cancel|rerun`, `GET /api/tasks/{id}/patch`, `POST /api/tasks/{id}/apply|discard|revert`, `GET /api/stats`, `GET /api/stats/history?days=30`, `POST /api/compare` (`{"profiles":["codex/work","claude/home"],"cwd":...,"prompt":...}`; list with `GET /api/tasks?group=`), `GET /api/templates`, `PUT|DELETE /api/templates/{name}`, `POST /api/templates/{name}/run`, `GET /api/backup`, `POST /api/backup/restore`, plus the management routes used by the UI (`GET /api/profiles/discover?path=`, `POST /api/profiles/import`, `POST /api/profiles/{tool}/{name}/probe`, `POST /api/tools/{tool}/update`, `POST /api/notify/test`, settings, ...).

**CLI**:

```powershell
aip exec codex work --cwd E:\repo "Summarize this repo"     # prints the task as JSON, exit 1 on failure
aip exec claude work --model sonnet --effort high --retries 2 --cwd . "Review the diff"
Get-Content prompt.md | aip exec codex work --cwd . -       # prompt from stdin
aip exec claude work --worktree --sandbox workspace-write --cwd E:\repo "Add input validation"
aip exec claude work --instructions @role.md --mcp docs --cwd . "Update the API docs"
aip exec codex work --wait-cooldown --cwd . "Long refactor"  # queue on this profile until its limit resets
aip exec codex work --stream --cwd . -                       # for orchestrators that spawn aip: the CLI's events as JSON lines,
                                                              # {"type":"aip.heartbeat"} every 30 s of silence, then one {"type":"aip.result"} line;
                                                              # a profile in cooldown gives {"status":"refused","errorKind":...,"retryAfterSec":...}
aip changes <id> [--patch]; aip apply <id>; aip discard <id>; aip revert <id>
aip resume <id> "Now add tests"                               # continue the same session
aip rerun <id>; aip tasks; aip task <id> --events 50; aip cancel <id>
aip stats --days 7                                             # tasks, tokens and cost per profile
aip prune --days 30                                            # delete old finished tasks (and their worktrees)
aip compare codex/work,claude/home --cwd . "Explain main.go"   # same prompt on each, results as JSON
aip template list; aip template run "nightly review"          # templates are created in the Web UI
```

**z-crew.** [z-crew](https://github.com/kzxl/z-plugin) (1.23.0+) has an `aip-cli` driver: a crew member runs `aip exec --stream` on one fixed profile, so the crew's agents use your own accounts. Example member in the z-crew roster:

```json
{ "id": "aip-claude", "driver": "aip-cli", "binaryOverride": "C:\\Users\\<you>\\.ai-profiles\\runtime\\aip.exe",
  "customArgs": ["claude/default"], "permissionMode": "auto_edit", "maxConcurrency": 2 }
```

These members are dispatched by `memberId` only: z-crew never picks them by role, never uses them as a fallback, and never fails over from them. A profile in cooldown fails the job with aip's reason; z-crew's `full` permission mode is refused.

## Data layout

`%USERPROFILE%\.ai-profiles` (override with `AIP_HOME`):

- `profiles.json`: registered profiles
- `profiles\<tool>\<name>\`: profile homes
- `adapters\*.json`: user adapters (override built-ins by name)
- `tasks\<id>\`: task records (prompt, events, stderr, final message, `instructions.txt`, `mcp.json`, `changes.patch`)
- `worktrees\<id>\`: git worktrees of worktree tasks until applied or discarded
- `state\`: per-profile cooldown and last plan usage; `versions.json` (CLI version cache)
- `locks\`: cross-process locks (profile store, parallel slots)
- `bin\`: generated shims
- `runtime\aip.exe`: the copy MCP clients start (see MCP above)
- `probe\`: empty working folder for login checks
- `token`: HTTP API token
- `settings.json`: defaults, notifications and MCP presets from the Settings page
- `templates.json`: saved templates and their schedules
- `serve.json`, `serve.log`: the running server (pid, address) and its output
- `clients\`: connected MCP clients (removed when they exit)

Shared between profiles (linked from the default home): adapter `sharedAssets`, for example Codex `AGENTS.md` and `skills`, Claude `CLAUDE.md`, `skills`, `agents`, `commands`. Never shared: credentials, sessions, history, settings and state files. New Codex profiles get `cli_auth_credentials_store = "file"` because the OS keyring entry is not scoped by `CODEX_HOME`.

Isolation covers each CLI's config, login and history only. The agents still run as your Windows user and can read and write any file that user can; use the `read-only` sandbox, or a separate Windows user / WSL / VM, when that matters.

## License

[MIT](LICENSE)
