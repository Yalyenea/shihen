package ui

import (
	"math/bits"

	"shihen/internal/domain"
	"shihen/internal/locales"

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

// Flyout returns the borderless native view for the menu bar popover panel.
func Flyout(snap *ui.Signal[*domain.Snapshot], off domain.ResourceMask, onOpenMain func(), onNavigate func(page string), onQuit func(), screenshots *ScreenshotHost) func() {
	jump := func(page string) {
		if onNavigate != nil {
			onNavigate(page)
			return
		}
		if onOpenMain != nil {
			onOpenMain()
		}
	}

	return func() {
		c := ui.Current()
		bindTheme(c)
		shoot := bindScreenshot(screenshots)

		vibrant := c.Vibrancy()
		c.Root().Style(s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return s.Background(s.Transparent)
			}
			return s.Background(colCanvas)
		}))

		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14, 10, 14), s.Gap(10)).Children(func() {
			ui.Dynamic(func() {
				if msg := writeWarning(snap.Get()); msg != "" {
					ui.Text(msg).Style(stMuted, s.TextColor(colRose), s.Width(s.Fill)).OnClick(func() { jump(PageSettings) })
				}
			})
			if n := bits.OnesCount16(uint16((domain.CPU | domain.Memory | domain.GPU) &^ off)); n > 0 {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(n, s.Fr(1))), s.Gap(6)).Children(func() {
					metric := func(kind domain.ResourceMask, label string, color s.Color, get func(*domain.SystemPoint) *float64) {
						ui.Column().Style(s.Padding(5, 6), s.Gap(3), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(locales.QuickMetric(label)).OnClick(func() { jump(PageSystem) }).Children(func() {
							ui.Text(label).Style(stMicroLabel)
							ui.Text(func() string { return fmtPct(get(latestSystem(snap.Get()))) }).Style(stNum, s.FontSize(20), s.FontWeight(s.Semibold))
							ui.Text(func() string {
								return trayDetail(latestSystem(snap.Get()), kind)
							}).Style(stNumMuted, s.FontSize(11), s.SingleLine(true))
							livePlot{height: s.Height(24), fixedMax: 100}.draw(snap, locales.TrendLabel(label), liveSeries{color, get})
						})
					}
					if off&domain.CPU == 0 {
						metric(domain.CPU, "CPU", colAccent, ptCPU)
					}
					if off&domain.Memory == 0 {
						metric(domain.Memory, locales.Memory(), colTeal, ptMemPct)
					}
					if off&domain.GPU == 0 {
						metric(domain.GPU, "GPU", colCyan, ptGPU)
					}
				})
			}
			if off&(domain.Network|domain.Disk) != domain.Network|domain.Disk {
				label := locales.QuickNetwork()
				if off&domain.Network != 0 {
					label = locales.Disk()
				}
				ui.Column().Style(s.Width(s.Fill), s.Gap(5), s.Padding(6), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(label).OnClick(func() { jump(PageSystem) }).Children(func() {
					rateRow := func(label, left, right string, get func(*domain.SystemPoint) (*float64, *float64)) {
						ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fixed(64), s.Fr(1), s.Fr(1))), s.Align(s.Center)).Children(func() {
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
					if off&domain.Network == 0 {
						rateRow(locales.Network(), "↓", "↑", func(p *domain.SystemPoint) (*float64, *float64) { return p.RxBPS, p.TxBPS })
					}
					if off&domain.Disk == 0 {
						rateRow(locales.Disk(), locales.ReadShort(), locales.WriteShort(), func(p *domain.SystemPoint) (*float64, *float64) { return p.ReadBPS, p.WriteBPS })
					}
				})
			}
			if off&domain.Power == 0 {
				ui.Show(func() bool {
					p := latestSystem(snap.Get())
					return p != nil && p.BatteryPct != nil
				}, func() {
					ui.Row().Style(
						s.Width(s.Fill), s.Align(s.Center), s.Padding(5, 6), s.Gap(10),
						s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover)),
					).Label(locales.QuickMetric(locales.Battery())).OnClick(func() { jump(PageSystem) }).Children(func() {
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
			if metrics := trayMetrics(off); len(metrics) > 0 {
				flyoutApps(snap, metrics, func() { jump(PageSystem) })
			}
			if off&domain.ActivityMonitor == 0 {
				ui.Dynamic(func() {
					cur := snap.Get()
					if cur == nil || cur.History == nil {
						return
					}
					h := cur.History
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(5, 6), s.Gap(8), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(locales.QuickApps()).OnClick(func() { jump(PageApps) }).Children(func() {
						ui.Text(locales.ActiveRange(formatRangeLabel(cur.Selected, cur.CustomFromMS, cur.CustomToMS))).Style(stMuted, s.SingleLine(true))
						ui.Spacer()
						ui.Text(fmtDurationMS(h.ActiveMS + h.UnfilteredMS)).Style(stNum)
					})
				})
			}
			if off&domain.AIMonitor == 0 {
				frame, hover := hoverFrame(snap.Get)
				ui.Dynamic(func() {
					cur := frame.Get()
					if cur == nil || cur.History == nil {
						return
					}
					h := cur.History
					if len(h.LiveQuotas) > 0 {
						ui.Column().Style(
							s.Width(s.Fill),
							s.Padding(6, 6),
							s.Radius(8),
							s.Gap(8),
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(colHover)),
						).OnHover(hover).Label(locales.QuickAI()).OnClick(func() {
							jump(PageAI)
						}).Children(func() {
							compactQuotas(h.LiveQuotas, cur.AsOfMS)
						})
						return
					}
					if len(h.AI) == 0 {
						return
					}
					summary := summarizeAI(h, "all").volume()
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(5, 6),
						s.Radius(8),
						s.Align(s.Baseline),
						s.Gap(8),
						s.Cursor(s.CursorPointer),
						s.Hover(s.Background(colHover)),
					).Label(locales.QuickAI()).OnClick(func() {
						jump(PageAI)
					}).Children(func() {
						ui.Text("AI").Style(stMuted)
						ui.Spacer()
						ui.Text(summary).Style(stNumMuted)
					})
				})

			}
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
				ui.Box().Style(
					s.Width(26),
					s.Height(26),
					s.Radius(7),
					s.Align(s.Center),
					s.Justify(s.Center),
					s.TextColor(colMuted),
					s.Cursor(s.CursorPointer),
					s.Hover(s.Background(colHover), s.TextColor(colInk)),
				).Label(locales.QuickSettings()).Tooltip(locales.Settings()).OnClick(func() {
					jump(PageSettings)
				}).Children(func() {
					ui.Icon(icoSettings).Style(s.Width(14), s.Height(14))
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

func flyoutApps(snap *ui.Signal[*domain.Snapshot], metrics []resourceMetric, onSystem func()) {
	sortBy := ui.NewSignal(0)
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2)).Children(func() {
		ui.Text(locales.TopApps()).Style(stNum, s.Padding(0, 6))
		ui.Spacer()
		for i, m := range metrics {
			ui.Text(m.label).Style(
				stRangeTab, s.Padding(4, 7),
				s.When(func() bool { return sortBy.Get() == i }, stRangeTabActive),
			).Label(locales.SortBy(m.label)).Tooltip(m.hint).OnClick(func() { sortBy.Set(i) })
		}
	})
	frame, hover := hoverFrame(snap.Get)
	// Reserve all five rows so the compositor won't recenter a growing panel
	// when the first process sample arrives or the ranking changes.
	const rows, rowHeight, gap, pad = 5, 17, 9, 4
	const listHeight = rows*rowHeight + (rows-1)*gap + 2*pad
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(listHeight)).Children(func() {
		ui.Dynamic(func() {
			cur := frame.Get()
			m := metrics[sortBy.Get()]
			if cur == nil || len(cur.LiveApps) == 0 {
				ui.Text(locales.WaitingForApps()).Style(stMuted, s.Padding(6))
				return
			}
			apps := m.top(cur.LiveApps, rows)
			if len(apps) == 0 {
				ui.Text(locales.NoUsage(m.label)).Style(stMuted, s.Padding(6))
				return
			}
			ui.Column().Style(
				s.Width(s.Fill), s.Gap(gap), s.Padding(pad, 6), s.Radius(8),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover)),
			).Label(locales.QuickUsage()).OnClick(func() { onSystem() }).Children(func() {
				for _, a := range apps {
					v := m.value(a)
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fixed(70), s.Fixed(82))), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(a.Name).Style(stBody, s.SingleLine(true)).OnHover(hover).Tooltip(a.Name)
						slimBar(v*100/m.value(apps[0]), colAccent, 4)
						ui.Text(m.format(v)).Style(stNum, s.TextAlign(s.End))
					})
				}
			})
		})
	})
}
