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

    CLI --> App
    HTTP --> App
    MCP --> App
    App --> Profile
    App --> Task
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
| `profile` | `profiles.json` store (locked, atomic), add/update/remove, interactive launch, shims, Windows Terminal fragment, doctor with a checker registry. |
| `task` | Headless tasks: validation, on-disk records, runner with per-profile parallel slots, cancel via marker file, orphan detection. |
| `app` | Facade combining the above; the only API transports use. |
| `cli` / `httpapi` / `mcpserver` | Translate their protocol into `app.Service` calls. Each has its own command/route/tool registry. |

## Extension points

| To add... | Do this | Code? |
|---|---|---|
| A new AI CLI | Drop `<root>/adapters/<tool>.json` (or add to `internal/adapter/builtin/`) | No |
| Headless tasks for a CLI | Add an `exec` block to its adapter (args with `{cwd}`, `{output}`, `{sandbox}`, `{model}`; prompt on stdin; `errorEvents` to extract failure reasons) | No |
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

## Security

- HTTP binds to loopback only, rejects foreign `Host` headers (DNS rebinding), requires a bearer token for `/api`, sets a strict CSP. The UI gets the token via the URL fragment, which never reaches server logs.
- MCP and HTTP expose task execution only on existing profiles, with adapter-restricted sandboxes. Profile creation, removal and login are exposed to the local UI only (HTTP with token), never to MCP.
- Account info is decoded locally (email, plan); tokens are never returned.
