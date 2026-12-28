# Installation and troubleshooting

## Isolated evaluation

Install Go matching `go.mod`, then run from the repository root on macOS or Linux. Build before changing `HOME`. The subshell leaves your real configuration untouched. Do **not** enable a scheduler inside a temporary home—OS registrations belong to the logged-in user.

```sh
go build -o aprefs ./cmd/aprefs
(
  export HOME="$(mktemp -d)"
  unset CODEX_HOME CLAUDE_CONFIG_DIR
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

| Agent | Target | Discovery and caveats |
| --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/memory) | `~/.claude/CLAUDE.md` | Detected via `claude` or config directory. Honors absolute `CLAUDE_CONFIG_DIR`. User rules, existing imports, organization instructions, and memory remain separate. |
| [Codex](https://developers.openai.com/codex/guides/agents-md/) | `~/.codex/AGENTS.md` | Detected via `codex` or config directory. Honors absolute `CODEX_HOME`. A nonempty `AGENTS.override.md` takes priority; review it manually (`aprefs` never edits it). Project fallback names are not global destinations. |
| [Antigravity](https://antigravity.google/docs/rules/) | `~/.gemini/GEMINI.md` | Detected via `agy` or Antigravity-specific directories. CLI and IDE share documented global paths; pass `--agent agy` if auto-detection misses an IDE install. `AGENTS.md`, `config/GEMINI.md`, `config/AGENTS.md`, and `config/rules/*.md` may also apply; `aprefs` writes only one destination. |

Older installations targeting `~/.gemini/config/GEMINI.md` keep their recorded path. To migrate, review local notes, uninstall with the old paths available, then reapply to all desired agents. Check other Gemini clients that may also read the shared file.

Checked documentation and local version output for Claude Code 2.1.357, Codex 0.172.0, and `agy` 1.6.1. These checks do not guarantee prompt loading in every build or IDE—restart the agent and verify its effective instructions. Use dedicated absolute config directories, never a project root. Foreground commands refuse changed target paths; restore your original environment to uninstall or migrate.

## Automatic sync

`aprefs sync --enable --interval 30m --yes` copies the current binary to `~/.aprefs/bin/aprefs` (`.exe` on Windows). Valid intervals are 1–1439 whole minutes (default `1h`). Re-run `sync --enable` from a newer binary to upgrade the persistent copy; `aprefs sync --disable` removes both the task registration and the copied binary. A user-level lock prevents overlapping writes. Background runs are quiet and record their latest exit code in `~/.aprefs/logs/last-run.log`. The OS scheduler may defer or skip ticks during sleep with no catch-up guarantee.

- **macOS:** LaunchAgent `com.samanhappy.aprefs` in the logged-in GUI session. Inspect with `launchctl print gui/$(id -u)/com.samanhappy.aprefs`.
- **Linux:** user units `aprefs-sync.timer` and `aprefs-sync.service` under `~/.config/systemd/user` (up to 30 seconds jitter). Inspect with `systemctl --user list-timers aprefs-sync.timer`. Requires an active user systemd manager and default config search path.
- **Windows:** limited interactive Task Scheduler task `com.samanhappy.aprefs`. Inspect with `schtasks /Query /TN com.samanhappy.aprefs /V /FO LIST`.

Next-run formatting depends on the OS scheduler and locale (`systemd` may report monotonic time). Scheduler generation and registration transitions are tested with a mock command runner rather than live OS tasks; verify real registration, wake, and removal in a disposable account on each OS before release.

Scheduled processes may not inherit your interactive shell `PATH`, Node.js, GitHub tokens, or an unlocked keychain. Agent paths are recorded on first `apply`. Ensure private repository access and optional tools are available in the user session—never embed tokens in task definitions. If scheduler setup fails, already-written rules remain intact; fix the scheduler, run `sync --disable` to clear any pending cleanup before enabling again, and use manual `sync` in the meantime.

## Skills

Install the official [Skills CLI](https://github.com/vercel-labs/skills) separately (`npm install -g skills@1.12.2`, Node >=22.20) in a stable location on `PATH`. `aprefs` accepts stable 1.12.x patches starting at 1.12.2 and runs `skills check -g --source owner/repo --json`, accepting only matching global rows. Because the global CLI report does not guarantee detection of local edits, `aprefs` records the first observed canonical `~/.agents/skills/<name>` tree as its local baseline (later changes include legitimate manual upgrades). Legacy copies, symlinks, alternative layouts, and Windows batch-only launchers may not be verifiable. `aprefs` never scans projects or edits `.skill-lock.json`.

After a manual upgrade, inspect the affected local files before running `aprefs sync --skills-only --accept-baseline`. This resets the comparison point for **all checked Skills** from the selected repository, including any intentional local edits. No new baseline is saved for an invalid or incomplete report. This does not install anything or approve an upstream audit.

Updates remain manual: review findings and run the upstream `skills` CLI interactively. Non-interactive machine-readable updates require `--yes`, which can approve critical audit findings, so `aprefs` never passes approval, audit bypass, discovery, or pruning flags. A failed Skills check is reported separately; rule sync continues to work without Node.js.

## Troubleshooting

- **Conflict:** run `aprefs diff`, copy out any local edits you want to keep, then run `aprefs restore` or fix only the conflicting section. Repair malformed or duplicate markers manually after backing up the file. If a target file was deleted, outside edits made since the last backup cannot be recovered.
- **Offline or rate-limited:** retry later, and check `gh auth status`, repository permissions, and `--ref`. `status` works offline. A source failure never replaces targets from a stale cache.
- **Interrupted write:** rerun the interrupted command. State records before/after digests and reconciles completed renames automatically. If neither digest matches, preserve the current file and inspect `~/.aprefs/backups`, `~/.aprefs/originals`, and `~/.aprefs/state.json` before manual recovery. Snapshots are content-addressed by SHA-256 and kept until you remove them after uninstall.
- **Permission or symlink warnings:** move targets to writable, non-symlinked paths. Never run with `sudo`. The symlink check also rejects broken links and symlinked parent directories. Guard `~/.aprefs` backups with the same care as your original config files.
