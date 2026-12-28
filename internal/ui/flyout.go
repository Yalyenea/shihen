package ui

import (
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// FormatTrayTitle formats a compact live readout for the macOS menu bar using default settings.
func FormatTrayTitle(snap *domain.Snapshot) string {
	return FormatTrayTitleWithConfig(snap, DefaultTrayConfig())
}

// Keep the tooltip anchor mounted while the pointer is on its reading.
// Returning the same pointer keeps the memo's subscribers from rebuilding.
func hoverFrame(read func() *domain.Snapshot) (*ui.Memo[*domain.Snapshot], func(bool)) {
	held := ui.NewSignal[*domain.Snapshot](nil)
	frame := ui.NewMemo(func() *domain.Snapshot {
		if frozen := held.Get(); frozen != nil {
			return frozen
		}
		return read()
	})
	return frame, func(inside bool) {
		if inside {
			held.Set(frame.Peek())
		} else {
			held.Set(nil)
		}
	}
}

const (
	flyoutRowHeight = 28
	flyoutPaddingX  = 14
)

var stFlyoutRow = s.Of(
	s.Width(s.Fill), s.Height(flyoutRowHeight), s.Align(s.Center),
	s.Padding(0, 6), s.Radius(8), s.Cursor(s.CursorPointer),
	s.Hover(s.Background(colHover)),
)

// Flyout returns the borderless native view for the menu bar popover panel.
func Flyout(snap *ui.Signal[*domain.Snapshot], off domain.ResourceMask, cfg TrayConfig, onOpenMain func(), onNavigate func(Destination), onQuit func(), shot *ScreenshotHost) func() {
	return DeviceFlyout(snap, off, cfg, onOpenMain, onNavigate, onQuit, shot, FlyoutActions{})
}

type FlyoutActions struct {
	Devices       *remote.Monitor
	Refresh       domain.RefreshSeconds
	UpdateTray    func(func(*TrayConfig))
	RefreshQuotas func(string)
}

func DeviceFlyout(snap *ui.Signal[*domain.Snapshot], off domain.ResourceMask, cfg TrayConfig, onOpenMain func(), onNavigate func(Destination), onQuit func(), shot *ScreenshotHost, actions FlyoutActions) func() {
	devices := actions.Devices
	return func() {
		jump := func(target Destination) {
			if onNavigate != nil {
				onNavigate(target)
				return
			}
			if onOpenMain != nil {
				onOpenMain()
			}
		}

		c := ui.Current()
		bindTheme(c)
		shoot := bindScreenshot(shot)

		vibrant := c.Vibrancy()
		c.Root().Style(s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return s.Background(s.Transparent)
			}
			return s.Background(colCanvas)
		}))

		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12, flyoutPaddingX, 10, flyoutPaddingX), s.Gap(8)).Children(func() {
			ui.Dynamic(func() {
				if msg := writeWarning(snap.Get()); msg != "" {
					ui.Text(msg).Style(stMuted, s.TextColor(colRose), s.Width(s.Fill)).OnClick(func() { jump(Destination{Page: PageSettings, SettingsTab: settingsStorage}) })
				}
			})
			localTemperatures := ui.NewMemo(func() remote.DeviceInfo {
				var info remote.DeviceInfo
				if cfg.QuickTemperatures && devices != nil && latestSystem(snap.Get()) != nil {
					info.SetTemperatures(devices.Temperatures(off))
				}
				return info
			})
			flyoutReadings(snap, off, cfg, localTemperatures.Get, shoot, jump, actions.RefreshQuotas, func() {
				if devices == nil || !cfg.showDeviceRows(devices.Devices()) {
					return
				}
				if cfg.QuickTemperatures {
					ui.OnCleanup(devices.RequestTemperatures())
				}
				ui.OnCleanup(devices.Preview(actions.Refresh, cfg.HiddenRows))
				shoot.target(ui.Column()).Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					flyoutDevices(snap, devices, cfg, jump)
				})
			}, func(kind domain.ResourceMask) {
				if actions.UpdateTray != nil {
					actions.UpdateTray(func(c *TrayConfig) { c.RankBy = kind })
				}
			})
			ui.DynamicOn(func() string { return agentWarning(snap.Get()) }, func(msg string) {
				if msg != "" {
					first, _, _ := strings.Cut(msg, "\n")
					ui.Text("●  "+first).Style(stInlineLink, s.TextColor(colAmber), s.SingleLine(true), s.Width(s.Fill)).Role(ui.RoleButton).Focusable().Label(locales.AgentRecords()).Tooltip(msg).OnClick(func() { jump(Destination{Page: PageAI, AgentAlerts: true}) })
				}
			})
			// Clean borderless actions row.
			actions := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(2, 0, 0, 0), s.Gap(4))
			if shoot != nil {
				shoot.page.actions = actions
			}
			actions.Children(func() {
				ui.Text(locales.OpenShihen()).Style(
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(colInk),
					s.Padding(5, 8),
					s.Radius(7),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colHover)),
				).OnClick(func() {
					if onOpenMain != nil {
						onOpenMain()
					}
				})
				ui.Spacer()
				screenshotButton(shoot)
				toolbarIconButton(icoSettings).Label(locales.QuickSettings()).Tooltip(locales.Settings()).OnClick(func() {
					jump(Destination{Page: PageSettings})
				})
				ui.Text(locales.Quit()).Style(
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(colMuted),
					s.Padding(5, 8),
					s.Radius(7),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colHover), s.TextColor(colRose)),
				).OnClick(func() {
					if onQuit != nil {
						onQuit()
					}
				})
			})
		})
	}
}

type flyoutMetric struct {
	kind  domain.ResourceMask
	label string
	liveSeries
}

func (cfg TrayConfig) flyoutMetrics(off domain.ResourceMask) []flyoutMetric {
	metrics := make([]flyoutMetric, 0, 3)
	for _, kind := range cfg.order() {
		if off&kind != 0 {
			continue
		}
		switch kind {
		case domain.CPU:
			metrics = append(metrics, flyoutMetric{kind, "CPU", liveSeries{colAccent, ptCPU}})
		case domain.Memory:
			metrics = append(metrics, flyoutMetric{kind, locales.Memory(), liveSeries{colTeal, ptMemPct}})
		case domain.GPU:
			metrics = append(metrics, flyoutMetric{kind, "GPU", liveSeries{colCyan, ptGPU}})
		}
	}
	return metrics
}

func flyoutReadings(snap *ui.Signal[*domain.Snapshot], off domain.ResourceMask, cfg TrayConfig, temperatures func() remote.DeviceInfo, shoot *screenshots, jump func(Destination), refreshQuotas func(string), devices func(), onRank func(domain.ResourceMask)) {
	cfg = cfg.normalized()
	// Hiding a local reading must not change which app rankings can be used.
	showAgentMemory := cfg.QuickAgentMemory && off&agentMemoryMonitors == 0
	rankings := cfg.trayMetrics(off)
	off |= cfg.QuickHidden
	if metrics := cfg.flyoutMetrics(off); len(metrics) > 0 {
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(len(metrics), s.Fr(1))), s.Gap(6)).Children(func() {
			for _, metric := range metrics {
				shoot.target(ui.Column()).Style(s.Padding(5, 6), s.Gap(3), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(locales.QuickMetric(metric.label)).OnClick(func() { jump(Destination{Page: PageSystem, Metric: metric.kind}) }).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(3)).Children(func() {
						ui.Text(metric.label).Style(stMicroLabel, s.MinWidth(0), s.SingleLine(true))
						ui.Spacer()
						temperatureCaption(func() string { return componentLabel(temperatures(), metric.kind) })
					})
					ui.Text(func() string { return fmtPct(metric.value(latestSystem(snap.Get()))) }).Style(stNum, s.FontSize(20), s.FontWeight(s.Semibold))
					ui.Text(func() string {
						return trayDetail(latestSystem(snap.Get()), metric.kind)
					}).Style(stNumMuted, s.FontSize(11), s.SingleLine(true))
					livePlot{height: s.Height(24), fixedMax: 100}.draw(snap, locales.TrendLabel(metric.label), metric.liveSeries)
				})
			}
		})
	}
	if off&(domain.Network|domain.Disk) != domain.Network|domain.Disk {
		shoot.target(ui.Column()).Style(s.Width(s.Fill)).Children(func() {
			rateRow := func(kind domain.ResourceMask, label, left, right string, get func(*domain.SystemPoint) (*float64, *float64)) {
				ui.Box().Style(stFlyoutRow, s.Columns(s.Tracks(s.Fixed(64), s.Fr(1), s.Fr(1)))).Label(locales.QuickMetric(label)).OnClick(func() {
					jump(Destination{Page: PageSystem, Metric: kind})
				}).Children(func() {
					ui.Text(label).Style(stMuted)
					for i, prefix := range []string{left, right} {
						ui.Text(func() string {
							var a, b *float64
							if p := latestSystem(snap.Get()); p != nil {
								a, b = get(p)
							}
							if i == 0 {
								return prefix + " " + fmtRateBPS(a)
							}
							return prefix + " " + fmtRateBPS(b)
						}).Style(stNum, s.FontSize(12), s.TextAlign(s.End))
					}
				})
			}
			for _, kind := range cfg.order() {
				if off&kind != 0 {
					continue
				}
				switch kind {
				case domain.Network:
					rateRow(kind, locales.Network(), "↓", "↑", func(p *domain.SystemPoint) (*float64, *float64) { return p.RxBPS, p.TxBPS })
				case domain.Disk:
					rateRow(kind, locales.Disk(), locales.ReadShort(), locales.WriteShort(), func(p *domain.SystemPoint) (*float64, *float64) { return p.ReadBPS, p.WriteBPS })
				}
			}
		})
	}
	if off&domain.Power == 0 {
		ui.Show(func() bool {
			p := latestSystem(snap.Get())
			return p != nil && p.BatteryPct != nil
		}, func() {
			shoot.target(ui.Row()).Style(stFlyoutRow, s.Gap(10)).Label(locales.QuickMetric(locales.Battery())).OnClick(func() { jump(Destination{Page: PageSystem, Metric: domain.Power}) }).Children(func() {
				ui.Text(locales.Battery()).Style(stMuted)
				ui.Spacer()
				ui.Text(func() string {
					detail, _ := formatBatteryDetail(latestSystem(snap.Get()))
					return detail
				}).Style(stMuted, s.FontSize(11), s.SingleLine(true))
				ui.Text(func() string { return formatBatteryPrimary(latestSystem(snap.Get())) }).Style(stNum)
			})
		})
	}
	devices()
	if showAgentMemory {
		flyoutAgentMemory(snap, shoot, jump)
	}
	if !cfg.HideRanking && len(rankings) > 0 {
		flyoutApps(shoot, snap, rankings, cfg, jump, onRank)
	}
	if off&domain.ActivityMonitor == 0 {
		ui.Dynamic(func() {
			cur := snap.Get()
			if cur == nil || cur.History == nil {
				return
			}
			h := cur.History
			shoot.target(ui.Row()).Style(stFlyoutRow, s.Gap(8)).Label(locales.QuickApps()).OnClick(func() { jump(Destination{Page: PageApps}) }).Children(func() {
				ui.Text(locales.ActiveRange(formatRangeLabel(cur.Selected, cur.CustomFromMS, cur.CustomToMS))).Style(stMuted, s.SingleLine(true))
				ui.Spacer()
				ui.Text(fmtDurationMS(h.ActiveMS + h.UnfilteredMS)).Style(stNum)
			})
		})
	}
	if off&domain.AIMonitor == 0 {
		flyoutAI(snap, shoot, jump, refreshQuotas)
	}
}

func flyoutAI(snap *ui.Signal[*domain.Snapshot], shoot *screenshots, jump func(Destination), refresh func(string)) {
	const inset = 6
	panel := ui.Current().Size()
	width := func() float32 { return panel.Get().Width - 2*(flyoutPaddingX+inset) }
	frame, hover := hoverFrame(snap.Get)
	history := ui.NewMemo(func() *domain.History {
		if f := frame.Get(); f != nil {
			return f.History
		}
		return nil
	})
	open := func() { jump(Destination{Page: PageAI}) }
	ui.Show(func() bool {
		h := history.Get()
		return h != nil && (len(h.LiveQuotas) > 0 || len(h.AI) > 0 || refresh != nil && len(frame.Get().QuotaSources) > 0)
	}, func() {
		summary := ui.NewMemo(func() string {
			h := history.Get()
			if h != nil && len(h.LiveQuotas) == 0 && len(h.AI) > 0 {
				return summarizeAI(h, "all").volume()
			}
			return ""
		})
		shoot.target(ui.Column()).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Row().Style(stInlineLink, s.Padding(4, inset), s.Align(s.Center), s.Gap(3)).
					Role(ui.RoleButton).Focusable().Label(locales.QuickAI()).OnClick(open).Children(func() {
					ui.Text(func() string {
						if summary.Get() != "" {
							return locales.AiUsage()
						}
						return locales.AiQuota()
					}).Style(stNum)
					ui.Icon(icoChevronRight).Style(stChevron)
				})
				ui.Spacer()
				ui.Show(func() bool { return summary.Get() != "" }, func() {
					ui.Text(summary).Style(stInlineLink, stNumMuted, s.Padding(4, inset)).OnClick(open)
				})
				quotaRefreshButton(snap, nil, refresh, true)
			})
			ui.DynamicOn(history.Get, func(h *domain.History) {
				if h == nil || len(h.LiveQuotas) == 0 {
					return
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, inset, 5, inset), s.Cursor(s.CursorPointer)).OnHover(hover).OnClick(open).Children(func() {
					shoot.compactQuotas(h.LiveQuotas, frame.Peek().AsOfMS, width)
				})
			})
		})
	})
}

func flyoutApps(shoot *screenshots, snap *ui.Signal[*domain.Snapshot], metrics []resourceMetric, cfg TrayConfig, jump func(Destination), onRank func(domain.ResourceMask)) {
	sortBy := ui.NewSignal(cfg.rankIndex(metrics))
	expanded := ui.NewSignal(false)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
		ui.Row().Style(stInlineLink, s.Padding(4, 5), s.Align(s.Center), s.Gap(3)).Label(locales.QuickUsage()).OnClick(func() {
			expanded.Set(!expanded.Peek())
		}).Children(func() {
			ui.Text(locales.TopApps()).Style(stNum)
			ui.Show(expanded, func() { ui.Icon(icoChevronUp).Style(stChevron) }, func() { ui.Icon(icoChevronDown).Style(stChevron) })
		})
		ui.Spacer()
		for i, m := range metrics {
			ui.Text(m.label).Style(
				stRangeTab, s.Padding(4, 7),
				s.When(func() bool { return sortBy.Get() == i }, stRangeTabActive),
			).Label(locales.SortBy(m.label)).Tooltip(m.hint).OnClick(func() {
				if sortBy.Peek() != i {
					sortBy.Set(i)
					if onRank != nil {
						onRank(m.kind)
					}
				}
			})
		}
	})
	ui.DynamicOn(expanded.Get, func(open bool) {
		filter := newAppFilter()
		if open {
			searchField(filter.query, locales.FilterApps(), locales.FilterApps()).Style(s.Width(s.Fill))
		}
		ui.DynamicOn(sortBy.Get, func(i int) {
			flyoutRanking(shoot, snap, metrics[i], cfg.Rows, open, filter, jump)
		})
	})
}

func flyoutRanking(shoot *screenshots, snap *ui.Signal[*domain.Snapshot], m resourceMetric, compactRows int, expanded bool, filter appFilter, jump func(Destination)) {
	const expandedRows = 10
	frame, hover := hoverFrame(snap.Get)
	apps := ui.NewMemoFunc(func() []domain.AppResource {
		cur := frame.Get()
		if cur == nil {
			return nil
		}
		if !expanded {
			return m.top(cur.LiveApps, compactRows)
		}
		q := filter.current()
		ranked := make([]domain.AppResource, 0, len(cur.LiveApps))
		for _, app := range cur.LiveApps {
			if app.Omitted&m.kind == 0 && (q.active() || m.value(app) > 0) && q.matches(app.Name, app.AppID) {
				ranked = append(ranked, app)
			}
		}
		slices.SortFunc(ranked, m.compare)
		return ranked
	}, slices.Equal)
	// Reserve the full ranking during live updates so the popover stays
	// anchored. Search results can take less space, and the screen bounds it.
	height := func() float32 {
		if !expanded {
			return float32(compactRows * flyoutRowHeight)
		}
		if filter.current().active() {
			return float32(max(2, min(expandedRows, len(apps.Get()))) * flyoutRowHeight)
		}
		return expandedRows * flyoutRowHeight
	}
	shoot.target(ui.Column()).Style(s.Width(s.Fill), s.Height(height), s.MinHeight(flyoutRowHeight)).OnHover(hover).Children(func() {
		ui.Show(func() bool { return len(apps.Get()) > 0 }, func() {
			peak := ui.NewMemo(func() float64 {
				if items := apps.Get(); len(items) > 0 {
					return m.value(items[0])
				}
				return 0
			})
			list := ui.List(apps, func(a domain.AppResource) comparedApp { return comparedApp{id: a.AppID, name: a.Name} }, func(a domain.AppResource, _ ui.ListRow) {
				v := m.value(a)
				ui.Box().Style(stFlyoutRow, s.Columns(s.Tracks(s.Fr(1), s.Fixed(70), s.Fixed(82))), s.Gap(8)).Label(locales.QuickMetric(a.Name)).OnClick(func() {
					jump(Destination{Page: PageSystem, Metric: m.kind, App: a.Name, AppID: a.AppID})
				}).Children(func() {
					ui.Text(a.Name).Style(stBody, s.SingleLine(true)).Tooltip(a.Name)
					ui.DynamicOn(peak.Get, func(high float64) {
						var pct float64
						if high > 0 {
							pct = v * 100 / high
						}
						slimBar(pct, colAccent, 4)
					})
					ui.Text(m.format(v)).Style(stNum, s.TextAlign(s.End))
				})
			}).RowHeight(flyoutRowHeight).KeepOffset(true).Style(s.Width(s.Fill), s.Height(s.Fill))
			list.Scrollbars(false)
			ui.Watch(filter.query.Get, func(_, _ string) { list.ScrollTo(0, s.Start) })
		}, func() {
			ui.Text(func() string {
				if cur := frame.Get(); cur == nil || len(cur.LiveApps) == 0 {
					return locales.WaitingForApps()
				}
				if filter.current().active() {
					return locales.NoMatches()
				}
				return locales.NoUsage(m.label)
			}).Style(stMuted, s.Padding(6))
		})
	})
	if expanded {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(0, 0, 0, 6)).Children(func() {
			ui.Text(func() string { return locales.AppCount(len(apps.Get())) }).Style(stMuted)
			ui.Spacer()
			viewAllLink(locales.ViewAll(), func() { jump(Destination{Page: PageSystem, Metric: m.kind, AllApps: true}) })
		})
	}
}
