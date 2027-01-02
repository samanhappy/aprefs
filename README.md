# aprefs

**Your agent preferences, everywhere.**

Keep your AI coding preferences in sync across agents and machines. Set it up once on each machine, and let aprefs handle the rest.

[简体中文](README.zh-CN.md) · [CLI](docs/cli.md) · [Setup and troubleshooting](docs/guide.md) · [Security](SECURITY.md)

- **One source of truth** — Write your global rules in [plain Markdown](examples/rules/global.md). No aprefs configuration file required.
- **Cross-agent** — Share rules across Claude Code, Codex, Antigravity, Gemini CLI, OpenCode, GitHub Copilot CLI, Windsurf, DeepSeek Harness, and Qoder while keeping local notes and project instructions separate. Shared target files (such as `~/.gemini/GEMINI.md` for Antigravity and Gemini CLI) are deduplicated automatically.
- **Automatic sync** — Opt in to hourly updates using your operating system’s scheduler. No daemon, account with aprefs, or hosted service required.
- **Conflict protection** — Local changes inside a managed section pause updates for that agent. The others can keep syncing.

## Get started

Run with Node.js 18 or later. Preview the example rules without changing any files.

```sh
npx aprefs apply samanhappy/aprefs --path examples/rules/global.md --all --dry-run
```

Put your own rules in `rules/global.md` or `RULES.md` in a trusted GitHub repository. Replace `owner/repo` below and run this on each machine.

```sh
npx aprefs apply owner/repo --auto-sync
```

Review the incoming rules and target paths before confirming. This writes to your **real global instructions** and authorizes future changes from the source. To review each revision yourself, omit `--auto-sync` and use `diff` before `sync`. To pin a commit, add `--ref <sha>`. For a safe local trial, see [isolated evaluation](docs/guide.md#isolated-evaluation).

For frequent use, install globally with `npm install -g aprefs` and run `aprefs` directly. The scheduler runs a persistent copy of the native binary. It never upgrades itself. To build from source, use Go 1.27.5 or later and run `go build -o aprefs ./cmd/aprefs` from the repository root.

## Day-to-day use

```sh
npx aprefs status
npx aprefs diff
npx aprefs sync
npx aprefs doctor
```

`status` checks local files. Restart the agent if necessary and verify that it loaded the rules. By default, aprefs writes only a marked section. Use `--whole-file` at first adoption only if you want it to manage the entire file.

**Recover a file.** Save local edits you want to keep, then run `npx aprefs restore --agent codex` to repair just Codex. Use `rollback` to return to the previous snapshot or `uninstall` to remove managed rules. These operations disable automatic sync when they change files. A failed scheduler cleanup can be retried with `npx aprefs sync --disable`.

**Manage global [Skills](https://github.com/vercel-labs/skills).** Install the official Skills CLI first. Replace `hyperframes` with a name from `aprefs skills list`.

```sh
aprefs skills status              # Local changes and saved results
aprefs skills check               # Live preview without writing
aprefs skills update hyperframes  # Omit the name for all eligible Skills
aprefs skills auto on             # Authorize automatic updates
```

| Task | Command |
| --- | --- |
| Explain a blocked update | `aprefs skills info hyperframes` |
| Check one Skill online | `aprefs skills check hyperframes` |
| Show settings or stop automatic updates | `aprefs skills auto` / `aprefs skills auto off` |
| Enable all tracked Skills every six hours | `aprefs skills auto on --interval 6h` |
| Pause or resume one Skill | `aprefs skills pause hyperframes` / `aprefs skills resume hyperframes` |
| Roll back an update and stop automatic Skills updates | `aprefs skills rollback hyperframes` |
| Export or preview a restore | `aprefs skills export --out skills.json` / `aprefs skills restore skills.json --dry-run` |

Preview with `aprefs skills auto on --dry-run`. Confirming `auto on` clears saved selections and unaudited exceptions, preserves pauses, exclusions and local baselines, and uses the current shared interval or one hour. Changing the interval also affects scheduled Rules. Use `skills sync --enable` to retain saved selections.

If another tool updated a GitHub Skill, aprefs can verify its files against the installed commit. An exact match lets sync refresh the baseline. Local edits or unverifiable files keep the update paused.

`check` and `update` require audits and protect local edits. A missing audit pauses the update. Keep a copy of edits before resolving conflicts. `resume` only removes a per-Skill pause. See the [Skills guide](docs/guide.md#skills) for advanced scope, audit and restore options.

Adding `--with-skills` to `apply` keeps read-only monitoring by default; pass `--with-skills --skills-sync` or run `aprefs skills sync --enable` to explicitly authorize automatic updates. See [Skills sync, audit gate, and restore](docs/guide.md#skills).

If the scheduler cannot find Node.js on PATH, aprefs also looks beside the saved skills executable (for example, in an NVM installation).

## Supported agents

| Agent | CLI `--agent` (aliases) | Global target | Env override |
| --- | --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/memory) | `claude-code` (`claude`) | `~/.claude/CLAUDE.md` | `CLAUDE_CONFIG_DIR` |
| [Codex](https://developers.openai.com/codex/guides/agents-md/) | `codex` | `~/.codex/AGENTS.md` | `CODEX_HOME` |
| [Antigravity](https://antigravity.google/docs/rules/) | `antigravity` (`agy`) | `~/.gemini/GEMINI.md` | — |
| [Gemini CLI](https://geminicli.com/docs/cli/gemini-md/) | `gemini-cli` (`gemini`) | `~/.gemini/GEMINI.md` | `GEMINI_CLI_HOME` (`<dir>/.gemini`) |
| [OpenCode](https://opencode.ai/docs/rules/) | `opencode` (`open-code`) | `~/.config/opencode/AGENTS.md` | `OPENCODE_CONFIG_DIR`, `XDG_CONFIG_HOME` |
| [GitHub Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-custom-instructions) | `copilot-cli` (`copilot`, `github-copilot`, `github-copilot-cli`) | `~/.copilot/copilot-instructions.md` | `COPILOT_HOME` |
| [Windsurf](https://docs.windsurf.com/windsurf/cascade/memories) | `windsurf` | `~/.codeium/windsurf/memories/global_rules.md` | — |
| [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/context/agent-instructions/README.md) | `deepseek-harness` (`dsh`, `deepseek`) | `~/.dsh/AGENTS.md` | `DSH_HOME` |
| [Qoder](https://docs.qoder.com/) | `qoder` (`qoder-cli`, `qodercli`) | `~/.qoder/AGENTS.md` | `QODER_CONFIG_DIR` |

See [Agent compatibility](docs/guide.md#agent-compatibility) for shared paths, fallback precedence, size limits, verification status, and deferred tools (such as Cursor).

[Contributing](CONTRIBUTING.md) · [MIT](LICENSE)
