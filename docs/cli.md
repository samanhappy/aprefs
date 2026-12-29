# Command reference

`aprefs --help`, `aprefs --version`, and `aprefs COMMAND --help` work offline. Output is uncolored, including when `NO_COLOR` is set.

- `--json`: emit a single JSON report object (PascalCase keys; inspect `Agents[].Action`, `Error`, `LastError`, `AutoSync`, `Skills`, and `Notes`). Never prompts for confirmation.
- `--dry-run`: preview mutating commands without creating state, locks, scheduled tasks, or Skills checks.
- `-y`, `--yes`: authorize writes in non-interactive sessions. Sync and rollback still refuse local conflicts. Explicit recovery commands can replace edits.

| Exit | Meaning |
| --- | --- |
| `0` | Completed or successful preview (a diff may be nonempty) |
| `1` | Source, state, I/O, lock, or integration error (other operations may have succeeded) |
| `2` | Usage error or confirmation required |
| `3` | Blocked target (local edits, missing target, unsafe path, or malformed markers) |

## `apply <source>`

Adopt a rule source for global agent instructions or switch an existing source. Interactive confirmation shows the fetched Markdown once for all targets. The same snapshot is used for the write. Use `apply --dry-run` for a preview or `apply --dry-run --json` for the `Preview` field. Treat previews as private. Normal unattended output omits the body.

- **Source formats:** `./file.md`, `./directory`, `owner/repo`, or `https://github.com/owner/repo`. Use an explicit `./` prefix or full URL if a local path matches `owner/repo`.
- **Rule discovery:** directories and repositories check `rules/global.md`, then `RULES.md` (never `AGENTS.md`). Override with `--path <relative/file.md>`.
- **GitHub options & auth:** `--ref <branch|tag|sha>` selects a GitHub revision (defaults to `HEAD`). Private repos read `GH_TOKEN`, `GITHUB_TOKEN`, then `gh auth token` for `github.com`. Tokens are never written to state.
- **Target selection:** global scope only (`-g`, `--global`). First `apply` detects installed agents; repeat `--agent` with `claude-code` (`claude`), `codex`, `antigravity` (`agy`), `gemini-cli` (`gemini`), `opencode` (`open-code`), `copilot-cli` (`copilot`, `github-copilot`, `github-copilot-cli`), `windsurf`, `deepseek-harness` (`dsh`, `deepseek`), or `qoder` (`qoder-cli`, `qodercli`), or pass `--all`. Selection adds to the managed set, and re-running `apply` refreshes existing targets too. When multiple selected agents share one file (for example, `antigravity` and `gemini-cli` on `~/.gemini/GEMINI.md`), `aprefs` writes, backs up, and removes the shared file once while tracking all owning agents.
- **Switching sources:** applying a different source replaces it for **all** managed targets and keeps the existing timer; re-enable Skills separately if needed. Uninstall first to narrow the managed set or change ownership mode.
- **Ownership mode:** by default, `aprefs` appends a section bounded by `<!-- aprefs:managed:start -->` and `<!-- aprefs:managed:end -->`. Pass `--whole-file` on first `apply` to replace the entire file (whole-file ownership persists on refresh).
- **Scheduling & Skills:** `--auto-sync [--interval 30m]` registers the native user timer (`--interval` requires `--auto-sync`). `--with-skills` enables read-only Skills monitoring for GitHub sources; add `--skills-sync` to explicitly authorize audit-gated automatic Skills updates; pass `--with-skills=false` to turn it off. Review upstream rules before confirming, especially when tracking a moving branch.

## `skills`

Manage globally installed [Skills](https://github.com/vercel-labs/skills) independently of or alongside Rules. All subcommands support `--json`.

- `aprefs skills list [--source <src>] [--skill <name>] [--agent <agent>]`: discover global `npx skills` installations, their sources, agent links, policy (`managed`, `paused`, `excluded`, `unmanaged`, `untracked`, `local`), and local modification status.
- `aprefs skills sync [--dry-run] [--yes] [--source <src>] [--skill <name>] [--accept-baseline] [--allow-unaudited]`: check each source independently, verify security audits via `skills.sh` before updating, create pre-update snapshots, and update only clean, verified skills via the official `skills` CLI. Flagged security findings and local edits always pause updates (exit `3`).
- `aprefs skills sync --enable [--interval 1h] [--source <src>] [--skill <name>] [--allow-unaudited] [--yes]`: explicitly authorize automatic Skills updates and install/refresh the shared native user task.
- `aprefs skills sync --disable`: disable automatic Skills updates (unregisters the OS task if Rules are not configured; keeps the OS task active if Rules auto-sync is enabled).
- `aprefs skills sync --pause|--resume|--exclude|--include --source <src>|--skill <name>`: selectively pause, resume, exclude, or re-include sources or individual skills.
- `aprefs skills rollback [skill...] [--dry-run] [--yes]`: restore selected skills (or all skills with a backup) to their pre-update snapshots and pause Skills auto-sync.
- `aprefs skills export [--out <file>] [--source <src>] [--skill <name>]`: emit a portable Skills manifest JSON (to stdout or `--out`), excluding absolute paths, credentials, caches, runtime state, and machine-local path skills.
- `aprefs skills restore <file> [--dry-run] [--yes] [--source <src>] [--skill <name>] [--agent <agent>] [--allow-unaudited]`: preview or restore Skills on another machine via `skills add -g`, skipping already-installed skills and enforcing the security audit gate.

## `sync`

- `aprefs sync`: run one sync pass, even when scheduling is off.
- `--rules-only` / `--skills-only`: run only rule synchronization or only the Skills check.
- `aprefs sync --skills-only --accept-baseline`: explicitly trust the local files for every checked Skill from this source after a manual upgrade. Requires confirmation or `--yes`. Never available in background mode.
- `aprefs sync --enable [--interval 1h]` / `aprefs sync --disable`: install, update, or remove the native user task without fetching rules (`--interval` requires `--enable`). See [automatic sync](guide.md#automatic-sync).

## `status`, `doctor`, and `diff`

- `status`: compare managed hashes locally and check scheduler registration without network access.
- `doctor`: run `status` checks plus agent discovery, competing instruction files, local cache/backup integrity, and a live source probe.
- `diff [--agent codex]`: fetch the candidate source and print a unified diff of the managed content only (surrounding notes are excluded). Avoid sharing diffs from private repositories.

The revision shown by `status` identifies the fetched source snapshot; it does not guarantee every target is up to date. Always check per-target actions and `LastError`.

## Recovery and removal

- `restore [--agent codex]` repairs missing or locally edited targets from the last applied snapshot. Clean targets are untouched.
- `rollback [--agent codex]` reverts clean targets to their previous managed snapshot, if available. Local edits block rollback. Repeating the command does not toggle versions.
- `uninstall` removes all managed sections and refuses unresolved conflicts.
- `restore --original` removes all managed sections even when edited. It cannot be combined with `--agent`.

Use `--dry-run` first. Save any local edits you want to keep. The agent filter can be repeated. A repair or rollback with no work leaves the scheduler alone. Otherwise recovery disables automatic sync for **all** targets. A subsequent manual sync follows the active source again.

Removal keeps surrounding notes, restores whole files to their pre-installation contents, and deletes files created by aprefs if empty after removal. Backups remain under `~/.aprefs/`. Remove the npm launcher separately with `npm uninstall -g aprefs` if installed.

Automatic sync is revoked in state before OS cleanup. If cleanup fails, recovery can still finish with exit 1. Retry `aprefs sync --disable` once the scheduler is accessible, even after uninstall.
