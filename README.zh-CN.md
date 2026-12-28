# aprefs

**一份偏好，随你到每台机器。**

无论换用哪款编程助手、在哪台机器上工作，都能沿用自己熟悉的工作方式。每台机器设置一次，后续同步交给 aprefs。

[English](README.md) · [命令参考](docs/cli.md) · [安装与排错](docs/guide.md) · [安全说明](SECURITY.md)

- **一处维护** — 用[普通 Markdown](examples/rules/global.md) 编写全局规则，无需额外编写 aprefs 配置文件。
- **跨工具使用** — Claude Code、Codex 和 Antigravity 共享规则，各自保留本地笔记，项目指令不受影响。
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

**检查 Skills** — 对 GitHub 来源运行 `apply` 时加上 `--with-skills`，即可检查同一仓库中已全局安装的 [Skills](https://github.com/vercel-labs/skills)。检查需要兼容的 Skills CLI。更新由你手动执行，方便先审阅安全告警。参见[兼容性与本地基线](docs/guide.md#skills)。

[贡献指南](CONTRIBUTING.md) · [MIT](LICENSE)
