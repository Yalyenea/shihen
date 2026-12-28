package ui

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	sysTabDevices = "devices"
	overviewLimit = 4
)

func (st *appState) bindDevices() {
	m := st.host.Devices
	if m == nil {
		return
	}
	initial := m.View(time.Now(), st.snap.Peek())
	st.devices = ui.NewSignalFunc(&initial, func(a, b *remote.View) bool {
		if a.Err != b.Err || a.Share != b.Share || a.Sharing != b.Sharing || a.SharingUsage != b.SharingUsage || a.Online != b.Online || len(a.Rows) != len(b.Rows) || len(a.Total.Recent) != len(b.Total.Recent) {
			return false
		}
		for i, r := range a.Rows {
			n := b.Rows[i]
			if r.Device != n.Device || r.LastMS != n.LastMS || r.OS != n.OS || r.Info != n.Info || r.Err != n.Err || len(r.Recent) != len(n.Recent) {
				return false
			}
		}
		return true
	})
	st.revealDevice = ui.NewSignal("")
	st.deviceJump = ui.NewSignal(Destination{})
	st.deviceHealth = ui.NewMemo(func() deviceProblem { return deviceIssue(st.devices.Get()) })
	st.deviceList = ui.NewMemoFunc(func() []remote.Device {
		rows := st.devices.Get().Rows
		result := make([]remote.Device, 0, len(rows)-1)
		for _, r := range rows {
			if r.ID != remote.LocalID {
				result = append(result, r.Device)
			}
		}
		return result
	}, slices.Equal[[]remote.Device])
	hidden := ui.Current().WindowHidden()
	onDevicePage := func() bool {
		return st.page.Get() == PageSystem && st.activeSystemTab(st.systemTabs(st.disabled())) == sysTabDevices
	}
	ui.Show(func() bool {
		if hidden.Get() || !st.trayCfg.Get().ShowTemperatures {
			return false
		}
		return st.page.Get() == PageOverview || onDevicePage()
	}, func() { ui.OnCleanup(m.RequestTemperatures()) })
	type subscription struct {
		active  bool
		refresh domain.RefreshSeconds
	}
	ui.WatchFunc(func() subscription {
		page := st.page.Get()
		active := page == PageOverview || onDevicePage() ||
			page == PageSettings && st.settingsTab.Get() == settingsDevices
		return subscription{active && !hidden.Get(), st.recording.Get().Refresh}
	}, func(s, _ subscription) {
		m.Watch(s.active, s.refresh)
		st.refreshDevices()
	}, nil)
	ui.OnCleanup(func() { m.Watch(false, 0) })
	// With no active peers the local dashboard doesn't need an extra view
	// on every tick. Pairing and sharing changes still trigger a refresh.
	ui.WatchFunc(func() bool {
		if hidden.Get() {
			return false
		}
		if st.host.DeviceRevision != nil {
			st.host.DeviceRevision.Get()
		}
		if onDevicePage() || hasActiveDevices(st.deviceList.Get()) {
			st.snap.Get()
		}
		return true
	}, func(visible, _ bool) {
		if visible {
			st.refreshDevices()
		}
	}, nil)
	ui.Watch(func() bool {
		pending := st.deviceJump.Get()
		return pending.DeviceID != "" && (st.deviceID.Get() != pending.DeviceID || st.page.Get() != PageSystem || st.sysTab.Get() != sysTabDevices)
	}, func(clear, _ bool) {
		if clear {
			st.deviceJump.Set(Destination{})
		}
	})
	ui.Watch(func() bool {
		id := st.deviceID.Get()
		if id == remote.LocalID {
			return st.disabled()&domain.SystemMetrics == domain.SystemMetrics
		}
		return id != "" && !slices.ContainsFunc(st.deviceList.Get(), func(d remote.Device) bool {
			return !d.Paused && (id == remote.TotalID || id == d.ID)
		})
	}, func(clear, _ bool) {
		if clear {
			st.deviceID.Set("")
		}
	})
}

func (st *appState) refreshDevices() {
	v := st.host.Devices.View(time.Now(), st.snap.Peek())
	st.devices.Set(&v)
}

// Sensor reads finish independently of the next system snapshot.
func (st *appState) temperatureSource() *remote.Monitor {
	if st.host.DeviceRevision != nil {
		st.host.DeviceRevision.Get()
	}
	return st.host.Devices
}

func (st *appState) previewRow(id string) remote.Row {
	r := deviceRow(st.devices.Get(), id)
	if !st.trayCfg.Get().ShowTemperatures {
		r.Info.SetTemperatures(domain.Temperatures{})
		r.Info.BatteryTemp = nil
	} else if id == remote.LocalID && st.host.Devices != nil {
		r.Info.SetTemperatures(st.temperatureSource().Temperatures(st.disabled()))
	}
	return r
}

type deviceProblem struct{ id, summary string }

const sharingTarget = "share"

func deviceIssue(v *remote.View) deviceProblem {
	if v.Err != nil {
		return deviceProblem{sharingTarget, deviceError(v.Err)}
	}
	for _, r := range v.Rows {
		if r.Err != nil {
			return deviceProblem{r.ID, deviceName(r) + " · " + deviceError(r.Err)}
		}
	}
	return deviceProblem{}
}

func deviceError(err error) string {
	switch err {
	case remote.ErrAddress:
		return locales.RemoteBadAddress()
	case remote.ErrDuplicate:
		return locales.RemoteDuplicate()
	case remote.ErrSSH:
		return locales.RemoteSSH()
	case remote.ErrTrust:
		return locales.RemoteTrust()
	case remote.ErrAuth:
		return locales.RemoteAuth()
	case remote.ErrProbe:
		return locales.RemoteProbe()
	case remote.ErrOffline:
		return locales.RemoteUnreachable()
	case remote.ErrTimeout:
		return locales.RemoteStale()
	case remote.ErrPair:
		return locales.RemotePair()
	case remote.ErrVault:
		return locales.RemoteVault()
	case remote.ErrBind:
		return locales.RemoteBind()
	default:
		return locales.RemoteConfig()
	}
}

func hasActiveDevices(list []remote.Device) bool {
	return slices.ContainsFunc(list, func(d remote.Device) bool { return !d.Paused })
}

func deviceName(r remote.Row) string {
	switch r.ID {
	case remote.TotalID:
		return locales.Combined()
	case remote.LocalID:
		return locales.RemoteLocal()
	}
	if strings.EqualFold(r.Name, locales.RemoteLocal()) || strings.EqualFold(r.Name, locales.Combined()) || strings.EqualFold(r.Name, locales.Overview()) {
		if host := r.HostLabel(); host != "" && !strings.EqualFold(host, r.Name) {
			return r.Name + " · " + host
		}
		return r.Name + " · SSH"
	}
	return r.Name
}

// Strip the shared ending of otherwise identical abbreviations. A common
// model or version after a host number should not obscure the actual host.
func deviceStem(name string, rows []remote.Row) string {
	if utf8.RuneCountInString(name) <= 9 {
		return name
	}
	runes := []rune(name)
	head, tail := string(runes[:4]), string(runes[len(runes)-4:])
	end := 0
	for i := range rows {
		other := rows[i].Name
		if other == name || !strings.HasPrefix(other, head) || !strings.HasSuffix(other, tail) {
			continue
		}
		peer := []rune(other)
		j := len(runes) - 4
		for k := len(peer) - 4; j > 4 && k > 4 && runes[j-1] == peer[k-1]; k-- {
			j--
		}
		end = max(end, j)
	}
	if end > 4 {
		return string(runes[:end])
	}
	return name
}

// A workstation number may precede a long role or location suffix.
func deviceTail(runes []rune, n int) string {
	end := len(runes)
	for end > n && !unicode.IsDigit(runes[end-1]) {
		end--
	}
	if end > n && end <= len(runes)-n {
		start := end - 1
		for start > 0 && end-start < n && unicode.IsDigit(runes[start-1]) {
			start--
		}
		return string(runes[start:end])
	}
	return strings.TrimSpace(string(runes[len(runes)-n:]))
}

func deviceText(name string, v *remote.View) s.Attr {
	return s.Of(s.MinWidth(0), s.NoWrap(false), s.SingleLine(true), s.Ellipsis(deviceEllipsis(deviceStem(name, v.Rows))))
}

func deviceEllipsis(name string) string {
	runes := []rune(name)
	if len(runes) < 5 {
		return "…"
	}
	return "…" + deviceTail(runes, 3)
}

func shortDeviceName(name string, limit int) string {
	runes := []rune(name)
	if len(runes) <= limit {
		return name
	}
	tail := (limit - 1) / 2
	return strings.TrimSpace(string(runes[:limit-1-tail])) + "…" + deviceTail(runes, tail)
}

func deviceStatus(r remote.Row) string {
	switch {
	case r.Paused:
		return locales.BillPaused()
	case r.Err != nil:
		return locales.RemoteOffline()
	case r.Latest() != nil:
		return locales.RemoteOnline()
	case r.ID == remote.LocalID:
		return locales.WaitingForData()
	default:
		return locales.RemoteStarting()
	}
}

func deviceOS(os string) string {
	switch os {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	case "android":
		return "Android"
	}
	return ""
}

func deviceRow(v *remote.View, id string) remote.Row {
	for _, row := range v.Rows {
		if row.ID == id {
			return row
		}
	}
	if id == remote.TotalID {
		return v.Total
	}
	return remote.Row{}
}

func (st *appState) deviceRowStep(width float32) int {
	if st.trayCfg.Get().ShowTemperatures {
		return 58
	}
	if width < 780 {
		return 48
	}
	return 54
}

func viewDevices(st *appState) {
	width := settingsWidth(st)
	size := ui.Current().Size()
	visibleRows := func() int { return max(4, int(size.Get().Height-245)/st.deviceRowStep(width())) }
	compact := func() bool { return width() < 730 }
	small := func() bool { return width() < 600 }
	ui.Dynamic(func() {
		devices := st.deviceList.Get()
		if !hasActiveDevices(devices) {
			empty := len(devices) == 0
			action := locales.RemoteManage()
			if empty {
				action = locales.RemoteAdd()
			}
			st.section().Style(s.Width(s.Fill), s.Gap(20)).Children(func() {
				sectionHeader(locales.DeviceInfo(), func() {
					ui.Text(action).Style(stActionBtn).Role(ui.RoleButton).Focusable().OnClick(func() { st.addingDevice = empty; st.openSettings(settingsDevices) })
				})
				deviceInfo(func() remote.Row { return st.previewRow(remote.LocalID) }, false)
			})
			return
		}
		hover := ui.NewSignal("")
		var rows []remote.Device
		if st.disabled()&domain.SystemMetrics != domain.SystemMetrics {
			rows = append(rows, remote.Device{ID: remote.LocalID})
		}
		for _, d := range devices {
			if !d.Paused {
				rows = append(rows, d)
			}
		}
		scrollable := func() bool { return len(rows) > visibleRows() }
		cols := s.Dynamic(func() s.Attr {
			if small() {
				return s.Of(s.Columns(s.Tracks(s.Fr(1.5), s.Fr(1), s.Fr(1.1), s.Fr(1), s.Fr(1.3), s.Fr(1.3))), s.Gap(12))
			}
			gap := float32(26)
			if compact() {
				gap = 16
			}
			return s.Of(s.Columns(s.Tracks(s.Fr(1.4), s.Fr(1.28), s.Fr(1.74), s.Fr(1.28), s.Fr(1), s.Fr(1))), s.Gap(gap))
		})
		cols = s.Of(cols, s.When(scrollable, s.Padding(0, 12, 0, 0)))
		ui.DynamicOn(st.deviceID.Get, func(id string) {
			if id != "" {
				deviceDetail(st, id)
				return
			}
			st.section().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.Box().Style(s.Width(s.Fill), cols, s.Align(s.Center), s.Margin(0, 0, 6, 0)).Children(func() {
					ui.Text(func() string { return locales.RemoteConnected(strconv.Itoa(st.devices.Get().Online)) }).Style(stMicroLabel)
					for _, m := range deviceMetrics() {
						header := ui.Text(m.label).Style(stMicroLabel, s.When(m.value == domain.Disk || m.value == domain.Network, s.TextAlign(s.End)))
						switch m.value {
						case domain.CPU:
							header.Tooltip(locales.RemoteCPUTip())
						case domain.GPU:
							header.Tooltip(locales.RemoteGPUTip())
						case domain.Disk:
							header.Tooltip(locales.DiskSum())
						case domain.Network:
							header.Tooltip(locales.TrafficSum())
						}
					}
				})
				// Keep the combined row reachable with a long device list.
				body := func() {
					for i, d := range rows {
						deviceTableRow(st, d, deviceColor(i), cols, width, hover)
					}
				}
				ui.Show(scrollable, func() {
					ui.ScrollView().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr {
						return s.Height(float32(visibleRows()*st.deviceRowStep(width()) - 2))
					})).Children(func() {
						ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(body)
					})
				}, body)
				deviceTableRow(st, remote.Device{ID: remote.TotalID}, colInk, cols, width, hover)
			})
		})
	})
}

func deviceDetail(st *appState, id string) {
	width := settingsWidth(st)
	selected := func() remote.Row { return st.previewRow(id) }
	snap := ui.NewSignal[*domain.Snapshot](nil)
	ui.Watch(func() *domain.SystemPoint { return selected().Latest() }, func(_, _ *domain.SystemPoint) {
		snap.Set(&domain.Snapshot{Recent: deviceRow(st.devices.Peek(), id).Recent, AsOfMS: time.Now().UnixMilli()})
	})
	ui.Watch(func() bool { return selected().OS == "android" }, func(phone, _ bool) {
		if phone && st.devicePane.Peek() == deviceUsagePane {
			st.devicePane.Set(deviceLivePane)
		}
	})
	info := func() bool { return id != remote.TotalID && st.devicePane.Get() == deviceInfoPane }
	usage := func() bool {
		return id != remote.TotalID && st.devicePane.Get() == deviceUsagePane && selected().OS != "android"
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Wrap(true)).Children(func() {
			ui.Row().Style(stBackLink).Role(ui.RoleButton).Focusable().Label(locales.DeviceList()).Tooltip(locales.DeviceList()).OnClick(func() { st.deviceID.Set("") }).Children(func() {
				ui.Icon(icoChevronLeft).Style(stChevron)
				ui.Show(func() bool { return width() > 680 }, func() { ui.Text(locales.DeviceList()) })
			})
			title := deviceName(deviceRow(st.devices.Peek(), id))
			ui.Row().Style(stMenuTrigger, s.MaxWidth(s.Percent(40))).Label(locales.RemoteSwitchHost()).Tooltip(title).Menu(func(menu *ui.Menu) {
				for _, item := range st.devices.Peek().Rows {
					if item.Paused || item.ID == remote.LocalID && st.disabled()&domain.SystemMetrics == domain.SystemMetrics {
						continue
					}
					menu.Item(deviceName(item)).Checked(item.ID == id).OnClick(func() {
						if item.OS == "android" && st.devicePane.Peek() == deviceUsagePane {
							st.devicePane.Set(deviceLivePane)
						}
						st.deviceID.Set(item.ID)
					})
				}
				menu.Item(locales.Combined()).Checked(id == remote.TotalID).OnClick(func() { st.devicePane.Set(deviceLivePane); st.deviceID.Set(remote.TotalID) })
			}).Children(func() {
				ui.Text(title).Style(stSecTitle, s.SingleLine(true), s.MinWidth(0)).TruncateMiddle()
				ui.Icon(icoChevronDown).Style(stChevron, s.TextColor(colMuted))
			})
			ui.Text(func() string {
				r := selected()
				if r.Latest() == nil {
					if r.LastMS > 0 && r.Err != nil {
						return deviceStatus(r) + " · " + time.UnixMilli(r.LastMS).Format("15:04:05")
					}
					return deviceStatus(r)
				}
				if r.ID == remote.TotalID {
					return locales.LiveWindow()
				}
				return deviceOS(r.OS)
			}).Style(stMuted, s.NoWrap(true))
			ui.Show(func() bool { return width() > 820 && !info() && !usage() && selected().Latest() != nil }, func() {
				ui.Text(func() string {
					p := selected().Latest()
					if p == nil || p.DiskUsed == nil || p.DiskTotal == nil {
						return ""
					}
					return locales.Disk() + "  " + fmtDiskBytes(*p.DiskUsed) + " / " + fmtDiskBytes(*p.DiskTotal)
				}).Style(stNumMuted)
			})
			ui.Show(func() bool { return !usage() && selected().Err != nil }, func() {
				ui.Text(locales.RemoteRetry()).Style(stInlineLink, s.TextColor(colAccent)).Role(ui.RoleButton).Focusable().OnClick(func() {
					st.host.Devices.Retry(id)
					st.refreshDevices()
				})
			})
			ui.Spacer()
			if id != remote.TotalID {
				ui.DynamicOn(func() bool { return selected().OS == "android" }, func(phone bool) {
					tabs := []choice[string]{{deviceLivePane, locales.Live()}}
					if !phone {
						tabs = append(tabs, choice[string]{deviceUsagePane, locales.RemoteUsage()})
					}
					pageTabs(st.devicePane, append(tabs, choice[string]{deviceInfoPane, locales.DeviceInfo()})...)
				})
			}
		})
		ui.Show(usage, func() { deviceUsage(st, id, selected, snap) }, func() {
			ui.Show(info, func() { deviceInfo(selected, false) }, func() {
				ui.Show(func() bool { return selected().OS == "android" && selected().Latest() != nil }, func() { phoneVitals(selected) })
				ui.DynamicOn(func() domain.ResourceMask { return deviceResources(selected().Latest()) }, func(mask domain.ResourceMask) {
					if mask != 0 {
						drawSystemOverview(st, snap, domain.SystemMetrics&^mask, false)
					}
				})
			})
		})
	})
}

func deviceResources(p *domain.SystemPoint) domain.ResourceMask {
	var mask domain.ResourceMask
	if p != nil {
		if p.CPUPct != nil {
			mask |= domain.CPU
		}
		if p.GPUPct != nil {
			mask |= domain.GPU
		}
		if p.MemUsed != nil {
			mask |= domain.Memory
		}
		if p.ReadBPS != nil || p.WriteBPS != nil {
			mask |= domain.Disk
		}
		if p.RxBPS != nil || p.TxBPS != nil {
			mask |= domain.Network
		}
	}
	return mask
}

func deviceMetrics() []choice[domain.ResourceMask] {
	return []choice[domain.ResourceMask]{{domain.CPU, "CPU"}, {domain.Memory, locales.Memory()}, {domain.GPU, "GPU"}, {domain.Disk, locales.DiskIO()}, {domain.Network, locales.Network()}}
}

func deviceColor(index int) s.Color {
	palette := [...]s.Color{
		colAccent, colTeal, colAmber, colCyan, colRose,
		s.LightDark(s.Hex("#9954ac"), s.Hex("#ce94e7")),
		s.LightDark(s.Hex("#537924"), s.Hex("#a2ca62")),
		s.LightDark(s.Hex("#4471be"), s.Hex("#87aff6")),
		s.LightDark(s.Hex("#ad542d"), s.Hex("#fa956c")),
		s.LightDark(s.Hex("#497b7f"), s.Hex("#85bec0")),
	}
	return palette[index%len(palette)]
}

func deviceTableRow(st *appState, d remote.Device, color s.Color, cols s.Attr, width func() float32, hover *ui.Signal[string]) {
	current := func() remote.Row { return st.previewRow(d.ID) }
	total := d.ID == remote.TotalID
	compact := func() bool { return width() < 780 }
	small := func() bool { return width() < 640 }
	highlight := func() bool { return hover.Get() == d.ID }
	name := deviceName(remote.Row{Device: d})
	row := ui.Box().Style(s.Width(s.Fill), cols, s.Align(s.Center), s.Dynamic(func() s.Attr { return s.Height(float32(st.deviceRowStep(width()) - 2)) }), s.Cursor(s.CursorPointer),
		s.When(total, s.Margin(6, 0, 0, 0))).Label(locales.RemoteMonitoring(name))
	row.OnHover(func(in bool) {
		if in {
			hover.Set(d.ID)
		} else if hover.Peek() == d.ID {
			hover.Set("")
		}
	}).Role(ui.RoleButton).Focusable().OnClick(func() {
		st.devicePane.Set(deviceLivePane)
		st.deviceID.Set(d.ID)
	}).Children(func() {
		ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(9), s.When(compact, s.Gap(5))).Children(func() {
			if total {
				ui.Text("Σ").Style(stNum, s.TextColor(colMuted))
			} else {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.NoShrink(true), s.Background(color), s.When(func() bool { return current().Latest() == nil }, s.Background(colBarIdle)))
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				title := ui.Text(name).Style(stNum, deviceText(name, st.devices.Peek()), s.FontWeight(s.Semibold), s.When(highlight, s.TextColor(colAccent)), s.When(compact, s.FontSize(12)))
				if len([]rune(name)) > 8 {
					title.Tooltip(name)
				}
				ui.Text(func() string {
					r := current()
					if r.Latest() == nil {
						return deviceStatus(r)
					}
					if t := batteryTemperature(r); t != "" {
						return t
					}
					info := deviceOS(r.OS)
					if compact() {
						info = ""
					}
					if n := r.Latest().CPUCores; n > 0 {
						if info != "" {
							info += " · "
						}
						info += fmt.Sprintf(locales.CpuCoreCount(), n)
					}
					return info
				}).Style(stSubtle, s.SingleLine(true))
			})
			ui.Show(func() bool { return highlight() && !small() }, func() { ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colAccent)) })
		})
		usage := func(read func(*domain.SystemPoint) *float64, kind domain.ResourceMask) {
			value := func() *float64 { return read(current().Latest()) }
			deviceMeter(value, color, 5, func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Baseline), s.Gap(5)).Children(func() {
					ui.Text(func() string { return fmtPct(value()) }).Style(stNum, s.FontWeight(s.Semibold), s.When(small, s.FontSize(12)), s.When(func() bool { return value() == nil }, s.TextColor(colSubtle)))
					if kind == domain.Memory {
						ui.Show(func() bool { return !compact() }, func() {
							ui.Spacer()
							ui.Text(func() string { return trayDetail(current().Latest(), domain.Memory) }).Style(stSubtle, s.SingleLine(true), s.MinWidth(0))
						})
					}
				})
				componentCaption(current, kind, func() bool { return hasComponentTemperatures(current()) })
			})
		}
		usage(ptCPU, domain.CPU)
		usage(ptMemPct, domain.Memory)
		usage(ptGPU, domain.GPU)
		rates := func(a, b string, first, second liveSeries) {
			ui.Column().Style(s.Width(s.Fill), s.Align(s.End), s.Gap(4)).Children(func() {
				line := func(prefix string, series liveSeries) {
					ui.Text(func() string {
						p := current().Latest()
						if p == nil || series.value(p) == nil {
							return "—"
						}
						val := fmtRateBPS(series.value(p))
						if compact() {
							return prefix + strings.ReplaceAll(val, " ", "")
						}
						return prefix + "  " + val
					}).Style(stNumMuted, s.When(small, s.FontSize(10)), s.When(highlight, s.TextColor(colInk)))
				}
				line(a, first)
				line(b, second)
			})
		}
		rates(locales.ReadShort(), locales.WriteShort(), diskRead, diskWrite)
		rates("↓", "↑", netDown, netUp)
	})
}

func deviceMeter(value func() *float64, color s.Color, height float32, label func()) {
	ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(height+1)).Children(func() {
		label()
		ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Background(colTrack), s.Radius(height/2)).Children(func() {
			ui.Box().Style(s.Height(s.Fill), s.Radius(height/2), s.Background(color), s.Dynamic(func() s.Attr {
				var pct float32
				if v := value(); v != nil {
					pct = float32(min(100, max(0, *v)))
				}
				return s.Width(s.Percent(pct))
			}))
		})
	})
}

// Keep the dashboard overview compact. Per-device curves stay on System.
func overviewDevices(st *appState, off domain.ResourceMask) {
	ui.Dynamic(func() {
		available := st.deviceList.Get()
		if !hasActiveDevices(available) {
			if (domain.SystemMetrics|domain.ActivityMonitor|domain.AIMonitor|domain.KeyboardMonitor)&^off == 0 {
				ui.Text(locales.NoMonitors()).Style(stActionBtn).OnClick(func() { st.openSettings(settingsMonitor) })
			}
			return
		}
		var devices []remote.Device
		if off&domain.SystemMetrics != domain.SystemMetrics {
			devices = append(devices, remote.Device{ID: remote.LocalID})
		}
		for _, d := range available {
			if !d.Paused {
				devices = append(devices, d)
			}
		}
		st.section().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			sectionHeader(locales.DeviceOverview(), func() {
				ui.Text(func() string { return locales.RemoteConnected(strconv.Itoa(st.devices.Get().Online)) }).Style(stMuted)
				if len(devices) > overviewLimit {
					ui.Text("+" + strconv.Itoa(len(devices)-overviewLimit)).Style(stNumMuted)
				}
				viewAllLink(locales.DeviceOverview(), func() { st.deviceID.Set(""); st.openLiveSystem(sysTabDevices) })
			})
			width := settingsWidth(st)
			shown := devices[:min(overviewLimit, len(devices))]
			withTemps := ui.NewMemo(func() bool {
				return slices.ContainsFunc(shown, func(d remote.Device) bool { return hasComponentTemperatures(st.previewRow(d.ID)) })
			})
			ui.Box().Style(s.Width(s.Fill), s.Gap(26), s.Dynamic(func() s.Attr {
				columns := min(len(devices), overviewLimit)
				if width() < 760 {
					columns = min(2, columns)
				}
				return s.Columns(s.Repeat(columns, s.Fr(1)))
			})).Children(func() {
				for i, d := range shown {
					name := deviceName(remote.Row{Device: d})
					color := deviceColor(i)
					current := func() remote.Row { return st.previewRow(d.ID) }
					hover := ui.NewSignal(false)
					ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(8), s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Focusable().Label(locales.RemoteMonitoring(name)).OnHover(hover.Set).OnClick(func() {
						st.deviceID.Set(d.ID)
						st.openLiveSystem(sysTabDevices)
					}).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.NoShrink(true), s.Background(color), s.When(func() bool { return current().Latest() == nil }, s.Background(colBarIdle)))
							ui.Text(name).Style(stNum, deviceText(name, st.devices.Peek()), s.FontWeight(s.Semibold), s.When(hover.Get, s.TextColor(colAccent))).Tooltip(name)
							ui.Spacer()
							ui.Show(func() bool { return current().Latest() == nil }, func() { ui.Text(func() string { return deviceStatus(current()) }).Style(stSubtle) })
							temperatureCaption(func() string { return batteryTemperature(current()) })
						})
						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(3, s.Fr(1))), s.Gap(12)).Children(func() {
							for _, metric := range deviceMetrics()[:3] {
								value := func() *float64 {
									if p := current().Latest(); p != nil {
										switch metric.value {
										case domain.CPU:
											return p.CPUPct
										case domain.Memory:
											return ptMemPct(p)
										case domain.GPU:
											return p.GPUPct
										}
									}
									return nil
								}
								deviceMeter(value, color, 3, func() {
									label := metric.label
									if metric.value == domain.Memory {
										label = locales.ShortMemory()
									}
									ui.Text(label).Style(stSubtle, s.SingleLine(true))
									ui.Text(func() string { return fmtShortPct(value()) }).Style(stNum)
									componentCaption(current, metric.value, withTemps.Get)
								})
							}
						})
					})
				}
			})
		})
	})
}
