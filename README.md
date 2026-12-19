# Shihen · 时间的痕迹

Shihen 在 macOS、Linux 和 Windows 上统计应用使用时长、键盘活动、系统资源和 AI 用量。点击菜单栏或系统托盘图标可查看实时负载、电池状态和占用最高的应用。打开主窗口后，可以按日期回看历史。

在设置中可以为「速览」录制全局快捷键。快捷键被占用时，原来的快捷键仍然可用。「开机自启」控制登录后是否启动 Shihen，「启动时隐藏主窗口」控制启动后是否只显示托盘或菜单栏图标。

## 选择监控内容

按 `⌘6`（macOS）或 `Ctrl+6`（Linux、Windows）打开设置。「监控项目」集中管理应用、键盘统计、AI 用量和各项系统资源。关闭「应用」会同时停止记录应用使用时长和采集各应用的资源占用。关闭「AI 用量」会保留各工具的选择。

以网络为例，三个选项分别控制采集、存储和菜单栏显示。

| 目的 | 设置 |
| --- | --- |
| 完全关闭网络监控 | 在「监控项目」关闭「网络」。系统和各应用停止采集网络数据，相关界面随之隐藏。 |
| 只看实时网速 | 保持网络监控开启，在「历史记录」里取消系统网络指标。macOS 还需取消各应用的网络指标。 |
| 仅从菜单栏移除网速 | 在「状态栏 → 显示指标」取消「网络」。 |

关闭监控会保留已有历史和各项选择。重新开启时，原先的历史记录和状态栏设置会恢复。要让 macOS 菜单栏只显示 CPU 和内存百分比，选择「双行紧凑」，只勾选 CPU 和内存，再关闭「显示指标名称」。

## 各平台的采集范围

| 平台 | 应用与键盘 | 系统与托盘 |
| --- | --- | --- |
| macOS | 键盘统计需要「输入监控」权限。 | 支持逐应用网速和菜单栏双行读数。 |
| Linux | Sway 和 Hyprland 支持前台窗口采集。空闲时间需要 Wayland 空闲通知。键盘统计需要支持 Lua 事件及计时器的 Hyprland，已在 0.56.2 验证。 | 内存等待比例来自内核 PSI。托盘文字是否可见取决于桌面面板。 |
| Windows | 支持前台应用、空闲时间和键盘统计。 | 托盘图标悬停时显示读数。进程读写量包含文件以外的 I/O。 |

Linux 和 Windows 可查看逐应用 CPU、内存、读写和可用的 GPU 指标。网络流量仅统计整机。GPU、显存、电池和热状态取决于硬件及驱动提供的数据，缺失的读数显示为「—」或隐藏。

在使用 Hyprland 和 Quickshell 状态栏的 Omarchy 上，点击 Shihen 图标会在当前屏幕的状态栏旁打开速览。将「设置 → 外观」设为「跟随系统」，主窗口和速览就会随 Omarchy 主题实时换色。选择「浅色」或「深色」可固定应用外观，托盘图标仍跟随状态栏配色。

## AI 用量

按 `⌘5` 或 `Ctrl+5` 查看 Codex、Claude Code、OpenCode、Qoder、Qoder CN、Pi 和 Antigravity CLI（`agy`）的用量。「今天」从本地零点开始，「过去 24 小时」随当前时间滚动。设置里可以暂停全部采集或单独关闭某个工具。重新开启后会补读本地记录，可能包含暂停期间的用量。

总 Token 包含缓存读取、缓存写入和输出。下方的「不含缓存」仅扣除缓存读取。推理 Token 已包含在输出中。费用前的 `~` 表示估算，末尾的 `+` 表示只覆盖部分记录。积分单独统计，API 折算金额不能用来推算订阅余额。

额度圆环显示剩余百分比，悬停可查看采样时间和重置时间。Codex 额度来自会话日志。启用采集后，Shihen 每 10 分钟通过本机已登录的 agy、Qoder、Qoder CN 和 Claude Code 客户端查询额度，客户端可能联网。无需安装 Magpie。仅在同一周期内有可比较的读数时显示变化。菜单栏显示最新额度，主窗口按所选时段回看。

## 本地数据与权限

默认数据目录如下。可在「数据与存储」打开所在文件夹、查看占用、调整保留期或导出所选日期范围的 JSON 和 CSV。

- macOS 使用 `~/Library/Application Support/Shihen/telemetry/`
- Linux 使用 `~/.config/Shihen/telemetry/`，设置了 `XDG_CONFIG_HOME` 时以该目录代替 `~/.config`
- Windows 使用 `%APPDATA%\Shihen\telemetry\`

`shihen.db` 保存统计数据，`prefs.json` 和 `tray.json` 保存偏好。

键盘统计默认关闭。开启后按 `⌘4` 或 `Ctrl+4` 查看热力图、按键分类、快捷键排行和分时趋势。Shihen 按分钟汇总次数，不保存输入文本或按键顺序。可在「历史记录」里分别关闭热力图和快捷键明细。关闭后已有数据仍会保留。导出文件可能包含键位和快捷键频次、应用名称、使用时段和 AI 用量，分享前请检查内容。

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

交叉构建 Linux 和 Windows 的 x86-64 版本时，在项目根目录执行以下命令。分发 Windows 便携版时，将 `Shihen.exe` 和 `Sqlitecore.dll` 放在同一目录。

```sh
go run github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo) build -platform linux/amd64,windows/amd64 -skip-installer
```

更多改动见 [更新日志](CHANGELOG.md)。
