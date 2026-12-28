# aprefs

**Your agent preferences, everywhere.**

Keep your AI coding preferences in sync across agents and machines. Set it up once on each machine, and let aprefs handle the rest.

[简体中文](README.zh-CN.md) · [CLI](docs/cli.md) · [Setup and troubleshooting](docs/guide.md) · [Security](SECURITY.md)

- **One source of truth** — Write your global rules in [plain Markdown](examples/rules/global.md). No aprefs configuration file required.
- **Cross-agent** — Share rules across Claude Code, Codex, and Antigravity while keeping local notes and project instructions separate.
- **Automatic sync** — Opt in to hourly updates using your operating system’s scheduler. No daemon, account with aprefs, or hosted service required.
- **Conflict protection** — Local changes inside a managed section pause updates for that agent. The others can keep syncing.

## Get started

The npm package is not published yet. Build from the repository root with Go 1.27.5 or later and preview the example without changing any files.

```sh
go build -o aprefs ./cmd/aprefs
./aprefs apply ./examples --all --dry-run
```

Put your own rules in `rules/global.md` or `RULES.md` in a trusted GitHub repository. Replace `owner/repo` below and run this on each machine.

```sh
./aprefs apply owner/repo --auto-sync
```

Review the incoming rules and target paths before confirming. This writes to your **real global instructions** and authorizes future changes from the source. To review each revision yourself, omit `--auto-sync` and use `diff` before `sync`. To pin a commit, add `--ref <sha>`. For a safe local trial, see [isolated evaluation](docs/guide.md#isolated-evaluation).

Public rules need neither Node.js nor Git. The scheduler runs a persistent copy of the native binary. It never upgrades itself. After npm publication, the equivalent command will be `npx aprefs apply owner/repo --auto-sync`.

## Day-to-day use

```sh
./aprefs status
./aprefs diff
./aprefs sync
./aprefs doctor
```

`status` checks local files. Restart the agent if necessary and verify that it loaded the rules. By default, aprefs writes only a marked section. Use `--whole-file` at first adoption only if you want it to manage the entire file.

**Recover a file.** Save local edits you want to keep, then run `./aprefs restore --agent codex` to repair just Codex. Use `rollback` to return to the previous snapshot or `uninstall` to remove managed rules. These operations disable automatic sync when they change files. A failed scheduler cleanup can be retried with `./aprefs sync --disable`.

**Check Skills.** Add `--with-skills` to a GitHub apply to monitor installed global [Skills](https://github.com/vercel-labs/skills) from the same repository. Checks require a compatible Skills CLI. Updates stay manual so you can review audit findings. See [Skills compatibility and baselines](docs/guide.md#skills).

[Contributing](CONTRIBUTING.md) · [MIT](LICENSE)
