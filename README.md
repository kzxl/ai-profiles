# ai-profiles (`aip`)

Keep several of **your own, legitimately purchased** AI CLI accounts logged in on one Windows machine and run them side by side. Each profile gets its own isolated home folder for the CLI, selected through the CLI's official home environment variable (for Codex: `CODEX_HOME`), set only for the child process.

Supported today: **Codex CLI**. Other CLIs are added as adapter files (see [Adding a CLI](#adding-a-cli)).

## Intended use and provider terms

This tool is for one person keeping their own accounts apart (personal, work, per client). It deliberately does **not**:

- switch or rotate accounts when one hits its usage limit, or poll quotas;
- read, copy, export or sync credentials between profiles, machines or people. Each profile logs in with the CLI's own login command and the CLI keeps its own tokens.

Sharing an account with other people, reselling access, or rotating accounts to get around usage limits violates the providers' terms (OpenAI Terms of Use, Anthropic Consumer Terms and Usage Policy, ...). Check the current terms for your plans yourself.

## Requirements

- PowerShell 7.2+
- The CLI you want to manage on `PATH` (e.g. `codex`)

## Install

```powershell
Import-Module 'C:\path\to\ai-profiles\AiProfiles.psd1'
# optional: add the line above to $PROFILE
```

## Usage

```powershell
aip tools                          # supported CLIs and whether they are installed
aip add codex work                 # create profile, then run `codex login` inside it
aip add codex client -DeviceAuth   # use device-code login
aip add codex api -NoLogin         # create only; then: aip run codex api login --with-api-key
aip list                           # profiles, login state, account email and plan
aip run codex work                 # start codex as "work"; extra args are passed through
aip run codex default              # your existing ~/.codex, untouched
aip shim codex work                # creates bin\codex-work.cmd and adds bin\ to user PATH
aip wt                             # Windows Terminal tab profile per account
aip doctor                         # check install, isolation and config
aip remove codex work              # unregister (folder kept)
aip remove codex work -Purge       # unregister and delete the profile folder (asks first; -Force skips)
```

Run two terminals with two profiles at the same time; each has its own login, sessions and history.

## Layout

- Data root: `%USERPROFILE%\.ai-profiles` (override with `$env:AIP_HOME`)
  - `profiles.json` - registered profiles
  - `profiles\<tool>\<name>\` - each profile's home
  - `adapters\*.psd1` - optional user adapters (override built-in ones with the same name)
- The tool's default home (e.g. `~/.codex`) is always available as profile `default` and is never modified.

### What is shared between profiles

Adapters list `SharedAssets` that are linked from the default home into every new profile (directory junctions for folders; symlink, hardlink or copy for files). For Codex: `AGENTS.md` and `skills`. Credentials, sessions, history, SQLite state and `config.toml` are never shared, since concurrent writers would corrupt them or invalidate rotating tokens.

### Codex notes

New Codex profiles get `config.toml` with `cli_auth_credentials_store = "file"`: the OS keyring entry is not scoped by `CODEX_HOME`, so keyring storage would mix accounts. `model` and `model_reasoning_effort` are copied from `~/.codex/config.toml` if present.

## Adding a CLI

Drop a file `adapters\<tool>.psd1` in the repo (or in `%USERPROFILE%\.ai-profiles\adapters\`):

```powershell
@{
    Name           = 'claude'
    Executable     = 'claude'
    HomeEnvVar     = 'CLAUDE_CONFIG_DIR'
    DefaultHome    = '~/.claude'
    ExtraEnv       = @{ DISABLE_AUTOUPDATER = '1' }
    LoginArgs      = @()              # Claude logs in via /login inside the session
    DeviceAuthArgs = @()
    InitConfig     = @()              # entries: @{ File; Format = 'toml'|'json'; Set = @{...}; CopyFromDefault = @(...) }
    SharedAssets   = @('CLAUDE.md', 'skills', 'agents', 'commands')
    NeverShare     = @('.credentials.json', '.claude.json', 'projects', 'history.jsonl')
    AccountInfo    = @{ Kind = 'json-path'; File = '.claude.json'; EmailPath = 'oauthAccount.emailAddress' }
}
```

`AccountInfo.Kind` is one of `codex-auth-json`, `json-path` or `none`. Only tools with an official way to relocate their whole state (login included) through an environment variable fit this model.

## Tests

```powershell
Invoke-Pester .\tests
```
