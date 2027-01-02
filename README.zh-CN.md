# aprefs

**一份偏好，随你到每台机器。**

无论换用哪款编程助手、在哪台机器上工作，都能沿用自己熟悉的工作方式。每台机器设置一次，后续同步交给 aprefs。

[English](README.md) · [命令参考](docs/cli.md) · [安装与排错](docs/guide.md) · [安全说明](SECURITY.md)

- **一处维护** — 用[普通 Markdown](examples/rules/global.md) 编写全局规则，无需额外编写 aprefs 配置文件。
- **跨工具使用** — 支持 Claude Code、Codex、Antigravity、Gemini CLI、OpenCode、GitHub Copilot CLI、Windsurf、DeepSeek Harness 和 Qoder，各自保留本地笔记，项目指令不受影响；共享同一全局文件（如 Antigravity 与 Gemini CLI 共用 `~/.gemini/GEMINI.md`）时自动去重写入、备份与卸载。
- **自动同步** — 按需开启系统定时任务，默认每小时更新一次。无需常驻进程、注册 aprefs 账号或自建服务。
- **冲突保护** — 如果你手动修改了某个工具的托管区块，aprefs 会暂停更新该工具，其他工具仍可正常同步。

## 快速开始

使用 Node.js 18 或更新版本，先预览示例规则。预览不会修改配置。

```sh
npx aprefs apply samanhappy/aprefs --path examples/rules/global.md --all --dry-run
```

在可信的 GitHub 仓库中创建 `rules/global.md` 或 `RULES.md`，将下方的 `owner/repo` 替换为仓库名，在每台机器上执行一次。

```sh
npx aprefs apply owner/repo --auto-sync
```

确认前请检查规则正文和目标路径。确认后，aprefs 会写入**真实的全局指令文件**，并自动应用该来源后续的变更。如果想逐次审阅，请省略 `--auto-sync`，每次先用 `diff` 查看差异，再运行 `sync`。也可以用 `--ref <sha>` 固定到某个提交。只想体验时，可参考[隔离试用指南](docs/guide.md#isolated-evaluation)。

经常使用时，可运行 `npm install -g aprefs` 全局安装，之后直接使用 `aprefs`。定时任务使用独立保存的原生程序，不会自行升级。如需从源码构建，请使用 Go 1.27.5 或更新版本，在仓库根目录运行 `go build -o aprefs ./cmd/aprefs`。

## 日常使用

```sh
npx aprefs status
npx aprefs diff
npx aprefs sync
npx aprefs doctor
```

`status` 只检查本机文件，必要时请重启编程助手并核实规则是否加载。默认只管理标记区块。如需接管整个文件，请在首次应用时指定 `--whole-file`。

**恢复规则** — 先另存需要保留的本地修改，再用 `npx aprefs restore --agent codex` 单独修复 Codex。需要回退到上一版时用 `rollback`，解除托管时用 `uninstall`。这些操作在修改文件时会关闭自动同步。如果系统任务清理失败，可用 `npx aprefs sync --disable` 重试清理。

**自动同步与跨机器恢复 Skills** — 兼容已有 `npx skills` 全局安装，支持多来源、部分安装、安全审计门禁、本地修改保护、更新前备份与回滚，以及可移植清单导出与恢复（可独立于 Rules 使用，也可与 Rules 组合）：

```sh
npx aprefs skills list
npx aprefs skills sync --dry-run
npx aprefs skills sync --enable
npx aprefs skills export --out skills.json
npx aprefs skills restore skills.json --dry-run
```

运行 `aprefs skills sync --enable --all` 可清除已保存的来源和名称限制，对所有受追踪的全局 Skills 强制执行安全审计。已有的暂停、排除设置和本地修改基线会保留。

在 `apply` 上使用 `--with-skills` 默认保持只读检查以向后兼容；如需授权自动更新，请显式使用 `--with-skills --skills-sync` 或运行 `aprefs skills sync --enable`。参见 [Skills 同步、安全审计与恢复](docs/guide.md#skills)。

如果定时任务的 PATH 中找不到 Node.js，aprefs 还会在已记录的 skills 可执行文件所在目录查找（例如 NVM 安装目录）。

## 支持的 Agent

| Agent | `--agent` 名称（别名） | 全局规则路径 | 环境变量覆盖 |
| --- | --- | --- | --- |
| [Claude Code](https://code.claude.com/docs/en/memory) | `claude-code` (`claude`) | `~/.claude/CLAUDE.md` | `CLAUDE_CONFIG_DIR` |
| [Codex](https://developers.openai.com/codex/guides/agents-md/) | `codex` | `~/.codex/AGENTS.md` | `CODEX_HOME` |
| [Antigravity](https://antigravity.google/docs/rules/) | `antigravity` (`agy`) | `~/.gemini/GEMINI.md` | — |
| [Gemini CLI](https://geminicli.com/docs/cli/gemini-md/) | `gemini-cli` (`gemini`) | `~/.gemini/GEMINI.md` | `GEMINI_CLI_HOME`（`<dir>/.gemini`） |
| [OpenCode](https://opencode.ai/docs/rules/) | `opencode` (`open-code`) | `~/.config/opencode/AGENTS.md` | `OPENCODE_CONFIG_DIR`、`XDG_CONFIG_HOME` |
| [GitHub Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-custom-instructions) | `copilot-cli` (`copilot`, `github-copilot`, `github-copilot-cli`) | `~/.copilot/copilot-instructions.md` | `COPILOT_HOME` |
| [Windsurf](https://docs.windsurf.com/windsurf/cascade/memories) | `windsurf` | `~/.codeium/windsurf/memories/global_rules.md` | — |
| [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness/blob/master/packages/context/agent-instructions/README.md) | `deepseek-harness` (`dsh`, `deepseek`) | `~/.dsh/AGENTS.md` | `DSH_HOME` |
| [Qoder](https://docs.qoder.com/) | `qoder` (`qoder-cli`, `qodercli`) | `~/.qoder/AGENTS.md` | `QODER_CONFIG_DIR` |

共享路径处理、隐式回退、长度限制、验证状态以及暂缓支持的工具（如 Cursor）说明，请参见 [Agent 兼容性](docs/guide.md#agent-compatibility)。

[贡献指南](CONTRIBUTING.md) · [MIT](LICENSE)
