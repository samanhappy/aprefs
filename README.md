# aprefs

**Your agent preferences, everywhere.**

Keep one Markdown file in sync across Claude Code, Codex, and Antigravity on every machine. Keep your own local notes around the managed section, and optionally check global Skills ([`vercel-labs/skills`](https://github.com/vercel-labs/skills)) from the same GitHub repository without granting unattended update approval.

[简体中文](README.zh-CN.md) · [CLI](docs/cli.md) · [Setup and troubleshooting](docs/guide.md) · [Security](SECURITY.md)

## Try it now

Not published to npm yet. Build with Go 1.27.5 or later from the repository root:

```sh
go build -o aprefs ./cmd/aprefs
./aprefs apply ./examples --all --dry-run
./aprefs apply ./examples --agent codex
./aprefs status
```

The first `apply` previews changes only; the second `apply` prompts for confirmation before writing to your **real global configuration**. For an isolated trial, see the [isolated evaluation guide](docs/guide.md#isolated-evaluation). The standalone binary requires neither Node.js nor Git for public rules.

## Across machines

Put [your preferences](examples/rules/global.md) in `rules/global.md` or `RULES.md` in a GitHub repository you trust, then run on each machine (replacing `owner/repo` with your repository):

```sh
./aprefs apply owner/repo --auto-sync --with-skills
```

After npm publication, the equivalent will be `npx aprefs apply owner/repo --auto-sync --with-skills` or `npm install -g aprefs`.

- **Manual or scheduled:** omit `--auto-sync` for manual sync only. Enabling `--auto-sync` registers a native user task that runs a persistent local copy of the binary—no daemon, no `npx` cache dependency, and no automatic binary upgrades.
- **Trust boundary:** instructions can influence future agent actions. Review upstream changes before accepting, and use `--ref <commit>` to pin a revision instead of following a moving branch.
- **One-way and reversible:** GitHub or local Markdown → global instruction files, with no uploads, project edits, memory sync, or telemetry. By default only a marked section is managed so your surrounding notes stay untouched; pass `--whole-file` to manage the entire file.
- **Conflict-aware:** missing files and local edits inside a managed section block that target—even when the upstream revision has not changed—while healthy targets can still sync.
- **Skills are check-only:** omit `--with-skills` unless you have global `skills@1.12.2` installed (pass `--with-skills=false` later to turn it off). Because non-interactive JSON updates in Skills 1.12.2 require `--yes`, which can approve critical audit findings, `aprefs` only checks status and never installs, modifies, or removes Skills. See [Skills compatibility](docs/guide.md#skills).

## Day-to-day commands

```sh
./aprefs diff
./aprefs sync
./aprefs doctor
./aprefs restore --dry-run
./aprefs uninstall
```

If a conflict is reported, run `diff` and copy out any local edits you want to keep before confirming `restore`. `restore` disables the timer; `uninstall` refuses unresolved conflicts and removes `aprefs` integrations without deleting backups or independently installed tools. `status` inspects filesystem state and does not guarantee an agent has loaded the file.

[Contributing](CONTRIBUTING.md) · [MIT](LICENSE)
