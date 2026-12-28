# aprefs

**一份偏好，随你到每台机器。**

用一个 Markdown 文件维护 Claude Code、Codex 和 Antigravity 的全局工作偏好。保留每个工具原有的笔记，不改项目配置。同步是单向的，不会回写上游。

[English](README.md) · [命令参考](docs/cli.md) · [安装、兼容性与排错](docs/guide.md) · [安全边界](SECURITY.md)

## 试用

尚未发布 npm 包。先用 Go 1.27.5 或更新版本在仓库根目录构建：

```sh
go build -o aprefs ./cmd/aprefs
./aprefs apply ./examples --all --dry-run
./aprefs apply ./examples --agent codex
./aprefs status
```

第一条 apply 只预览，第二条确认后会写入真实全局配置。若只想试用，请按[隔离指南](docs/guide.md)设置临时用户目录。原生规则同步不需要 Node.js。

## 多台机器

在你信任的 GitHub 仓库中创建 `rules/global.md` 或 `RULES.md`，参考[示例](examples/rules/global.md)。在每台机器上执行下列命令，将 `owner/repo` 替换为实际仓库：

```sh
./aprefs apply owner/repo --auto-sync --with-skills
```

- 省略 `--auto-sync` 即可只手动同步。开启后，系统用户任务默认每小时执行一次本地原生程序，不依赖 npx 缓存，不自动升级。
- 自动同步意味着信任未来的上游修改，这些指令会影响智能体的行为。可用 `--ref` 固定到具体提交。
- 不需要 Skills 时省略 `--with-skills`。当前只支持全局安装的 Skills 1.12.2；非交互更新需要的确认可能放行严重审计项，因此只检查同源全局 Skills，不安装、修改或删除。
- 默认仅托管标记内的内容，标记外可自由编辑。`--whole-file` 明确接管整个文件。`status` 只检查文件，不保证智能体已经加载。

```sh
./aprefs diff
./aprefs sync
./aprefs doctor
./aprefs restore --dry-run
./aprefs uninstall
```

发生冲突时，先用 `diff` 检查并另存需要的本地改动。`restore` 会停止自动同步，恢复有冲突目标的最近托管内容，其他目标回退到上一版。`restore --original` 或 `uninstall` 解除托管，保留外部笔记、备份和独立安装的 Skills。
