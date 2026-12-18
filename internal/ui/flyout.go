package ui

import (
	"fmt"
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

// Flyout returns the borderless native view for the menu bar popover panel.
func Flyout(snap *ui.Signal[*domain.Snapshot], off domain.ResourceMask, onOpenMain func(), onNavigate func(page string), onQuit func()) func() {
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
		light, dark := makeThemes()
		c.SetThemes(light, dark)

		vibrant := c.Vibrancy()
		c.Root().Style(s.Dynamic(func() s.Attr {
			if vibrant.Get() {
				return s.Background(s.Transparent)
			}
			return s.Background(colCanvas)
		}))

		ui.Column().Style(s.Width(s.Fill), s.Padding(12, 14, 10, 14), s.Gap(10)).Children(func() {
			if n := bits.OnesCount16(uint16((domain.CPU | domain.Memory | domain.GPU) &^ off)); n > 0 {
				ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(n, s.Fr(1))), s.Gap(6)).Children(func() {
					metric := func(label string, color s.Color, get func(*domain.SystemPoint) *float64) {
						ui.Column().Style(s.Padding(5, 6), s.Gap(3), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(locales.QuickMetric(label)).OnClick(func() { jump(PageSystem) }).Children(func() {
							ui.Text(label).Style(stMicroLabel)
							ui.Text(func() string { return fmtPct(get(latestSystem(snap.Get()))) }).Style(stNum, s.FontSize(20), s.FontWeight(s.Semibold))
							sparklineSeries(snap, locales.TrendLabel(label), 24, 100, color, func(p domain.SystemPoint) (float64, bool) {
								v := get(&p)
								if v == nil {
									return 0, false
								}
								return *v, true
							})
						})
					}
					if off&domain.CPU == 0 {
						metric("CPU", colAccent, ptCPU)
					}
					if off&domain.Memory == 0 {
						metric(locales.Memory(), colTeal, ptMemPct)
					}
					if off&domain.GPU == 0 {
						metric("GPU", colCyan, ptGPU)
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
				// AI Quota or compact 1-line AI summary when quotas are absent (clicks to AI).
				ui.Dynamic(func() {
					cur := snap.Get()
					if cur == nil || cur.History == nil {
						return
					}
					h := cur.History
					if len(h.Quotas) > 0 {
						ui.Column().Style(
							s.Width(s.Fill),
							s.Padding(6, 6),
							s.Radius(8),
							s.Gap(8),
							s.Cursor(s.CursorPointer),
							s.Hover(s.Background(colHover)),
						).Label(locales.QuickAI()).OnClick(func() {
							jump(PageAI)
						}).Children(func() {
							for i := 0; i < len(h.Quotas) && i < 2; i++ {
								renderInlineQuotaRow(h.Quotas[i], cur.AsOfMS)
							}
						})
						return
					}
					if len(h.AI) == 0 {
						return
					}
					summary := formatFlyoutAISummary(h.AI)
					if summary == "" {
						return
					}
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
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(2, 0, 0, 0), s.Gap(4)).Children(func() {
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
	ui.Column().Style(s.Width(s.Fill), s.MinHeight(124)).Children(func() {
		ui.Dynamic(func() {
			cur := snap.Get()
			m := metrics[sortBy.Get()]
			if cur == nil || len(cur.LiveApps) == 0 {
				ui.Text(locales.WaitingForApps()).Style(stMuted, s.Padding(6))
				return
			}
			apps := m.top(cur.LiveApps, 5)
			if len(apps) == 0 {
				ui.Text(locales.NoUsage(m.label)).Style(stMuted, s.Padding(6))
				return
			}
			ui.Column().Style(
				s.Width(s.Fill), s.Gap(9), s.Padding(4, 6), s.Radius(8),
				s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover)),
			).Label(locales.QuickUsage()).OnClick(func() { onSystem() }).Children(func() {
				for _, a := range apps {
					v := m.value(a)
					ui.Box().Style(s.Width(s.Fill), s.Columns(s.Tracks(s.Fr(1), s.Fixed(70), s.Fixed(82))), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(a.Name).Style(stBody, s.SingleLine(true)).Tooltip(a.Name)
						slimBar(v*100/m.value(apps[0]), colAccent, 4)
						ui.Text(m.format(v)).Style(stNum, s.TextAlign(s.End))
					})
				}
			})
		})
	})
}

func formatFlyoutAISummary(items []domain.AITotal) string {
	var totalTok, costMicros int64
	hasCost := false
	estimated := false
	for _, a := range items {
		var inTok, cacheTok, outTok int64
		if a.InputTokens != nil {
			inTok = *a.InputTokens
		}
		if a.CachedTokens != nil {
			cacheTok = *a.CachedTokens
		}
		if a.OutputTokens != nil {
			outTok = *a.OutputTokens
		}
		totalTok += inTok + outTok
		if a.CostUSDMicros != nil {
			costMicros += *a.CostUSDMicros
			hasCost = true
			if a.Estimated {
				estimated = true
			}
		} else if est, _, ok := domain.EstimateAICost(a.Model, inTok, cacheTok, outTok, 0, 0); ok && (inTok > 0 || outTok > 0) {
			costMicros += est
			hasCost = true
			estimated = true
		}
	}
	if totalTok == 0 && !hasCost {
		return ""
	}
	if hasCost {
		prefix := ""
		if estimated {
			prefix = "~"
		}
		return fmt.Sprintf("%s · %s%s", fmtCount(totalTok), prefix, fmtUSD(&costMicros))
	}
	return fmtCount(totalTok) + " Token"
}
