# Shihen

**English** · [简体中文](README.zh-CN.md)

[Download the latest release](https://github.com/Yalyenea/shihen/releases/latest) · [Changelog](CHANGELOG.md) · [Local data and permissions](#local-data-and-permissions) · [Build from source](#build-from-source) · [MIT](LICENSE)

Shihen tracks time spent in apps, keyboard activity, system resources, and AI token usage on your computer. Review a day in the main window or click the menu bar or system tray icon to open **Quick View**. See live system load, the busiest apps, token counts by tool, and how much of each AI quota remains.

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/overview-en-dark.png">
    <img src="docs/images/overview-en.png" width="69%" alt="Shihen Overview with a year of activity, time by app, and AI limits, using sample data">
  </picture>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/images/quick-view-en-dark.png">
    <img src="docs/images/quick-view-en.png" width="28%" alt="Quick View with live resource use, top apps, token counts by tool, and remaining limits, using sample data">
  </picture>
</p>

On Android, compare your phone and several computers on one screen, review the last seven days of app use, or share live phone readings with a computer. Keyboard tracking, each AI tool, account sync, and device sharing are opt-in.

[Quick View](#quick-view-and-app-comparisons) · [AI usage](#ai-usage) · [Android](#android) · [System performance](#system-performance) · [Multiple devices](#multiple-devices) · [Monitoring controls](#monitoring-controls) · [Platform support](#platform-support)

## Installation and updates

Choose a file from [GitHub Releases](https://github.com/Yalyenea/shihen/releases/latest). For 64-bit Intel or AMD processors, choose `amd64`. For Apple silicon and other 64-bit ARM processors, choose `arm64`. Each release includes `SHA256SUMS` so you can verify your download.

| Platform | Installation |
| --- | --- |
| macOS 13 or later | Open the `.dmg` for your processor, drag Shihen into Applications, and launch it there. |
| Windows | Run the matching `shihen-setup-*.exe` installer for your user account. |
| Linux | Download `install.sh` and run `sh install.sh` to install in `~/.local/shihen.app`. You can also install the `.deb` or `.rpm` for your distribution. Requires GTK 4.14 or later. |
| Android 8.0 or later | Install the release-signed `.apk`. One package covers arm64-v8a, armeabi-v7a, and x86_64. Install the next APK over this one to upgrade. |

**First launch on macOS and Windows.** The macOS build of v0.1.0 has an ad hoc signature and has not been notarized by Apple. If macOS blocks it, check the source and checksum before following [Apple’s instructions](https://support.apple.com/guide/mac-help/mh40616/mac). The Windows installer has no Authenticode signature, so Windows may show an unknown publisher warning.

Desktop builds check for updates about ten seconds after launch and once a day while running. You can read the release notes, defer a reminder, or skip a version. Under **Settings → General → Software updates**, check manually, disable automatic checks, or enable **Download and install automatically**. Automatic installs take effect on the next launch. If you installed a `.deb` or `.rpm`, use your package manager for upgrades.

Shihen requests an update manifest for your operating system and processor from GitHub. It verifies the downloaded archive with a built-in public key. Update requests exclude usage history and account details. In-app updates are unavailable in development builds and when Shihen cannot write to its installation directory.

## Desktop navigation

Use the arrows at the top left to go back or forward. The shortcuts are `⌘←` and `⌘→` on macOS, or `Ctrl+←` and `Ctrl+→` on Linux and Windows. When you edit text, these keys move the cursor.

Set a global **Quick View shortcut** in **Settings → Menu bar** on macOS or **Settings → System tray** on Linux and Windows. If another app already uses the new shortcut, the old one stays active. **Launch at login** starts Shihen when you sign in. **Hide window on launch** starts it with just the menu bar or tray icon visible.

## Android

### Connect to a computer

1. On the computer, open **Settings → Devices → Share this device**. Choose a LAN or Tailscale address the phone can reach, start sharing, and select **Show QR code**.
2. On the phone, tap `+` at the top right of **Overview**. Scan the code or paste the sharing link, check the address, and connect. Scanning requires camera access.
3. The first screen compares devices and shows the phone’s CPU frequency, memory, storage, and battery. Swipe up for each computer’s charts. Tap a device name for live readings, device information, and network details.

Phone settings let you choose local metrics, show temperatures, switch between English and Simplified Chinese, and change the theme.

### Share phone readings

On the phone, tap **Share phone** in **Overview**, choose an address, and start sharing. On the computer, paste the link under **Settings → Devices → Add device → Shihen direct**.

Sharing starts off. It pauses while the phone is locked or Shihen is in the background and resumes when you return. **Stop sharing** invalidates the link.

### Review app time

Open **Apps** and grant usage access to see today’s total and the last seven days of app rankings. Tap a bar to select a date. Shihen splits sessions at local midnight and marks missing or incomplete days when Android has limited records. It reads these records only while you view **Apps**. The app list and usage history stay on your phone.

## Quick View and app comparisons

Click the menu bar or tray icon. Select CPU, GPU, memory, network, or disk to see live details in the main window. CPU and GPU share a page, sorted by the metric you selected.

**Top apps** shows five rows by default. Click its heading or arrow to expand the list to ten visible rows, then scroll for more. Search for `Safari, Firefox` to filter by both names. Chinese commas and enumeration commas also work. The filter stays in place when you switch metrics, and Shihen remembers the last metric you selected.

Click an app to locate it in the detailed ranking. **View all** clears the filter and opens the complete list. Menu bar or tray settings let you reorder metrics, choose the default ranking, and show three, five, or eight rows when collapsed.

The main window shares a filter across app and resource rankings. Click a name to pin an app, then search for another. Pin two to six apps to compare time or resource use on one chart. Gaps indicate periods without samples. Click × to remove one app or **Clear comparison** to restore the full list.

On Linux and Windows, Shihen matches app time to resource readings by executable identity when available. If several executables share a Linux window class, Shihen leaves ambiguous matches unresolved. It links older process records by name only when there is one possible match and the old and new samples do not overlap.

## Screenshots

Click the camera at the upper right of the main window or the bottom of Quick View, or use a shortcut inside Shihen.

| Action | macOS | Linux and Windows |
| --- | --- | --- |
| Capture full content | `⌘S` | `Ctrl+S` |
| Capture area | `⌘K` | `Ctrl+K` |

A full capture includes scrollable content, omits the top navigation and sidebar, and preserves your scroll position. A full Quick View capture omits the action buttons at the bottom.

**Capture area** freezes the view. Press `Esc` to cancel at any time, even during a drag.

- **One element** — Hover over a chart, metric, or ranking and click the highlight.
- **Whole window** — Press the space bar and click to capture the entire window or Quick View. Press the space bar again to return to element selection. Clicking empty space with nothing highlighted also captures the window.
- **Any region** — Drag a rectangle and release to capture it.

Captures go to the clipboard by default. In **Settings → Capture**, you can save a PNG and choose the lower-right credit, with an icon and name, an icon alone, or neither. Each shortcut accepts up to two keys, including a modifier and a key or a single function key.

## System performance

Press `⌘2` on macOS or `Ctrl+2` on Linux and Windows to open **System → Performance**. Compare the last two minutes of CPU, memory, GPU, disk, and network activity. Click a chart for details or switch to **History** to review a date range.

Shihen samples the system and individual apps every two seconds by default. Under **Settings → Monitors → System refresh**, choose 1, 2, 3, 5, or 10 seconds. Changes take effect immediately and leave the intervals for app time, keyboard activity, and historical summaries unchanged.

Expand an app in a live ranking to see its process IDs and resource use. On macOS, Shihen groups helper processes by app bundle and process ownership. **System → High load** records events lasting at least ten seconds, including duration, peak values, and the busiest apps at sampling time.

Historical averages use valid samples for each metric. CPU and memory peaks are the highest samples in the selected period. Live per-app I/O and network totals accumulate from process start. Historical totals sum the recorded app data in the selected period.

On macOS the menu bar shows CPU and GPU usage in green below 50%, yellow from 50% to under 80%, and red at 80% or above. Memory color follows the system’s normal, warning, and critical pressure levels. Quick View shows CPU use in equivalent cores alongside the logical core count, memory used and total capacity, and video memory use when available.

### Multiple devices

Add a computer under **Settings → Devices** using SSH or a sharing link.

- **SSH** — Enter a host alias or `[user@]host[:port]`. Shihen uses your SSH keys and known-host checks. It runs a small probe over standard input without installing a service or writing a file on the remote computer. Linux and macOS use system Python 3 when available and `sh` otherwise.
- **Share this device** — Choose an address on a trusted LAN or Tailscale network. Shihen creates a `shihen://` link with a certificate and access token. Connections use TLS 1.3. Anyone with the link or QR code who can reach the address can see the shared system information and enabled metrics. Stopping sharing revokes the link. To add device information to an older link, restart sharing and replace the link on the receiving device.

Open **System → Devices** for live charts and totals. Select a computer and open **Usage details** for CPU or memory rankings, with agents listed separately. Continuous ranking requests stop when you leave the page. Remote readings stay out of local history. Sharing keys and links live in the system credential store and are excluded from configuration files and backups.

**Share app and agent usage** is off by default for direct connections. To grant access, stop sharing on the source device, enable the option, and generate a new link. Its recipients can see app and agent names, CPU use, and memory use. Existing links keep their original permissions.

Enable **High usage notifications** per computer under **Settings → Devices**. If CPU or memory usage reaches 90% for one minute, Shihen requests the ranking once and reports the affected metric and busiest app. If details are unavailable, the notification shows system metrics only. Click the notification to open the device. Viewing its details clears the alert.

**Device info** shows available hardware, OS, kernel, CPU, GPU, and uptime information. Installing `fastfetch` on a desktop can add display, desktop environment, and package details. The local network page lists IP addresses by interface. The complete address list stays local.

The collapsed menu bar or tray shows local readings only. Quick View gives each remote device a row with CPU, memory, and GPU rings. Hover for network and disk speeds or click a row for details.

Under **Settings → Menu bar** or **Settings → System tray**, open **Quick View**. You can toggle local metrics, top apps, agent memory, active time, AI usage, and AI limits separately. Enable **Show multiple devices** to choose device rows, totals, and metric columns. Totals include this computer and every online device that is not paused. To skip a connection in Quick View, deselect both the device and the total. Devices with high usage notifications enabled still connect in the background.

### Temperatures

**Performance** and the live detail pages show the highest valid sensor reading for each component, including CPU, memory, and GPU. Shihen reads temperatures on demand and keeps them out of history. Disabling **Thermal** or a component’s monitor hides its temperature.

Enable **Show temperatures in previews** under **Settings → General**. The menu bar or system tray settings have separate temperature controls for Quick View and the collapsed display.

macOS uses model-specific SMC sensors, Linux uses hwmon, and Windows reads sensors from a running instance of LibreHardwareMonitor. Missing readings stay blank. A memory sensor may measure a temperature outside the chip.

### Disk health and space

Open **System → Disk → Live**. From the outside in, the rings show system drive space used, estimated life left, and available spare capacity. The life estimate reflects reported wear and cannot predict when a drive will fail. Health readings are cached for five minutes. Click refresh next to the timestamp to update them. Linux requires `smartctl` and permission to read the system drive’s health data.

Click the rings to analyze the applications folder or select **Other folders**. After the scan, the rings show three folder levels from the outside in. Hover for a name and size. Click a segment or folder to go deeper. On macOS, Shihen counts each `.app` as one bundle and opens `Contents` directly when it is the only subfolder.

Scans read file metadata only. Cancel at any time or leave the live disk page to stop the scan and release the results. Sizes reflect allocated space. Hard links count once, though shared blocks may count more than once. Scans skip symbolic links and inaccessible folders. Files under 1 MiB in subfolders are grouped by folder.

## Activity heatmap

Overview shows the last 365 days. Switch between active app time, keystrokes, and AI tokens, or open **Apps**, **Keyboard**, or **AI** for the corresponding metric. Click a day for its records and click it again to return to today. The available history depends on local data and retention settings.

Pages share a date range by default. Enable **Settings → General → Remember date ranges per page** to keep separate selections.

## Monitoring controls

Open **Settings** with `⌘6` on macOS or `Ctrl+6` on Linux and Windows. **Monitors → Live monitoring** controls apps, keystrokes, AI usage, and each system resource. Disabling **Apps** stops both app time tracking and per-app resource sampling. Disabling **AI usage** preserves your tool selections.

Collection, history, the collapsed display, and Quick View have independent controls. Here is how they work for network activity.

| Goal | Setting |
| --- | --- |
| Stop collecting network data | Turn off **Network** under **Monitors → Live monitoring**. This stops system and per-app collection and hides the corresponding views. |
| See live speeds only | Leave monitoring on and deselect network metrics for the system under **History recording**. On macOS, also deselect per-app network history. |
| Hide speeds in the menu bar or tray | Deselect **Network** under **Metrics** in the menu bar or system tray settings. |
| Hide local speeds in Quick View | Deselect **Network** under **Quick View → Local metrics**. |

Turning off a monitor preserves its history and preferences. Turning it back on restores the history and status display settings. For a macOS menu bar with just CPU and memory percentages, select **Two lines**, enable only CPU and memory, and turn off **Show metric names**.

## Platform support

| Platform | Apps and keyboard | System and tray |
| --- | --- | --- |
| macOS | Keystroke counts require Input Monitoring permission. | Per-app network speeds and two-line menu bar readings. |
| Linux | Sway and Hyprland support foreground app tracking. Idle time requires Wayland idle notifications. Keystrokes require Hyprland with Lua events and timers, tested on 0.56.2. | Memory stall data comes from kernel PSI. Tray text depends on the desktop panel. |
| Windows | Foreground app tracking, idle time, and keystroke counts. | Hover over the tray icon for readings. Process I/O includes operations beyond file access. |
| Android | On-demand app time with usage access. No system-wide keystroke tracking. | Foreground sampling of CPU frequency, GPU model, memory, storage, network, and battery. A dash indicates unavailable utilization data. |

Linux and Windows show per-app CPU, memory, I/O, and available GPU metrics. Network traffic is measured system-wide on these platforms. GPU, video memory, battery, and thermal data depend on hardware and drivers. Missing readings appear as a dash or stay hidden.

On Omarchy with Hyprland and a Quickshell bar, clicking the Shihen icon opens Quick View next to the bar on the current display. Choose **Settings → General → Appearance → System** to follow Omarchy theme changes in both windows. **Light** or **Dark** fixes the app theme while the tray icon follows the bar.

## AI usage

Press `⌘5` or `Ctrl+5` and click **Choose tools to track**, or go to **Settings → AI tools**. All tools start off, including tools added in future versions. Disabling a tool preserves its history. When you enable it again, Shihen may read records written while tracking was paused.

Supported tools include Codex, Claude Code, OpenCode, Qoder, Qoder CN, Pi, Antigravity CLI (`agy`), Devin CLI and desktop, Kimi Code, Qwen Code, Oh My Pi, Hermes, GitHub Copilot CLI, Cline, Kilo Code, and Amp.

### Tokens in Quick View

Click the menu bar or tray icon to open **Quick View**. The number beside **AI usage** is the local token total. Tools appear below it in descending order. Scroll for more tools, hover for exact counts, click the total for the full usage page, or click a tool to see just its records.

| Range | Period |
| --- | --- |
| **Today** | Since local midnight |
| **24h** | The preceding 24 hours |
| **1w** | The last 7 calendar days, including today |
| **1m** | The last 30 calendar days, including today |

Quick View remembers its own range. The main window keeps its date selection. In **Settings → Menu bar** or **Settings → System tray**, open **Quick View → Other items** to toggle **AI usage** and **AI limits** independently. Both work in **Icon only** mode. Token counts appear inside Quick View and stay out of the collapsed display and its tooltip.

### How usage is counted

Under **Settings → AI tools → Usage refresh**, use each tool’s default interval of 5, 10, or 15 seconds, or set all tools to 5, 15, 30, or 60 seconds. Changes take effect immediately. Tools such as Codex and Claude Code look for new log files about once a minute. Online quota checks and account sync run on separate schedules.

Shihen counts tokens reported by the tools. Total tokens include input and output. Cache reads and writes count as input, and reasoning tokens count as output. **Excl. cache** subtracts cache reads only. A `+` after the request count means some records lack a request count. The tools supply remaining limits and credit balances.

**AI → Usage** plots usage in half-hour intervals for ranges up to 36 hours and by day for longer ranges. Local usage is summarized every 30 minutes by tool, account, model, and session. Shihen stores token and request counts and never calculates or exports estimated costs.

After each interval, Shihen allows time for logs to arrive. Once it summarizes a group, it discards the individual events and cannot add late records or corrections to that group. Queries and exports exclude summaries that cross a selected boundary. For Claude Code, Shihen also reads `.jsonl.zst` archives and daily totals from `stats-cache.json`. Detailed records take precedence for the same model and day.

### Remaining limits

Rings show the percentage remaining for each quota period. Hover for sample and reset times. The trend chart shows only seven-day quotas and stays hidden when weekly readings are unavailable. Shihen shows changes only between comparable readings in the same period. The menu bar shows the latest limits, while the main window follows the selected range.

Even across multiple days, the trend retains changes within a day using the final reading in each interval. Solid lines connect adjacent readings. Dashed lines mark gaps and resets. Hover to see the actual sample time.

When quota history reaches 1 MiB, Shihen compacts older readings in batches. It keeps all readings from the last 48 hours. For earlier data it keeps the first and last reading in each half hour for each tool and quota period, plus readings on either side of a reset. A time in the middle of an older half-hour interval may no longer have an exact reading.

Refresh in Overview, Quick View, or **AI → Usage** to query enabled tools that support it. Select one tool on the usage page to refresh just that tool. Codex limits normally come from session logs. A manual refresh calls the local Codex client. When tracking is enabled, Shihen checks limits every ten minutes through signed-in agy, Qoder, Qoder CN, and Claude Code clients. These clients may go online. Magpie is optional.

### Agent resources

Open **AI → Agent resources** for CPU, memory, and process details by tool. Toggle **Agent memory** separately for the collapsed menu bar or tray and Quick View. Expand the Quick View section to see each tool and click a name to locate its processes.

**Storage** measures tool folders such as `~/.codex/` every 30 minutes and on manual refresh. After enough samples, you can see net changes over 24 hours and seven days.

For folder sizes, Shihen stores only the time, tool, and byte count for up to 30 days. It keeps every measurement for today and the previous eight days, then just the last reading per tool per day. Compaction leaves the contents of tool folders untouched.

In **Alert settings**, set thresholds by tool for CPU, memory, folder size, and 24-hour growth. You can also check for leftover processes and enable system notifications. The duration applies to CPU, memory, and leftover processes. Opening **High usage** marks visible alerts as read. You can still review events by date.

### Subscriptions and API accounts

Open **Settings → Accounts** to find a provider and add an account. Enter the name of an environment variable the app can read, or store the key in the system credential store. Shihen uses Keychain on macOS, Credential Manager on Windows, and libsecret with an unlocked Secret Service keyring on Linux. A desktop launch may not inherit variables set in a terminal.

**Test connection** sends a single query to the selected provider. New accounts start with sync paused. Enabling sync fetches data immediately and every 15 minutes. Turning off AI monitoring pauses sync. If you change credentials or query scope, Shihen asks before clearing that account’s local billing history and pausing sync. To keep both histories, add a separate account with its own variable name.

| Provider | Credentials and scope |
| --- | --- |
| OpenCode Go | Set `OPENCODE_GO_API_KEY` to the subscription key for five-hour, weekly, and monthly limits. |
| OpenCode Zen | Use `OPENCODE_ZEN_API_KEY` with `usage:read` for workspace usage and `billing:read` for the balance. |
| Command Code | Use `COMMAND_CODE_API_KEY` for the plan, rolling limits, and credits. |
| DeepSeek, OpenRouter, Moonshot | An API key returns balances or key usage. OpenRouter account balances require additional permissions. |
| OpenAI, Anthropic | An organization admin key returns usage and costs. OpenAI can be scoped to a project. |
| Kimi Code, GLM, Z.ai, MiniMax | Use the plan key for the corresponding site. MiniMax also accepts a pay-as-you-go key for the balance. |
| GitHub Copilot, Cursor, Devin | Copilot supports individual or organization billing, Cursor supports team admin spending, and Devin supports enterprise ACU usage. |
| Bailian Agents | Usage requires a workspace ID in the Beijing region. |
| Custom balance API | Use a dedicated key for a trusted public HTTPS endpoint with the DeepSeek `/balance` or New API `/api/usage/token/` format. |

View results in **AI → Accounts**. Link local tools to move between usage and accounts. This page shows the balances, limits, and bills that providers report separately from local usage. After you clear AI history, the next sync can still retrieve current quotas and spending summaries from the provider.

## Local data and permissions

**Settings → Storage** lists stored records and indexes by size, with separate entries for the temporary journal and reusable space. Expand **Storage trend** for the last 30 days. After two weeks of continuous measurements, Shihen can estimate growth over the next year from the net weekly change. Database size excludes backup files.

### Backups and recovery

By default, **Backups and recovery** keeps the latest seven daily and four weekly backups in `backups/` under the data directory. Click the folder name to open it or hover for its path. A new location applies to future backups only. Manual backups and safety copies made before upgrades, clearing history, shortening retention, or restoring data are kept separately and survive a history reset.

Daily and weekly backups of at least 1 MiB are compressed to `.db.gz`. When both are created together, file systems with hard links store the content once. Manual backups and safety copies use `.db`.

Choose a `.db` or `.db.gz` file and review the scope and estimated counts of restored and skipped records before merging. Restore fills gaps and preserves existing records, account settings, and collection progress. Backups include history and account settings but exclude API keys.

### History retention and export

Shihen records per-app resource history hourly by default. You can also choose every minute or every 15 minutes. It preserves a previously selected interval. Changes apply to future records and leave live sampling unchanged.

**History retention → Summarize older system history** is off by default. When enabled, Shihen summarizes existing and new system records in batches, preserving valid sample counts, sums, and recorded peaks for each metric. App time, keystrokes, AI usage, and quota history keep their own schedules.

| Age of record, counting today as day one | System | App resources |
| --- | --- | --- |
| Last 48 hours | Every minute | Original interval |
| Earlier than 48 hours through day 7 | Every minute | Original interval until app resource history reaches 2 MiB, then hourly |
| Days 8–30 | Every 5 minutes | Hourly |
| Older than 30 days | Hourly | Daily |

Summaries permanently replace finer readings. Turning the setting off stops future summarization. Queries and exports exclude summaries that overlap only part of the selected interval. Choose full days to include daily summaries. Summarization still runs when **Keep data** is set to **Forever**.

Use **Export history** to save summaries for a selected period as JSON or CSV. Before a shorter retention period deletes records, Shihen shows the cutoff and the estimated number of records affected. After you clear data, Shihen skips old AI records when reading local sessions again.

### Files and database upgrades

| Platform | Default data directory |
| --- | --- |
| macOS | `~/Library/Application Support/Shihen/telemetry/` |
| Linux | `~/.config/Shihen/telemetry/` or `$XDG_CONFIG_HOME/Shihen/telemetry/` when set |
| Windows | `%APPDATA%\Shihen\telemetry\` |

`shihen.db` stores statistics, account settings, and billing snapshots. `prefs.json`, `tray.json`, and `devices.json` hold preferences and the device list.

**Database upgrade in v0.1.0.** On first launch, Shihen backs up an existing database before migrating it to schema version 17. Older builds cannot open version 17. To roll back, quit Shihen completely and use the previous build with its pre-upgrade database copy.

### Keyboard privacy

Keystroke tracking is off by default. Once enabled, press `⌘4` or `Ctrl+4` for the heatmap, key categories, shortcut rankings, and trends. Shihen counts keystrokes per minute without storing typed text or the order of keys. Under **History recording**, you can turn off heatmap and shortcut details separately and keep existing data.

Review exports before sharing them. They may include key and shortcut frequencies, app names, usage periods, and AI usage.

## Build from source

Use the Go toolchain in [go.mod](go.mod) and install `just`. macOS builds also need Xcode’s icon compilation and code signing tools. Run `just` to list the commands in the [justfile](justfile).

The `mygo-skills` directories under `.agents/skills/` and `.claude/skills/` give development assistants access to UI, testing, and maintenance guidance for the pinned version of MyGo.

| Command | What it does |
| --- | --- |
| `just test` | Run the Go tests. |
| `just generate` | Regenerate Go accessors after editing the English or Simplified Chinese locale files. |
| `just dev` | Run a development build and watch for source changes. |
| `just build` | Build the app in `.tmp/dist/`. |
| `just run` | On macOS, sign, install in `~/Applications/Shihen.app`, and launch. On Linux, run directly. |
| `just android` | Run a development build on an Android device connected over ADB. |
| `just android-build` | Build an arm64 Android package in `.tmp/dist/android/`. |

Android builds require a JDK, the Android SDK, and the NDK. See [internal/phone/kotlin](internal/phone/kotlin) for phone sampling and app time tracking. The debug key used by `just android-build` cannot replace an installed release signed with a different key. Keep signing keys and local SDK settings out of Git.

On macOS, `just dev` and `just run` invoke the [local signing script](scripts/local-signing.sh). On first use, the script creates and trusts the **Shihen Local Code Signing** development certificate in your login keychain. Installation closes a running copy and moves the previous app to `.tmp/trash/`, preserving user data.

To cross-compile x86-64 builds for Linux and Windows, run this command from the repository root. Keep `Shihen.exe` and `Sqlitecore.dll` together when distributing a portable Windows build.

```sh
go run github.com/egoist/mygo/cmd/mygo@$(go list -m -f '{{.Version}}' github.com/egoist/mygo) build -platform linux/amd64,windows/amd64 -skip-installer
```

See the [release guide](docs/releasing.md) for packaging and signed updates. Shihen uses the [MIT license](LICENSE). Dependency licenses are in [Third-party notices](resources/THIRD_PARTY_NOTICES.txt).
