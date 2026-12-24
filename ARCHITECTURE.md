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

    CLI --> App
    HTTP --> App
    MCP --> App
    App --> Profile
    App --> Task
    App --> Integration
    App --> Settings
    Task --> Profile
    Profile --> Adapter
    Profile --> Account
    Profile --> InitCfg
    Profile --> Platform
    Task --> Platform
    Account --> Adapter
    InitCfg --> Adapter
```

Dependencies point downward only. Transports never touch profile or task internals; they call `app.Service`.

| Package | Responsibility |
|---|---|
| `platform` | Data paths, cross-process file locks and slots, junction/symlink/hardlink, env merging, process tree kill. Knows nothing about tools. |
| `adapter` | Declarative description of a CLI (JSON). Built-ins embedded from `adapter/builtin/`, user adapters from `<root>/adapters/`. |
| `account` | Reads the logged-in account from local files. Reader registry keyed by `accountInfo.kind`. |
| `initcfg` | Writes and verifies required settings in new profiles. Format registry keyed by `initConfig[].format`. |
| `profile` | `profiles.json` store (locked, atomic), add/update/remove, interactive launch, shims, Windows Terminal fragment, doctor with checker and fixer registries. |
| `task` | Headless tasks: validation, on-disk records, runner with per-profile parallel slots, resume by session id, filters/prune, cancel via marker file, orphan detection, change signature. |
| `settings` | `<root>/settings.json` (default sandbox, timeout, listen address). |
| `integration` | Registers aip's MCP server with other tools (Cursor, Codex, Claude Code). Registry of `Integration{Status, Install}`; installs back up the target first. |
| `app` | Facade combining the above, plus login sessions (background `login` with URL/code capture), stats, MCP client registry, server state and autostart. The only API transports use. |
| `cli` / `httpapi` / `mcpserver` | Translate their protocol into `app.Service` calls. Each has its own command/route/tool registry. |
| `httpapi/web` | Embedded UI as ES modules: `core.js` (API, SSE, modal), `i18n.js`, `markdown.js`, `timeline.js`, one module per view in `views/` registered in `main.js`. |

## Extension points

| To add... | Do this | Code? |
|---|---|---|
| A new AI CLI | Drop `<root>/adapters/<tool>.json` (or add to `internal/adapter/builtin/`) | No |
| Headless tasks for a CLI | Add an `exec` block to its adapter (args with `{cwd}`, `{output}`, `{sandbox}`, `{model}`; prompt on stdin; `errorEvents` to extract failure reasons) | No |
| Resume for a CLI | Add `exec.resume` (same shape as the base args, plus `{session}`) and `exec.sessionEvent` (which event carries the session id) | No |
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

```json
{
  "name": "claude",
  "executable": "claude",
  "homeEnvVar": "CLAUDE_CONFIG_DIR",
  "defaultHome": "~/.claude",
  "extraEnv": { "DISABLE_AUTOUPDATER": "1" },
  "loginArgs": [],
  "deviceAuthArgs": [],
  "initConfig": [],
  "sharedAssets": ["CLAUDE.md", "skills", "agents", "commands"],
  "neverShare": [".credentials.json", ".claude.json", "projects", "history.jsonl"],
  "accountInfo": { "kind": "json-path", "file": ".claude.json", "emailPath": "oauthAccount.emailAddress" }
}
```

Only CLIs with an official way to relocate their whole state (login included) through an environment variable fit this model; aip never copies tokens around.

## Concurrency model

- `profiles.json` updates take the `profiles` file lock, then write atomically (temp file + rename).
- Each profile has `maxParallel` slot locks (`locks/<tool>-<name>.<n>.lock`), held by whichever process runs the task. Limits therefore hold across `aip serve`, any number of `aip mcp` processes and `aip exec`.
- Locks are files opened without sharing (Windows) or `flock` (Unix), so they are released automatically if a process dies.
- A task stuck in `queued`/`running` whose runner process is gone is reported as `lost`.
- Cancel writes a `cancel` marker; the owning runner polls it and kills the process tree.
- The UI's `/api/stream` compares cheap signatures every second (task file mtimes, profile views, client files, login version) and pushes only which data set changed; views refetch that set. `/api/tasks/{id}/stream` tails `events.jsonl` from a byte offset.

## Security

- HTTP binds to loopback only, rejects foreign `Host` headers (DNS rebinding), requires a bearer token for `/api`, sets a strict CSP. The UI gets the token via the URL fragment, which never reaches server logs.
- MCP and HTTP expose task execution only on existing profiles, with adapter-restricted sandboxes. Profile creation, removal and login are exposed to the local UI only (HTTP with token), never to MCP.
- Account info is decoded locally (email, plan); tokens are never returned.
- Login sessions only capture the CLI's console output (URL, device code); the CLI stores its own credentials in the profile home.
- Integrations modify another tool's config only on explicit user action, after writing a timestamped backup next to it.
- Token regeneration takes effect immediately for the running server; the UI keeps the new token.
