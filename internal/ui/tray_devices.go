package ui

import (
	"fmt"
	"runtime"
	"slices"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// An empty selection preserves the original, local-only menu bar.
func ValidTrayDevice(id string, list []remote.Device) bool {
	return id == "" || slices.ContainsFunc(list, func(d remote.Device) bool {
		return !d.Paused && (id == remote.OverviewID || id == remote.TotalID || id == d.ID)
	})
}

func trayDeviceOptions(list []remote.Device) []choice[string] {
	var options []choice[string]
	for _, d := range list {
		if !d.Paused {
			options = append(options, choice[string]{d.ID, deviceName(remote.Row{Device: d})})
		}
	}
	if len(options) == 0 {
		return nil
	}
	options = append([]choice[string]{{remote.OverviewID, locales.Overview()}, {"", locales.RemoteLocal()}}, options...)
	return append(options, choice[string]{remote.TotalID, locales.Combined()})
}

func shortTrayName(name string) string {
	return shortDeviceName(name, 9)
}

// Use a fixed estimate for layout decisions. The selector should not jump
// between tabs and a menu when the selected font weight changes.
func trayNameWidth(name string, ascii, wide int) int {
	w := 0
	for _, r := range name {
		switch {
		case r == 'W' || r == 'M' || r == '@' || r == '%':
			w += ascii + (ascii*2+2)/3
		case r >= 'A' && r <= 'Z' || r == 'w' || r == 'm':
			w += ascii + 2
		case r < 128:
			w += ascii
		case r > 0xffff:
			w += wide + 4
		default:
			w += wide
		}
	}
	return w
}

func (cfg TrayConfig) includesDevice(r remote.Row) bool {
	return !r.Paused && (r.ID != remote.LocalID || cfg.localOff&domain.SystemMetrics != domain.SystemMetrics)
}

// The number of columns stays stable while readings change. Budget for a
// three-digit percentage or a pair of rates including the column spacing.
func (f trayField) width(compact, labels bool) int {
	switch {
	case compact && f.rate():
		return 120
	case compact && labels:
		return 80
	case compact:
		return 44
	case labels || f.rate():
		return 60
	default:
		return 35
	}
}

// Keep the same leading metrics, in order, for each visible device. Decide
// what fits before formatting any readings or allocating output columns.
func overviewTrayColumns(cfg TrayConfig, fields []trayField) []TrayColumn {
	if len(fields) == 0 {
		return []TrayColumn{{Top: TrayRow{Value: locales.Overview()}}}
	}
	rows := cfg.overview.Rows
	total := 0
	for i := range rows {
		if cfg.includesDevice(rows[i]) {
			total++
		}
	}
	const budget = 420
	compact := cfg.Style == TrayStyleCompact
	var widths [len(trayOrder{}) + 1]int
	for i, f := range fields {
		widths[i+1] = widths[i] + f.width(compact, !cfg.HideLabels)
	}
	// With a single percentage, a shared heading can fit another device
	// without dropping the metric name or repeating it beside every value.
	commonLabel := compact && !cfg.HideLabels && !fields[0].rate()
	required := func(cols, count int) int {
		if cols == 1 && commonLabel {
			return widths[1] + fields[0].width(true, false)*(count-1)
		}
		return widths[cols] * count
	}
	type host struct {
		label string
		point *domain.SystemPoint
	}
	var hosts [8]host
	shown, names := 0, 0
	for i := range rows {
		row := &rows[i]
		if !cfg.includesDevice(*row) {
			continue
		}
		name := shortTrayName(deviceStem(deviceName(*row), rows))
		width := max(24, trayNameWidth(name, 6, 10))
		if compact {
			width = trayNameWidth(name, 8, 14)
		}
		names += width + 6
		extra := 0
		if shown+1 < total {
			extra = 32
		}
		k := len(fields)
		for k > 0 && names+required(k, shown+1)+extra > budget {
			k--
		}
		if k == 0 || shown == len(hosts) {
			break
		}
		fields = fields[:k]
		hosts[shown] = host{name, row.Latest()}
		shown++
	}
	cols := make([]TrayColumn, 0, shown*(len(fields)+1)+1)
	for _, h := range hosts[:shown] {
		cols = append(cols, TrayColumn{Top: TrayRow{Value: h.label}})
		cols = cfg.appendMetrics(cols, fields, h.point, nil)
	}
	if commonLabel && len(fields) == 1 && shown > 1 {
		cols[0].Top.Label = cols[1].Top.Label
		for i := 1; i < len(cols); i += 2 {
			cols[i].Top.Label = ""
		}
	}
	if hidden := total - shown; hidden > 0 {
		cols = append(cols, TrayColumn{Top: TrayRow{Value: fmt.Sprintf("+%d", hidden)}})
	}
	return cols
}

func traySourceOff(cfg TrayConfig, off domain.ResourceMask) domain.ResourceMask {
	if cfg.DeviceID != "" {
		return domain.Power | domain.Thermal | domain.ActivityMonitor | domain.AIMonitor
	}
	return off
}

// TrayReading projects a system-only frame for remote devices. Local process
// rankings, battery and activity must never be attributed to another computer.
func TrayReading(snap *domain.Snapshot, cfg TrayConfig, off domain.ResourceMask, v *remote.View) (*domain.Snapshot, TrayConfig, domain.ResourceMask, string) {
	localOff := off
	off = traySourceOff(cfg, off)
	cfg = cfg.Visible(off)
	if cfg.DeviceID == "" {
		return snap, cfg, off, ""
	}
	if v == nil {
		v = new(remote.View)
	}
	if cfg.DeviceID == remote.OverviewID {
		cfg.overview = v
		cfg.localOff = localOff
		frame := &domain.Snapshot{}
		if snap != nil {
			frame.Status = snap.Status
			frame.LastCommitMS = snap.LastCommitMS
		}
		return frame, cfg, off, locales.Overview() + " · " + locales.RemoteConnected(fmt.Sprint(v.Online))
	}
	row := deviceRow(v, cfg.DeviceID)
	name := deviceName(row)
	label := name
	if row.ID == remote.TotalID {
		label = fmt.Sprintf("%s %d", locales.Combined(), v.Online)
		name += " · " + locales.RemoteConnected(fmt.Sprint(v.Online))
	} else if row.ID == "" {
		name = locales.RemoteOffline()
		label = "—"
	} else {
		label = shortTrayName(deviceStem(name, v.Rows))
		if row.Latest() == nil {
			name += " · " + deviceStatus(row)
		}
	}
	cfg.sourceLabel = label
	frame := &domain.Snapshot{Recent: row.Recent, AsOfMS: time.Now().UnixMilli()}
	if snap != nil {
		frame.Status = snap.Status
		frame.LastCommitMS = snap.LastCommitMS
	}
	return frame, cfg, off, name
}

func (st *appState) trayReading() (*domain.Snapshot, TrayConfig) {
	cfg := st.trayCfg.Get()
	var v *remote.View
	if st.devices != nil {
		v = st.devices.Get()
	}
	snap, cfg, _, _ := TrayReading(st.snap.Get(), cfg, st.disabled(), v)
	return snap, cfg
}

func trayChoiceLabel(name string) string {
	if runtime.GOOS == "darwin" {
		return locales.TrayChoose(name)
	}
	return locales.TrayChooseDesktop(name)
}

func trayPicker(options []choice[string], selected func() string, choose func(string), compact bool) {
	// Keep quick access to Overview, Local and Total. Many hosts or long
	// names use one system menu, which has its own scrolling and keyboard.
	estimate := 0
	for _, o := range options {
		estimate += trayNameWidth(o.label, 6, 12) + 15
	}
	grouped := len(options) > 7 || estimate > 308
	tabStyle := s.Of(stRangeTab, s.Padding(5, 8), s.When(compact, s.Padding(4, 6), s.FontSize(11)))
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(3)).Children(func() {
		if !compact {
			ui.Text(locales.TrayDevice()).Style(stBody, s.FontWeight(s.Medium), s.NoWrap(true))
			ui.Spacer()
		}
		tab := func(option choice[string]) {
			ui.Text(option.label).Style(tabStyle, s.SingleLine(true), s.Ellipsis(deviceEllipsis(option.label)),
				s.When(func() bool { return selected() == option.value }, stRangeTabActive, s.TextColor(colAccent))).Label(trayChoiceLabel(option.label)).OnClick(func() { choose(option.value) })
		}
		if !grouped {
			for _, o := range options {
				tab(o)
			}
			return
		}
		tab(options[0])
		tab(options[1])
		hosts := options[2 : len(options)-1]
		active := func() bool {
			id := selected()
			return id != "" && id != remote.TotalID && id != remote.OverviewID
		}
		current := func() string {
			for _, o := range hosts {
				if o.value == selected() {
					return o.label
				}
			}
			return locales.Devices()
		}
		ui.Row().Style(tabStyle, s.Align(s.Center), s.Gap(3), s.MinWidth(0), s.MaxWidth(172), s.When(compact, s.MaxWidth(124)), s.When(active, stRangeTabActive, s.TextColor(colAccent))).
			Label(trayChoiceLabel(locales.Devices())).Menu(func(m *ui.Menu) {
			for _, o := range hosts {
				m.Item(o.label).Radio(o.value == selected()).OnClick(func() { choose(o.value) })
			}
		}).Children(func() {
			ui.Text(current).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis(func() string { return deviceEllipsis(current()) })).Tooltip(current)
			ui.Icon(icoChevronDown).Style(stChevron)
		})
		tab(options[len(options)-1])
	})
}

func (st *appState) trayDevices() {
	if st.deviceList == nil {
		return
	}
	ui.Dynamic(func() {
		options := trayDeviceOptions(st.deviceList.Get())
		if len(options) == 0 {
			return
		}
		trayPicker(options, func() string { return st.trayCfg.Get().DeviceID }, func(id string) {
			st.updateTray(func(cfg *TrayConfig) { cfg.DeviceID = id })
		}, false)
	})
}

func (st *appState) pinDevice(id string) {
	if id == remote.LocalID {
		id = ""
	}
	if st.onTrayChange == nil {
		return
	}
	selected := func() bool { return st.trayCfg.Get().DeviceID == id }
	label := func() string {
		if runtime.GOOS == "darwin" {
			if selected() {
				return locales.TrayPinned()
			}
			return locales.TrayPin()
		}
		if selected() {
			return locales.TrayPinnedDesktop()
		}
		return locales.TrayPinDesktop()
	}
	ui.Text(label).Style(stInlineLink, s.TextColor(colAccent), s.When(selected, s.TextColor(colMuted))).Disabled(selected).OnClick(func() {
		st.updateTray(func(c *TrayConfig) { c.DeviceID = id })
	})
}

func DeviceFlyout(local *ui.Signal[*domain.Snapshot], off domain.ResourceMask, cfg TrayConfig, open func(), navigate func(Destination), quit func(), shot *ScreenshotHost, m *remote.Monitor, update func(func(*TrayConfig))) func() {
	onRank := func(kind domain.ResourceMask) {
		// Keep local cfg in sync so switching devices and returning within the
		// same popover reopens on the last selected ranking metric.
		cfg.RankBy = kind
		if update != nil {
			update(func(c *TrayConfig) { c.RankBy = kind })
		}
	}
	if m == nil {
		return flyoutView(local, off, cfg, open, navigate, quit, shot, onRank)
	}
	selected := ui.NewSignal(cfg.DeviceID)
	return func() {
		options := trayDeviceOptions(m.Devices())
		if len(options) == 0 {
			flyoutView(local, off, cfg, open, navigate, quit, shot, onRank)()
			return
		}
		ui.OnCleanup(m.Preview())
		flyoutFrame(local, selected.Peek, open, navigate, quit, shot, func(shoot *screenshots, jump func(Destination)) {
			trayPicker(options, selected.Get, func(key string) {
				if key != selected.Peek() {
					if update != nil {
						update(func(c *TrayConfig) { c.DeviceID = key })
					}
					selected.Set(key)
				}
			}, true)
			ui.Show(func() bool { return selected.Get() == "" }, func() {
				flyoutReadings(local, off, cfg, shoot, jump, onRank)
			}, func() {
				view := ui.NewSignal(new(remote.View))
				frame := ui.NewSignal[*domain.Snapshot](nil)
				type input struct {
					local *domain.Snapshot
					id    string
				}
				// A peer update may reuse the local snapshot pointer.
				ui.WatchFunc(func() input { return input{local.Get(), selected.Get()} }, func(in, _ input) {
					v := m.View(time.Now(), in.local)
					view.Set(&v)
					if in.id != remote.OverviewID {
						next := cfg
						next.DeviceID = in.id
						reading, _, _, _ := TrayReading(in.local, next, off, &v)
						frame.Set(reading)
					}
				}, nil)
				ui.Show(func() bool { return selected.Get() == remote.OverviewID }, func() {
					flyoutDevices(view, cfg, off, jump)
				}, func() {
					next := cfg
					next.DeviceID = selected.Peek()
					flyoutReadings(frame, traySourceOff(next, off), next, shoot, jump, nil)
					current := func() remote.Row { return deviceRow(view.Get(), selected.Get()) }
					ui.Show(func() bool { return current().Latest() == nil }, func() {
						ui.Text(func() string { return deviceStatus(current()) }).Style(stMuted, s.Padding(0, 6))
					})
				})
			})
		})
	}
}

// Use the user's priority for the three comparison columns, then fill
// any remaining space with the standard CPU, memory and GPU readings.
func quickDeviceMetrics(cfg TrayConfig) []choice[domain.ResourceMask] {
	available := deviceMetrics()
	available[1].label = locales.ShortMemory()
	result := make([]choice[domain.ResourceMask], 0, 3)
	var shown domain.ResourceMask
	for _, kind := range cfg.order() {
		if kind == domain.AIMonitor || !*cfg.metricFlag(kind) {
			continue
		}
		for _, m := range available {
			if kind == m.value {
				result = append(result, m)
				shown |= kind
				if len(result) == 3 {
					return result
				}
				break
			}
		}
	}
	for _, m := range available {
		if shown&m.value == 0 {
			result = append(result, m)
			if len(result) == 3 {
				break
			}
		}
	}
	return result
}

func quickDeviceRate(p *domain.SystemPoint, kind domain.ResourceMask, second bool) string {
	if p == nil {
		return "—"
	}
	if kind == domain.Disk {
		if second {
			return locales.WriteShort() + " " + fmtCompactRate(p.WriteBPS)
		}
		return locales.ReadShort() + " " + fmtCompactRate(p.ReadBPS)
	}
	if second {
		return "↓ " + fmtCompactRate(p.RxBPS)
	}
	return "↑ " + fmtCompactRate(p.TxBPS)
}

func flyoutDevices(view *ui.Signal[*remote.View], cfg TrayConfig, off domain.ResourceMask, navigate func(Destination)) {
	metrics := quickDeviceMetrics(cfg)
	columns := s.Columns(s.Tracks(s.Fr(1), s.Fixed(54), s.Fixed(54), s.Fixed(54)))
	ui.Box().Style(s.Width(s.Fill), columns, s.Gap(8), s.Padding(4, 10, 0, 6)).Children(func() {
		ui.Text(func() string { return locales.RemoteConnected(fmt.Sprint(view.Get().Online)) }).Style(stMicroLabel)
		for _, metric := range metrics {
			ui.Text(metric.label).Style(stMicroLabel, s.TextAlign(s.End))
		}
	})
	ids := ui.NewMemoFunc(func() []remote.Device {
		var list []remote.Device
		for _, r := range view.Get().Rows {
			if !r.Paused && (r.ID != remote.LocalID || off&domain.SystemMetrics != domain.SystemMetrics) {
				list = append(list, r.Device)
			}
		}
		return list
	}, slices.Equal[[]remote.Device])
	ui.Dynamic(func() {
		list := ids.Get()
		row := func(i int, d remote.Device) {
			name := deviceName(remote.Row{Device: d})
			current := func() remote.Row { return deviceRow(view.Get(), d.ID) }
			color := deviceColor(i)
			if d.ID == remote.TotalID {
				color = colInk
			}
			ui.Box().Style(stFlyoutRow, columns, s.Gap(8), s.Padding(0, 10, 0, 6)).Label(locales.RemoteMonitoring(name)).OnClick(func() {
				if navigate != nil {
					navigate(Destination{Page: PageSystem, DeviceID: d.ID})
				}
			}).Children(func() {
				ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(func() {
					if d.ID == remote.TotalID {
						ui.Text("Σ").Style(stMicroLabel)
					} else {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.NoShrink(true), s.Background(color), s.When(func() bool { return current().Latest() == nil }, s.Background(colBarIdle)))
					}
					ui.Text(name).Style(stNum, deviceText(name, view.Peek()), s.FontSize(12)).Tooltip(func() string { return name + " · " + deviceStatus(current()) })
				})
				for _, metric := range metrics {
					kind := metric.value
					if kind == domain.Disk || kind == domain.Network {
						ui.Column().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
							for j := range 2 {
								ui.Text(func() string { return quickDeviceRate(current().Latest(), kind, j == 1) }).Style(stNum, s.FontSize(10))
							}
						})
						continue
					}
					value := func() *float64 {
						if p := current().Latest(); p != nil {
							return comparisonValue(p, kind)
						}
						return nil
					}
					deviceMeter(value, color, 3, func() {
						ui.Text(func() string { return fmtShortPct(value()) }).Style(stNum, s.Width(s.Fill), s.FontSize(12), s.TextAlign(s.End))
					})
				}
			})
		}
		body := func() {
			for i, d := range list {
				row(i, d)
			}
		}
		if len(list) > 5 {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(5*flyoutRowHeight)).Children(func() { ui.Column().Style(s.Width(s.Fill)).Children(body) })
		} else {
			ui.Column().Style(s.Width(s.Fill)).Children(body)
		}
		row(len(list), remote.Device{ID: remote.TotalID})
	})
}
