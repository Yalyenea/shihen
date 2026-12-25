package ui

import (
	"cmp"
	"fmt"
	"slices"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func viewOverview(st *appState, off domain.ResourceMask) {
	if (domain.SystemMetrics|domain.ActivityMonitor|domain.AIMonitor|domain.KeyboardMonitor)&^off == 0 {
		ui.Box().Style(s.Width(s.Fill), s.MinHeight(300), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(locales.NoMonitors()).Style(stActionBtn).OnClick(func() { st.openSettings(settingsMonitor) })
		})
		return
	}
	ui.Column().Style(pageLayout()).Children(func() {
		ui.Dynamic(func() {
			issue := firstHealthIssue(st.historyFrame.Get(), off)
			if issue == nil {
				return
			}

			dotCol := colAmber
			if issue.State == domain.Error {
				dotCol = colRose
			}
			msg := issueSummaryText(*issue)
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(5, 0),
				s.Align(s.Center),
				s.Gap(10),
				s.Cursor(s.CursorPointer),
				s.TextColor(colMuted), s.Hover(s.TextColor(colAccent)),
			).Label(locales.OverviewAlert()).OnClick(func() {
				st.openHealthSettings(issue)
			}).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(dotCol), s.NoShrink(true))
				ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(colInk), s.MinWidth(0), s.Grow(1))
				ui.Row().Style(s.FontSize(12), s.FontWeight(s.Medium), s.NoShrink(true), s.Align(s.Center), s.Gap(3)).Children(func() {
					ui.Text(locales.GoSettings())
					ui.Icon(icoChevronRight).Style(stChevron)
				})
			})
		})

		showAllAI := func() {
			st.showAccounts.Set(false)
			st.aiAgent.Set("all")
			st.page.Set(PageAI)
		}
		if (domain.ActivityMonitor|domain.KeyboardMonitor|domain.AIMonitor)&^off != 0 {
			overviewHistory(st, off, showAllAI)
			activityHeatmap(st, off)
		}
		if (domain.ActivityMonitor|domain.AIMonitor)&^off != 0 {
			ui.Box().Style(s.Width(s.Fill), s.Columns(s.RepeatAutoFit(s.Fr(1).Min(342))), s.GapX(36), s.GapY(24), s.When(narrowWindow(), s.GapY(16))).Children(func() {
				if off&domain.ActivityMonitor == 0 {
					st.section().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						sectionHeader(locales.Apps(), func() {
							viewAllLink(locales.ViewAllApps(), func() {
								st.page.Set(PageApps)
							})
						})
						overviewAppsList(st)
					})
				}

				if off&domain.AIMonitor == 0 {
					st.section().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
						ui.DynamicOn(func() bool {
							f := st.historyFrame.Get()
							return f != nil && f.History != nil && len(f.History.Quotas) == 0 && len(f.History.AI) > 0
						}, func(usage bool) {
							title := locales.AiQuota()
							if usage {
								title = locales.AiUsage()
							}
							sectionHeader(title, func() {
								viewAllLink(locales.ViewAllAI(), showAllAI)
							})
						})
						overviewAISummary(st)
					})
				}
			})
		}
		if off&domain.SystemMetrics != domain.SystemMetrics {
			overviewLiveSystemStrip(st, off)
		}
	})
}

func viewAllLink(label string, open func()) {
	ui.Row().Style(stInlineLink, s.Align(s.Center), s.Gap(3)).Label(label).OnClick(open).Children(func() {
		ui.Text(locales.ViewAll())
		ui.Icon(icoChevronRight).Style(stChevron)
	})
}

func overviewHistory(st *appState, off domain.ResourceMask, showAllAI func()) {
	st.section().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		st.pageToolbar(sectionHeader(locales.History(), func() { rangePicker(st.rangeState) }))
		ui.Box().Style(
			s.Width(s.Fill), s.Margin(0, -10, 0, -10),
			s.Columns(s.RepeatAutoFit(s.Fr(1).Min(150))), s.Gap(8),
		).Children(func() {
			metric := func(label string, value func(*domain.History) string, open func()) {
				st.kpi(label, func() string {
					snap := st.historyFrame.Get()
					if snap == nil || snap.History == nil {
						return "—"
					}
					return value(snap.History)
				}, open)
			}
			if off&domain.ActivityMonitor == 0 {
				metric(locales.ActiveTime(), func(h *domain.History) string {
					return fmtDurationMS(h.ActiveMS + h.UnfilteredMS)
				}, func() { st.page.Set(PageApps) })
			}
			if off&domain.KeyboardMonitor == 0 {
				metric(locales.KeyCount(), func(h *domain.History) string { return fmtCount(h.Keys.Total) }, func() { st.page.Set(PageKeys) })
			}
			if off&domain.AIMonitor == 0 {
				metric("AI · "+locales.TotalTokens(), func(h *domain.History) string {
					return summarizeAI(h, "all").volume()
				}, showAllAI)
			}
		})
	})
}

func overviewLiveSystemStrip(st *appState, off domain.ResourceMask) {
	st.section().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		sectionHeader(locales.LiveSystem(), func() {
			viewAllLink(locales.LiveSystem(), func() {
				st.openLiveSystem(SysTabOverview)
			})
		})
		ui.Row().Style(s.Width(s.Fill), s.Margin(0, -10, 0, -10), s.Wrap(true)).Children(func() {
			item := func(kind domain.ResourceMask, label, tab string, icon *ui.SVG, color s.Color, width float32, value func(*domain.SystemPoint) string) {
				if off&kind != 0 {
					return
				}
				hover := ui.NewSignal(false)
				ui.Column().Style(s.Basis(width), s.When(narrowWindow(), s.Basis(s.Percent(50))), s.Grow(1), s.Padding(8, 10), s.Gap(6),
					s.Cursor(s.CursorPointer)).OnHover(hover.Set).Label(locales.LiveSystem() + " · " + label).OnClick(func() { st.openLiveSystem(tab) }).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Icon(icon).Style(s.Width(15), s.Height(15), s.TextColor(color))
						ui.Text(label).Style(stMicroLabel, s.When(hover.Get, s.TextColor(color)))
					})
					ui.Text(func() string { return value(latestSystem(st.snap.Get())) }).Style(stNum, s.SingleLine(true), s.When(hover.Get, s.TextColor(color)))
				})
			}
			item(domain.CPU, "CPU", SysTabCompute, icoChip, cpuUsage.color, 86, func(pt *domain.SystemPoint) string { return fmtPct(ptCPU(pt)) })
			item(domain.GPU, "GPU", SysTabCompute, icoGPU, gpuUsage.color, 86, func(pt *domain.SystemPoint) string { return fmtPct(ptGPU(pt)) })
			item(domain.Memory, locales.Memory(), SysTabMem, icoRAM, ramUsage.color, 154, func(pt *domain.SystemPoint) string {
				pct := ptMemPct(pt)
				if pct == nil {
					return "—"
				}
				return fmt.Sprintf("%.0f%% · %s", *pct, fmtBytes(*pt.MemUsed))
			})
			item(domain.Disk, locales.Disk(), SysTabDisk, icoDrive, diskRead.color, 210, func(pt *domain.SystemPoint) string {
				if pt == nil {
					return "—"
				}
				return fmt.Sprintf("↓ %s · ↑ %s", fmtRateBPS(pt.ReadBPS), fmtRateBPS(pt.WriteBPS))
			})
			item(domain.Network, locales.Network(), SysTabNet, icoNetwork, netDown.color, 214, func(pt *domain.SystemPoint) string {
				if pt == nil {
					return "—"
				}
				return fmt.Sprintf("↓ %s · ↑ %s", fmtRateBPS(pt.RxBPS), fmtRateBPS(pt.TxBPS))
			})
			item(domain.Power, locales.Power(), SysTabCompute, icoPower, colAmber, 148, fmtPowerBrief)
		})
	})
}

func fmtPowerBrief(pt *domain.SystemPoint) string {
	if pt == nil {
		return "—"
	}
	if pt.BatteryPct != nil {
		base := fmt.Sprintf("%.0f%%", *pt.BatteryPct)
		if pt.Charging != nil && *pt.Charging {
			return base + locales.ChargingSuffix()
		}
		if pt.OnAC != nil && *pt.OnAC {
			return base + locales.PowerSuffix()
		}
		if pt.BatteryMin != nil && *pt.BatteryMin > 0 {
			return fmt.Sprintf("%s · %s", base, fmtMinutesShort(*pt.BatteryMin))
		}
		return base + locales.BatterySuffix()
	}
	if pt.OnAC != nil && *pt.OnAC {
		return locales.ExternalPower()
	}
	return "—"
}

func fmtMinutesShort(mins int) string {
	if mins < 60 {
		return fmt.Sprintf("%dm", mins)
	}
	h := mins / 60
	m := mins % 60
	if m == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%02dm", h, m)
}

func issueSummaryText(cs domain.Status) string {
	if cs.State == domain.NeedsPermission {
		if cs.Permission != "" {
			return fmt.Sprintf(locales.AccessNeeded(), permissionName(cs.Permission), friendlyCollectorName(cs))
		}
		return locales.SomePermissions()
	}
	if cs.Detail != "" {
		return fmt.Sprintf(locales.CollectorDetail(), friendlyCollectorName(cs), statusDetail(cs))
	}
	return fmt.Sprintf(locales.CollectorError(), friendlyCollectorName(cs))
}

func overviewAppsList(st *appState) {
	ui.Dynamic(func() {
		snap := st.historyFrame.Get()
		if snap == nil || snap.History == nil || len(snap.History.Apps) == 0 {
			ui.Text(locales.NoAppActivity()).Style(stMuted)
			return
		}
		apps := snap.History.Apps
		limit := min(len(apps), 6)
		maxMS := int64(1)
		for i := range limit {
			t := apps[i].ActiveMS + apps[i].UnfilteredMS
			if t > maxMS {
				maxMS = t
			}
		}
		curID := ""
		if snap.Current != nil {
			curID = snap.Current.AppID
		}

		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
			for i := range limit {
				a := apps[i]
				dur := a.ActiveMS + a.UnfilteredMS
				pct := float64(dur) * 100 / float64(maxMS)
				barCol := colAccent
				if curID != "" && a.AppID == curID {
					barCol = colTeal
				}
				ui.Box().Style(
					s.Width(s.Fill),
					s.Columns(s.Tracks(s.Fr(1), s.Fixed(104), s.Fixed(64))),
					s.Gap(14),
					s.Align(s.Center),
					s.Padding(4, 0),
				).Children(func() {
					ui.Text(a.Name).Style(stBody, s.FontWeight(s.Medium), s.SingleLine(true))
					slimBar(pct, barCol, 5)
					ui.Text(fmtDurationMS(dur)).Style(stNum, s.TextAlign(s.End))
				})
			}
		})
	})
}

func overviewAISummary(st *appState) {
	ui.Dynamic(func() {
		snap := st.historyFrame.Get()
		if snap == nil || snap.History == nil {
			ui.Text("—").Style(stMuted)
			return
		}
		h := snap.History
		if len(h.Quotas) == 0 && len(h.AI) == 0 {
			ui.Text(locales.NoAI()).Style(stMuted)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(16)).Children(func() {
			if len(h.Quotas) > 0 {
				st.shoot.compactQuotas(h.Quotas, h.Window.ToMS)
			}
			for _, a := range overviewTopAI(h.AI) {
				inTok, outTok := a.input, a.output
				ui.Box().Style(
					s.Width(s.Fill),
					s.Columns(s.Tracks(s.Fixed(64), s.Fr(1), s.Fixed(124))),
					s.Gap(10),
					s.Align(s.Center),
					s.Padding(3, 0),
				).Children(func() {
					ui.Text(a.tool).Style(stMuted, s.FontWeight(s.Medium))
					ui.Text(a.model).Style(stBody, s.SingleLine(true)).Tooltip(a.model)
					label := fmt.Sprintf("%s / %s", fmtCount(inTok), fmtCount(outTok))
					ui.Text(label).Style(stNumMuted, s.TextAlign(s.End))
				})
			}
		})
	})
}

type overviewModel struct {
	tool, model   string
	input, output int64
}

func overviewTopAI(rows []domain.AITotal) []overviewModel {
	var groups []overviewModel
	index := map[[2]string]int{}
	for _, r := range rows {
		tool := friendlyAgent(r.Agent, r.Source)
		key := [2]string{tool, r.Model}
		i, ok := index[key]
		if !ok {
			i = len(groups)
			index[key] = i
			groups = append(groups, overviewModel{tool: tool, model: r.Model})
		}
		groups[i].input += number(r.InputTokens)
		groups[i].output += number(r.OutputTokens)
	}
	slices.SortFunc(groups, func(a, b overviewModel) int {
		return cmp.Or(cmp.Compare(b.input+b.output, a.input+a.output), cmp.Compare(a.tool, b.tool), cmp.Compare(a.model, b.model))
	})
	return groups[:min(5, len(groups))]
}
