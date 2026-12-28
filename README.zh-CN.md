# aprefs

**一份偏好，随你到每台机器。**

用一个 Markdown 文件同步 Claude Code、Codex 和 Antigravity 的全局工作偏好。保留每个 Agent 原有的本地笔记，不改项目配置；同步严格单向，不会回写上游。

[English](README.md) · [命令参考](docs/cli.md) · [安装、兼容性与排错](docs/guide.md) · [安全边界](SECURITY.md)

## 快速试用

尚未发布 npm 包。请使用 Go 1.27.5 或更新版本在仓库根目录构建：

```sh
go build -o aprefs ./cmd/aprefs
./aprefs apply ./examples --all --dry-run
./aprefs apply ./examples --agent codex
./aprefs status
```

第一条 `apply` 仅预览变更，第二条 `apply` 在确认后会写入你的**真实全局配置**。如果只想隔离试用，请按[隔离评估指南](docs/guide.md#isolated-evaluation)设置临时用户目录。原生规则同步不需要 Node.js，读取公开仓库也不需要 Git。

## 多台机器同步

在你信任的 GitHub 仓库中创建 `rules/global.md` 或 `RULES.md`（参考[示例](examples/rules/global.md)），然后在每台机器上执行以下命令（将 `owner/repo` 替换为实际仓库）：

```sh
./aprefs apply owner/repo --auto-sync --with-skills
```

npm 发布后，也可直接使用 `npx aprefs apply owner/repo --auto-sync --with-skills` 或 `npm install -g aprefs`。

- **手动或自动同步**：省略 `--auto-sync` 即仅手动同步。开启后，系统用户任务默认每小时运行一次本地原生二进制副本——无常驻后台进程、不依赖 `npx` 缓存，也不会自动升级程序。
- **安全与信任边界**：自动同步意味着信任未来的上游变更，而这些指令会影响 Agent 的后续行为。建议确认前先审查规则内容，必要时用 `--ref <commit>` 固定到具体提交。
- **单向且可逆**：默认仅托管标记块内的内容，标记块外可自由编辑；传入 `--whole-file` 可显式接管整个文件。`status` 仅反映磁盘文件状态，不保证 Agent 已重新加载。
- **冲突保护**：目标文件缺失或托管块内存在本地修改时，会阻止更新该目标（即使上游版本未变），其余正常目标仍可继续同步。
- **Skills 仅做只读检查**：不需要 Skills（[`vercel-labs/skills`](https://github.com/vercel-labs/skills)）时可省略 `--with-skills`（后续也可用 `--with-skills=false` 关闭）。当前仅支持全局安装的 `skills@1.12.2`；由于该版本的非交互更新必须自动确认（`--yes`），可能放行高危安全审计告警，因此 `aprefs` 仅检查同源全局 Skills 状态，不安装、更新或删除。

## 日常命令

```sh
./aprefs diff
./aprefs sync
./aprefs doctor
./aprefs restore --dry-run
./aprefs uninstall
```

发生冲突时，先用 `diff` 查看并另存需要保留的本地改动。`restore` 会先停止自动同步，再将有冲突的目标还原到最近一次同步的内容，其余正常目标回退到上一版本。`uninstall` 会拒绝未解决的冲突；确认无冲突后（或使用 `restore --original`）会解除托管，保留标记外笔记、本地备份和独立安装的 Skills。

[贡献指南](CONTRIBUTING.md) · [MIT](LICENSE)
