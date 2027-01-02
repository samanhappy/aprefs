# Installation and troubleshooting

## Isolated evaluation

Install Go matching `go.mod`, then run from the repository root on macOS or Linux. Build before changing `HOME`. The subshell leaves your real configuration untouched. Do **not** enable a scheduler inside a temporary home—OS registrations belong to the logged-in user.

```sh
go build -o aprefs ./cmd/aprefs
(
  export HOME="$(mktemp -d)"
  unset CODEX_HOME CLAUDE_CONFIG_DIR GEMINI_CLI_HOME OPENCODE_CONFIG_DIR XDG_CONFIG_HOME COPILOT_HOME DSH_HOME DSH_AGENTS_HOME QODER_CONFIG_DIR
  cp examples/rules/global.md "$HOME/test.md"
  ./aprefs apply "$HOME/test.md" --all --yes
  ./aprefs status --json
  printf '\nPrefer small commits.\n' >> "$HOME/test.md"
  ./aprefs diff --agent codex
  ./aprefs sync
  ./aprefs restore --yes
  ./aprefs uninstall --yes
)
```

On Windows, build with `go build -o aprefs.exe ./cmd/aprefs`, isolate `USERPROFILE`, and clear custom agent home variables in a temporary shell. For standalone builds, verify `SHA256SUMS` from a trusted build, rename `standalone-<os>-<cpu>` to `aprefs` (`.exe` on Windows), and mark it executable on Unix. The npm launcher requires Node 18+; install with `--include=optional` (no postinstall downloads).

## Agent compatibility

| Agent | Aliases | Target | Env override | Verification | Discovery and caveats |
| --- | --- | --- | --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/memory) | `claude` | `~/.claude/CLAUDE.md` | `CLAUDE_CONFIG_DIR` | Docs + local CLI checked (2.1.357) + unit tests | Detected via `claude` or config directory. User rules (`rules/`), existing `@` imports, organization instructions, and memory remain separate. |
| [Codex](https://developers.openai.com/codex/guides/agents-md/) | — | `~/.codex/AGENTS.md` | `CODEX_HOME` | Docs + local CLI checked (0.168.0 / 0.172.0) + unit tests | Detected via `codex` or config directory. A nonempty `AGENTS.override.md` takes priority; review it manually (`aprefs` never edits it). Project fallback names are not global destinations. |
| [Antigravity](https://antigravity.google/docs/rules/) | `agy` | `~/.gemini/GEMINI.md` | — | Docs + local CLI checked (1.6.1) + unit tests | Detected via `agy` or `~/.gemini/antigravity` / `antigravity-ide` (never bare `~/.gemini`). Pass `--agent agy` if auto-detection misses an IDE install. Shares `~/.gemini/GEMINI.md` with `gemini-cli` when `GEMINI_CLI_HOME` is unset. `AGENTS.md`, `config/GEMINI.md`, `config/AGENTS.md`, and `config/rules` may also apply. |
| [Gemini CLI](https://geminicli.com/docs/cli/gemini-md/) | `gemini` | `~/.gemini/GEMINI.md` | `GEMINI_CLI_HOME` (`<dir>/.gemini`) | Docs/source + unit tests (not locally installed) | Detected via `gemini`, dedicated `GEMINI_CLI_HOME`, or Gemini CLI markers (`settings.json`, `oauth_creds.json`, `google_accounts.json`) under `~/.gemini`. `GEMINI_CLI_HOME` overrides the home root, so rules live at `$GEMINI_CLI_HOME/.gemini/GEMINI.md`. Supports `@` imports; `settings.json` `context.fileName` may override the default filename. Shares `~/.gemini/GEMINI.md` with `antigravity` when `GEMINI_CLI_HOME` is unset. |
| [OpenCode](https://opencode.ai/docs/rules/) | `open-code` | `~/.config/opencode/AGENTS.md` | `OPENCODE_CONFIG_DIR` > `XDG_CONFIG_HOME` | Docs/source + unit tests (not locally installed) | Detected via `opencode` or resolved config directory. `OPENCODE_CONFIG_DIR` takes precedence over `$XDG_CONFIG_HOME/opencode`. When OpenCode's `AGENTS.md` is absent, OpenCode falls back to `~/.claude/CLAUDE.md` unless `OPENCODE_DISABLE_CLAUDE_CODE=1` or `OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1` is set. `opencode.json`/`opencode.jsonc` `instructions` may load additional files. |
| [GitHub Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-custom-instructions) | `copilot`, `github-copilot`, `github-copilot-cli` | `~/.copilot/copilot-instructions.md` | `COPILOT_HOME` | Docs + unit tests (not locally installed) | Detected via `copilot` or `~/.copilot` / `$COPILOT_HOME`. Additional `~/.copilot/instructions/*.instructions.md` files may also load alongside `copilot-instructions.md`. |
| [Windsurf](https://docs.windsurf.com/windsurf/cascade/memories) | — | `~/.codeium/windsurf/memories/global_rules.md` | — | Docs + unit tests (not locally installed) | Detected via `windsurf` or `~/.codeium/windsurf`. Windsurf enforces a 6,000-character limit on `global_rules.md` and truncates overflow; `aprefs` warns when the rendered file exceeds 6,000 characters. |
| [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/context/agent-instructions/README.md) | `dsh`, `deepseek` | `~/.dsh/AGENTS.md` | `DSH_HOME` | Docs/source + local CLI checked (`dsh` 0.2.1-rc.2) + unit tests | Detected via `dsh` or `~/.dsh` / `$DSH_HOME`. DeepSeek Harness also loads `$DSH_AGENTS_HOME/AGENTS.md` (default `~/.agents/AGENTS.md`) alongside `$DSH_HOME/AGENTS.md`, and applies a 64 KiB (65,536-byte) default instruction bundle budget; `aprefs` warns on both. |
| [Qoder](https://docs.qoder.com/) | `qoder-cli`, `qodercli` | `~/.qoder/AGENTS.md` | `QODER_CONFIG_DIR` | Docs + unit tests (not locally installed) | Detected via `qoder` or `~/.qoder` / `$QODER_CONFIG_DIR`. Additional user rules under `~/.qoder/rules` (or `$QODER_CONFIG_DIR/rules`) may also apply. |

### Shared target files

When multiple managed agents resolve to the same physical file (for example, `antigravity` and `gemini-cli` both targeting `~/.gemini/GEMINI.md`), `aprefs` deduplicates file operations:

- `apply` and `sync` back up and write the file once, updating all owning agents atomically.
- Adding a second agent to an already-managed file adopts its existing ownership mode (section vs. `--whole-file`) instead of treating the managed block as untracked.
- `restore --agent <name>` or `rollback --agent <name>` on a shared file updates the recorded state for peer agents sharing that file and prints a notice.
- `uninstall` removes the managed section once and preserves surrounding notes.

### Deferred tools

- **Cursor** — Deferred. Official global User Rules are stored in Cursor Settings UI / internal VS Code SQLite storage (`state.vscdb`) rather than a documented standalone global Markdown file. Project rules (`.cursor/rules/*.mdc`) are repository-scoped and out of scope for `aprefs`, and `aprefs` never modifies third-party internal databases.

Older installations targeting `~/.gemini/config/GEMINI.md` keep their recorded path. To migrate, review local notes, uninstall with the old paths available, then reapply to all desired agents. Check other Gemini clients that may also read the shared file.

Verification distinguishes between local CLI checks, automated test simulations in temporary homes, and documentation/source-only confirmation. None of these guarantee prompt loading in every build or IDE—restart the agent and verify its effective instructions. Use dedicated absolute config directories, never a project root. Foreground commands refuse changed target paths; restore your original environment to uninstall or migrate.

## Automatic sync

`aprefs sync --enable --interval 30m --yes` copies the current binary to `~/.aprefs/bin/aprefs` (`.exe` on Windows). Valid intervals are 1–1439 whole minutes (default `1h`). Re-run `sync --enable` from a newer binary to upgrade the persistent copy; `aprefs sync --disable` removes both the task registration and the copied binary. A user-level lock prevents overlapping writes. Background runs are quiet and record their latest exit code in `~/.aprefs/logs/last-run.log`. The OS scheduler may defer or skip ticks during sleep with no catch-up guarantee.

- **macOS:** LaunchAgent `com.samanhappy.aprefs` in the logged-in GUI session. Inspect with `launchctl print gui/$(id -u)/com.samanhappy.aprefs`.
- **Linux:** user units `aprefs-sync.timer` and `aprefs-sync.service` under `~/.config/systemd/user` (up to 30 seconds jitter). Inspect with `systemctl --user list-timers aprefs-sync.timer`. Requires an active user systemd manager and default config search path.
- **Windows:** limited interactive Task Scheduler task `com.samanhappy.aprefs`. Inspect with `schtasks /Query /TN com.samanhappy.aprefs /V /FO LIST`.

Next-run formatting depends on the OS scheduler and locale (`systemd` may report monotonic time). Scheduler generation and registration transitions are tested with a mock command runner rather than live OS tasks; verify real registration, wake, and removal in a disposable account on each OS before release.

Scheduled processes may not inherit your interactive shell `PATH`, Node.js, GitHub tokens, or an unlocked keychain. Agent paths are recorded on first `apply`. Ensure private repository access and optional tools are available in the user session—never embed tokens in task definitions. If scheduler setup fails, already-written rules remain intact; fix the scheduler, run `sync --disable` to clear any pending cleanup before enabling again, and use manual `sync` in the meantime.

## Skills

Install the official [Skills CLI](https://github.com/vercel-labs/skills) separately (`npm install -g skills@1.12.2`, Node >=22.20) in a stable location on `PATH`. `aprefs` accepts stable 1.12.x patches starting at 1.12.2 and works directly with existing global `npx skills` installations across multiple repositories, partial installs, and per-skill agent mappings without directory migration or extra config files.

### Everyday commands

Use `aprefs skills status` for an overview and `aprefs skills info <name>` for the installed revision, policy, local changes and saved result. These read local data. `aprefs skills list` includes agent mappings.

- `aprefs skills check [name]` checks upstream and audit data without writing files or replacing saved results. `aprefs skills update [name]` uses the same checks and backs up eligible Skills before invoking the official updater. Both require verified audits even if advanced sync has a saved exception. Neither command enables scheduling.
- `aprefs skills auto` displays the configuration. `auto on --dry-run` previews all tracked global Skills as the scope. Confirm `auto on` to clear source/name selections and unaudited exceptions. It keeps the active shared schedule or defaults to hourly. `auto on --interval 6h` also changes the interval for scheduled Rules. `auto off` leaves scheduled Rules running.
- `aprefs skills pause <name>` skips manual and scheduled updates. `resume <name>` removes only that pause. A source pause, exclusion, audit finding or local edit can still prevent updates. Use advanced `sync --resume --source owner/repo` for a source pause and `sync --include --skill <name>` for an explicit exclusion.
- Missing audits and flagged audits both stop updates. Review the link in `info` or `check`. For local changes, save your edits before restoring the original files. Only accept a new baseline if you trust those files and are ready for an update to replace them.

All commands support `--json`. Exit code 3 means one or more updates were held for review. Code 1 indicates a failure and 2 indicates invalid arguments or missing confirmation.

### Two modes: read-only check vs. authorized auto-sync

- **Read-only check mode** (`aprefs apply owner/repo --with-skills`): backward-compatible monitoring only. Runs `skills check -g --source owner/repo --json` and tracks local baselines without modifying skills.
- **Audit-gated auto-sync mode** (`aprefs skills sync`, `aprefs skills sync --enable`, or `aprefs apply owner/repo --auto-sync --with-skills --skills-sync`): requires explicit user confirmation (or `--yes`). Can run independently without configuring Rules, or alongside Rules on the shared OS scheduler.

### Expand automatic updates to all tracked global Skills

Plain `aprefs skills sync --enable` keeps saved selections. Preview the change with `aprefs skills sync --enable --all --dry-run`, then remove `--dry-run` and confirm. This clears saved source and name filters and revokes any previous permission to update without an audit. Existing pauses, exclusions and local baselines remain in effect. Newly managed Skills without a baseline use their current files as the starting point.

`--all` requires `--enable` and conflicts with `--source`, `--skill`, `--allow-unaudited` and `--accept-baseline`. The shared schedule defaults to hourly. Pass `--interval` to set a different frequency.

### Security audit gate and upstream CLI boundaries

Upstream `skills update --json` requires `-y`, which bypasses even critical `skills.sh` audit findings in `vercel-labs/skills`, and `skills` fails open when audit requests fail or telemetry is disabled. To close this gap without reimplementing a package manager:

1. **Pre-update audit gate:** Before invoking `skills update -g <name>`, `aprefs` queries GitHub repository visibility and `skills.sh` security audit endpoints directly (`fail-closed`). High-risk findings (`high`, `critical`, `fail`, or Socket `alerts > 0`) **always pause the update** (`audit_blocked`)—neither `--yes` nor `--allow-unaudited` can bypass them. Medium-risk advisories (`medium`/`warn` without `fail` or Socket alerts) surface a warning with the `skills.sh` review URL while allowing updates to proceed.
2. **Unverified or private sources:** When `skills.sh` is unreachable, has no audit record, or does not index a private/non-GitHub repository, updates pause by default (`audit_unverified`). After manual review, you can opt in with `--allow-unaudited` (which still never bypasses flagged findings).
3. **Local modification protection:** Because `skills` does not track content hashes for global skills, `aprefs` maintains per-skill SHA-256 tree baselines. When the baseline differs after an external GitHub install, managed sync checks the saved source and path, the lock entry and the complete GitHub tree at the installed commit. The directory ID and every regular file must match. Missing or extra files, symlinks, truncated trees and verification errors keep the update paused. A match refreshes the baseline during sync and the usual update audit still applies. `skills check` previews this without saving. Offline `status` and `info` can still show a mismatch until sync runs. Save genuine local edits before explicitly accepting a new baseline.
4. **Backups, auto-recovery, and rollback:** Before updating a skill, `aprefs` snapshots the skill directory under `~/.aprefs/skill-backups/` along with its `.skill-lock.json` entry. If `skills update` fails mid-way, `aprefs` automatically restores the pre-update snapshot. You can also roll back explicitly with `aprefs skills rollback [skill...]`. During normal sync, `aprefs` delegates all writes to the official `skills` CLI so `npx skills list`, `check`, `update`, and `remove` stay fully compatible.
5. **Strict scope:** `aprefs` never passes `--discover` or `--prune` to `skills update`, never auto-installs newly added upstream skills, never auto-deletes local skills, and never executes upstream repository scripts.

### Cross-machine restore

Export a portable manifest on one machine and restore it on another:

```sh
aprefs skills export --out skills.json
# On another machine:
aprefs skills restore skills.json --dry-run
aprefs skills restore skills.json --yes
```

Exported manifests include only reproducible source metadata, skill selections, ref/commit/hash info, and target agent IDs—never absolute paths, tokens, caches, or runtime state. Machine-local path skills are skipped during export.

## Troubleshooting

- **Conflict:** run `aprefs diff`, copy out any local edits you want to keep, then run `aprefs restore` or fix only the conflicting section. Repair malformed or duplicate markers manually after backing up the file. If a target file was deleted, outside edits made since the last backup cannot be recovered.
- **Offline or rate-limited:** retry later, and check `gh auth status`, repository permissions, and `--ref`. `status` works offline. A source failure never replaces targets from a stale cache.
- **Interrupted write:** rerun the interrupted command. State records before/after digests and reconciles completed renames automatically. If neither digest matches, preserve the current file and inspect `~/.aprefs/backups`, `~/.aprefs/originals`, and `~/.aprefs/state.json` before manual recovery. Snapshots are content-addressed by SHA-256 and kept until you remove them after uninstall.
- **Permission or symlink warnings:** move targets to writable, non-symlinked paths. Never run with `sudo`. The symlink check also rejects broken links and symlinked parent directories. Guard `~/.aprefs` backups with the same care as your original config files.
