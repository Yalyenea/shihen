# Shihen · 时间的痕迹

Shihen 在本机统计应用使用时长、键盘活动、系统资源和 AI 用量。点击 macOS 菜单栏可以查看实时负载、电池状态和占用最高的应用。打开主窗口后，可以按日期回看历史。

## 选择监控内容

按 `⌘6` 打开设置。以网络为例，三个选项分别控制采集、存储和菜单栏显示。

| 目的 | 设置 |
| --- | --- |
| 完全关闭网络监控 | 在「监控项目」关闭「网络」。系统和各应用停止采集网络数据，相关界面随之隐藏。 |
| 只看实时网速 | 保持网络监控开启，在「历史记录」里分别取消系统和各应用的网络指标。 |
| 仅从菜单栏移除网速 | 在「状态栏 → 显示指标」取消「网络」。 |

关闭监控会保留已有历史和各项选择。重新开启时，原先的历史记录和状态栏设置会恢复。要让菜单栏只显示 CPU 和内存百分比，选择「双行紧凑」，只勾选 CPU 和内存，再关闭「显示指标名称」。

AI 用量支持 Codex、Claude Code、OpenCode、Qoder 和 Antigravity CLI（`agy`）。可以统一暂停采集，也可以单独关闭某个 Agent。重新开启后，Shihen 会从上次读取的位置继续处理本地用量记录，可能补入暂停期间的数据。

## 本地数据与权限

macOS 版将数据保存在 `~/Library/Application Support/Shihen/telemetry/`。其中 `shihen.db` 保存统计数据，`prefs.json` 和 `tray.json` 保存偏好。可在「数据与存储」查看占用、调整保留期，或导出所选日期范围的 JSON 和 CSV。

启用全局键盘统计需要 macOS 的「输入监控」权限。Shihen 按键位和快捷键汇总次数，不保存输入的文本。导出文件可能包含应用名称、使用时段和 AI 用量，分享前请检查内容。

## 开发与安装

使用 [go.mod](go.mod) 指定的 Go 工具链和 `just`。macOS 构建还需要 Xcode 的图标编译和代码签名工具。运行 `just` 可列出所有命令。

| 命令 | 用途 |
| --- | --- |
| `just test` | 运行 Go 测试 |
| `just generate` | 修改中英文语言文件后重新生成访问代码 |
| `just dev` | 启动开发版并监听源码变化 |
| `just build` | 构建应用，产物位于 `.tmp/dist/` |
| `just run` | 在 macOS 上签名、安装到 `~/Applications/Shihen.app` 并打开，在 Linux 上直接运行 |

macOS 的 `just dev` 和 `just run` 会调用 [本地签名脚本](scripts/local-signing.sh)。首次使用时，脚本会在登录钥匙串中创建并信任用于开发的「Shihen Local Code Signing」证书。安装时会先退出已有实例，将旧应用移至 `.tmp/trash/`，保留用户数据。

Linux 版目前支持通过 Sway 或 Hyprland 读取前台窗口，尚未实现全局键盘统计和逐应用资源采样。

更多改动见 [更新日志](CHANGELOG.md)。
