# Installation and troubleshooting

## Isolated evaluation

Install Go matching `go.mod`, then run from this checkout on macOS or Linux. Build before changing HOME. The subshell leaves your real environment intact. Do **not** enable a scheduler in a temporary home: OS registrations belong to the logged-in user.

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

On Windows build `go build -o aprefs.exe ./cmd/aprefs`; isolate `USERPROFILE` and unset custom homes in a temporary process. For standalone builds verify `SHA256SUMS` from a trusted build, rename the matching `standalone-<os>-<cpu>` to `aprefs` (`.exe` on Windows), and mark executable on Unix. The launcher requires Node 18+; use `--include=optional` when installing npm packages. No postinstall downloads.

## Agent compatibility

| Agent | Target | Discovery and caveats |
| --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/memory) | `~/.claude/CLAUDE.md` | `claude` or config directory. Honors absolute `CLAUDE_CONFIG_DIR`. User rules, existing imports, organization instructions and memory remain separate. |
| [Codex](https://developers.openai.com/codex/guides/agents-md/) | `~/.codex/AGENTS.md` | `codex` or config directory. Honors absolute `CODEX_HOME`. A nonempty `AGENTS.override.md` takes priority. Review manually; aprefs never edits it. Project fallback names are not global destinations. |
| [Antigravity](https://antigravity.google/docs/rules/) | `~/.gemini/config/GEMINI.md` | `agy` or Antigravity-specific directories. CLI and IDE share documented global options; use `--agent agy` if detection misses an IDE. `AGENTS.md`, `GEMINI.md`, `config/AGENTS.md`, and `config/rules/*.md` may also apply. Only one destination is written. |

Checked documentation and local version output for Claude Code 2.1.357, Codex 0.172.0 and agy 1.6.1. These checks do not establish prompt loading in every build or IDE. Restart the agent and inspect its effective instructions. Use dedicated absolute config directories, never a project root. Foreground commands refuse changed target paths; restore your original environment to uninstall or migrate.

## Automatic sync

`aprefs sync --enable --interval 30m --yes` copies this build to `~/.aprefs/bin/aprefs` (`.exe` on Windows). Use 1–1439 whole minutes, default one hour. Explicitly re-enable from a new binary to upgrade. `aprefs sync --disable` removes registration and copy. A user-level lock prevents overlapping writes. Background runs are quiet, with the latest exit in `~/.aprefs/logs/last-run.log`. The scheduler may defer or skip ticks during sleep. No catch-up guarantee.

- macOS: LaunchAgent `com.samanhappy.aprefs`, logged-in GUI session. Inspect with `launchctl print gui/$(id -u)/com.samanhappy.aprefs`.
- Linux: user `aprefs-sync.timer` and service under `~/.config/systemd/user`; up to 30 seconds jitter. Check `systemctl --user list-timers aprefs-sync.timer`. Requires a functioning user manager and default systemd config search path.
- Windows: limited interactive Task Scheduler task `com.samanhappy.aprefs`. Inspect with `schtasks /Query /TN com.samanhappy.aprefs /V /FO LIST`.

Next-run information depends on the scheduler and locale (systemd may report monotonic time). Scheduler generation and registration transitions are tested with a fake command runner, not live user tasks. Verify actual registration, wake and removal on each OS in a disposable account before release.

Scheduled processes may not inherit your shell PATH, Node, GitHub tokens or an unlocked keychain. Agent paths are recorded at adoption. Ensure private repo access and optional dependencies are available in the user session; never embed tokens in task definitions. If setup fails, rules already written remain available; fix the scheduler, retry enable or disable, and use manual `sync`.

## Skills

Install the official [Skills CLI](https://github.com/vercel-labs/skills) separately (`npm install -g skills@1.12.2`, Node >=22.20). Use a stable installation on PATH. aprefs verifies the version and invokes `skills check -g --source owner/repo --json`. Only matching global rows are accepted. The global CLI report does not guarantee detection of local edits, so the first observed canonical `~/.agents/skills/<name>` tree is the local baseline. Changes since then include legitimate manual upgrades. Legacy copies, symlinks, alternative layouts and Windows batch-only launchers may not be verifiable. No project scan or local lockfile edit by aprefs.

Updates remain manual: review findings and use the upstream CLI interactively. Machine-readable update requires explicit approval that can permit critical findings. aprefs never passes approval, audit bypass, discovery or pruning flags to Skills. A failed check is reported separately; rules still work without Node.

## Troubleshooting

- **Conflict:** use `diff`, copy out local edits, then `restore` or correct only the conflicting part. Repair malformed/duplicate markers manually after making a copy. A missing file cannot recover outside edits made since the last backup.
- **Offline or rate limited:** retry later, check `gh auth status`, repository permissions and reference. Status works offline. A source failure never triggers replacement from stale cache.
- **Interrupted:** rerun the interrupted operation. State records before/after digests and reconciles completed renames. If neither matches, preserve the current file and inspect `~/.aprefs/backups`, `originals` and `state.json` before manual recovery. Snapshots are addressed by SHA-256 and retained until you remove them after uninstall.
- **Permission or symlink warnings:** move to writable, non-symlinked paths. Never run with sudo. The symlink check also rejects broken links. Guard local archives like your original files.
