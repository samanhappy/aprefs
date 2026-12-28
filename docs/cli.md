# Command reference

`aprefs --help`, `aprefs --version` and `aprefs COMMAND --help` work offline. Output is uncolored, including when `NO_COLOR` is set. Use `--json` for one report object (PascalCase keys; inspect `Agents[].Action`, `Error`, `LastError`, `AutoSync`, `Skills`, `Notes`). JSON never prompts. `--dry-run` previews mutating commands without creating configuration, locks, tasks or Skills checks. `-y` / `--yes` explicitly authorizes a write in a noninteractive session; it does not override sync conflicts.

| Exit | Meaning |
| --- | --- |
| 0 | Completed or successful preview; a diff may be nonempty |
| 1 | Source, state, I/O, lock or integration error; other operations may have succeeded |
| 2 | Usage or authorization required |
| 3 | Blocked target, including drift, unsafe paths or malformed markers |

## apply SOURCE

- Use `./file.md`, `./directory`, `owner/repo` or `https://github.com/owner/repo`. Use an explicit local prefix or full URL when ambiguous. A directory or repository searches `rules/global.md`, then `RULES.md`. Never implicitly adopts `AGENTS.md`. `--path relative/file.md` overrides discovery. `--ref branch-or-tag-or-sha` is GitHub-only; default HEAD. Private repository access: `GH_TOKEN`, `GITHUB_TOKEN`, then `gh auth token` for github.com. No token in state.
- Global only (`-g`, `--global`). First apply detects agents; repeat `--agent claude-code` (alias `claude`), `--agent codex`, `--agent antigravity` (alias `agy`) or use `--all`. Selection adds to the managed set. Reapplying refreshes existing targets too. A source switch replaces the source for **all** targets and keeps the timer; reauthorize Skills separately. Uninstall first to narrow the set or change ownership modes.
- Default: append a managed section delimited by `<!-- aprefs:managed:start -->` and `<!-- aprefs:managed:end -->`. `--whole-file` replaces the entire file on adoption. Existing whole-file ownership persists on refresh.
- `--auto-sync [--interval 30m]` registers the native timer. An interval alone never enables scheduling. `--with-skills` enables check-only mode for GitHub sources. Review the source before confirming, especially when following a moving branch.

## sync

`sync` runs once, including when scheduling is off. Use `--rules-only` or `--skills-only` for a single integration. `sync --enable [--interval 1h]` and `sync --disable` change registration instead of fetching. See [automatic sync](guide.md#automatic-sync).

## Inspect

`status` compares managed hashes locally and checks scheduler registration. `doctor` adds discovery, competing files, cache checks and a source probe. `diff [--agent codex]` fetches the candidate and shows a unified diff of the managed part, not surrounding notes. Do not share private diffs. Status revision identifies the source snapshot, not proof of successful installation on all targets. Check per-target status and last error.

## Recover

`restore` stops scheduling and backs up current files. For modified or missing targets it restores the last managed snapshot; for clean targets it uses the previous managed snapshot if available. This affects **all** managed agents. Review `restore --dry-run` first. Restore does not roll back the upstream repository; the next sync follows it again.

`uninstall` refuses unresolved conflicts. `restore --original` explicitly discards managed edits after backup. Both disable auto-sync, remove sections (preserving surrounding notes), restore original whole files or remove files created by aprefs if empty after removal. Local archives remain. Remove the npm launcher separately with `npm uninstall -g aprefs` if installed.
