# Changelog

## 0.7.0 (2026-12-25)

- **Environment variables per profile** (`aip set ... --env NAME=value`, profile Edit dialog): plain settings a CLI needs, for example `GOOGLE_CLOUD_PROJECT` for Gemini with a Workspace account. Secret-looking names, system variables and the isolation variables are refused. Included in backups.
- **Login check**: "Check login" on a profile card and `aip doctor --probe tool/name[,...]` send one tiny prompt to confirm the login really works. Only on request; runs during a cooldown and clears it on success.
- **MCP runtime copy**: `aip connect install` registers `.ai-profiles\runtime\aip.exe`, refreshed by every other `aip` command, so running MCP clients no longer lock aip against rebuilds and updates. Existing Codex and Claude Code entries are repointed; `aip connect` shows `old path` for clients that still start the install copy.
- **Failure classification** uses the whole stderr (a long OAuth URL no longer hides "login required") and shortens long URLs in messages; Gemini Workspace login errors are classified as `auth`.
- **Grok**: the final message is the last assistant text instead of the CLI's joined `result`.
- **Profiles page**: hints for profiles whose home is missing (tool not installed, never used, or folder moved).

## 0.6.0 (2026-12-25)

- `aip exec|resume --stream`: the CLI's events as JSON lines, a heartbeat after 30 s of silence and one `aip.result` line, for orchestrators that spawn aip (used by z-crew's `aip-cli` driver).
- **Compare**: one prompt on 2–6 explicitly chosen profiles, answers side by side (Web UI, `POST /api/compare`, `aip compare`). Busy or cooling profiles are reported, never replaced.
- **Templates and schedules**: server-side templates with Run now and schedules (at HH:MM on chosen days, or every N ≥ 30 minutes) on the template's own profile; a busy or cooling profile skips that run.
- **Backup and restore** of aip's metadata and settings, never credentials.
- Task retention (auto-prune, worktrees with unreviewed changes are kept) and plan-usage alerts (information only).
- Kimi Code CLI and Charm Crush adapters (profile only).
- **Scan this PC**: find existing CLI homes and register them unchanged.

## 0.5.0 (2026-12-24)

- Private git worktree per task, change review with Apply / Discard / Revert.
- Wait for a cooldown on the same profile, per-task instructions and MCP presets.
- Windows notifications and webhook, statistics, CLI update checks and updates, Qwen Code adapter.

## 0.4.0 and earlier (2026-12-24)

- Go rewrite: layered architecture, Web UI, HTTP API, MCP server, headless tasks.
- Claude Code, Grok, OpenCode and Gemini adapters; version guard; routing information, rate-limit cooldowns and per-profile model defaults.
- First version: isolated profiles for Codex.
