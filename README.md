# aprefs

**Your agent preferences, everywhere.**

Keep one Markdown file in sync with Claude Code, Codex and Antigravity on each machine. Edit your own notes around the managed section. Check installed global Skills from the same GitHub repository without granting unattended update approval.

[简体中文](README.zh-CN.md) · [CLI](docs/cli.md) · [Setup and troubleshooting](docs/guide.md) · [Security](SECURITY.md)

## Try it now

Build with Go 1.27.5 or later. No npm publication yet. From the repository root:

```sh
go build -o aprefs ./cmd/aprefs
./aprefs apply ./examples --all --dry-run
./aprefs apply ./examples --agent codex
./aprefs status
```

The second apply asks before writing to your **real global configuration**. For an isolated trial, see the [guide](docs/guide.md). The standalone executable needs neither Node nor Git for public rules.

## Across machines

Put [your preferences](examples/rules/global.md) in `rules/global.md` or `RULES.md` in a repository you trust. Repeat the following on each machine, replacing `owner/repo` with your repository:

```sh
./aprefs apply owner/repo --auto-sync --with-skills
```

After npm publication the equivalent will be `npx aprefs apply owner/repo --auto-sync --with-skills` or `npm install -g aprefs`. Omit `--with-skills` unless you have the supported global Skills CLI. Omit `--auto-sync` for manual sync only. New source instructions can influence future agent actions; review upstream before accepting. Use `--ref` with a commit to pin a revision.

- **One way:** GitHub or local Markdown → global instruction files. No uploads, project edits, memory sync, or aprefs telemetry.
- **Reversible:** by default only a marked section is managed. Existing text stays outside. `--whole-file` explicitly takes over a complete file.
- **Conflict aware:** missing files and local edits inside a section stop that target, even at an unchanged revision. Other healthy targets can still sync.
- **No daemon:** an optional user task runs a stable copy of the native binary, not npx. No automatic binary upgrades.
- **Skills are check-only:** Skills 1.12.2 requires `--yes` for JSON updates, which can accept critical audit findings. aprefs never installs, changes or removes Skills. See [compatibility](docs/guide.md#skills).

```sh
./aprefs diff
./aprefs sync
./aprefs doctor
./aprefs restore --dry-run
./aprefs uninstall
```

If you see a conflict, copy out edits you want to keep before confirming `restore`. Restore disables the timer; uninstall removes integrations, not backups or independently installed tools. Status reports filesystem state, not what an agent has loaded.

[Contributing](CONTRIBUTING.md) · [MIT](LICENSE)
