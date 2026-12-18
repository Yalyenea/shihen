package ui

import (
	"fmt"
	"math"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// viewOverview keeps core summary metrics, a compact live system strip, top apps, and AI quota/models.
func viewOverview(st *appState, off domain.ResourceMask) {
	if (domain.SystemMetrics|domain.ActivityMonitor|domain.AIMonitor|domain.KeyboardMonitor)&^off == 0 {
		ui.Text(locales.NoMonitors()).Style(stActionBtn).OnClick(func() { st.page.Set(PageSettings) })
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(30)).Children(func() {
		// 1-line quiet alert strip shown only when a collector needs permission or errored.
		ui.Dynamic(func() {
			issue := firstHealthIssue(st.historyFrame.Get())
			if issue == nil {
				return
			}
			bg := colWarnBg
			dotCol := colAmber
			textCol := colAmber
			msg := issueSummaryText(*issue)
			if issue.State == domain.Error {
				bg = colDangerBg
				dotCol = colRose
				textCol = colRose
			}
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(9, 12),
				s.Radius(10),
				s.Background(bg),
				s.Align(s.Center),
				s.Gap(10),
				s.Cursor(s.CursorPointer),
				s.Hover(s.Background(colHover)),
			).Label(locales.OverviewAlert()).OnClick(func() {
				st.page.Set(PageSettings)
			}).Children(func() {
				ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(dotCol), s.NoShrink(true))
				ui.Text(msg).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(textCol), s.SingleLine(true), s.Grow(1))
				ui.Text(locales.GoSettings()).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(colMuted), s.NoWrap(true))
			})
		})

		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End)).Children(func() {
				rangePicker(st)
			})
			metricRow(func() {
				if off&domain.ActivityMonitor == 0 {
					kpi(locales.ActiveTime(), func() string {
						snap := st.historyFrame.Get()
						if snap == nil || snap.History == nil {
							return "—"
						}
						return fmtDurationMS(snap.History.ActiveMS + snap.History.UnfilteredMS)
					}, func() { st.page.Set(PageApps) })
				}

				if off&domain.KeyboardMonitor == 0 {
					kpi(locales.KeyCount(), func() string {
						snap := st.historyFrame.Get()
						if snap == nil || snap.History == nil {
							return "—"
						}
						if snap.History.Keys.ObservedMS == 0 && snap.History.Keys.Total == 0 {
							if !snap.KeyboardEnabled {
								return locales.Off()
							}
							return "0"
						}
						return fmtCount(snap.History.Keys.Total)
					}, func() { st.page.Set(PageKeys) })
				}

				if off&domain.CPU == 0 {
					kpi("CPU", func() string {
						pt := latestSystem(st.snap.Get())
						if pt == nil {
							return "—"
						}
						return fmtPct(pt.CPUPct)
					}, func() { st.page.Set(PageSystem) })
				}

				if off&domain.AIMonitor == 0 {
					kpi(locales.AiUsage(), func() string {
						snap := st.historyFrame.Get()
						if snap == nil || snap.History == nil {
							return "—"
						}
						var tok int64
						for _, a := range snap.History.AI {
							if a.InputTokens != nil {
								tok += *a.InputTokens
							}
							if a.OutputTokens != nil {
								tok += *a.OutputTokens
							}
						}
						if tok == 0 {
							return "0"
						}
						return fmtCount(tok)
					}, func() { st.page.Set(PageAI) })
				}
			})
		})

		// Compact borderless live system strip (Mem / GPU / Net / Battery) clicking to System.
		if (domain.Memory|domain.GPU|domain.Network|domain.Power)&^off != 0 {
			overviewLiveSystemStrip(st, off)
		}

		if (domain.ActivityMonitor|domain.AIMonitor)&^off != 0 {
			ui.Box().Style(sectionGrid(48), s.When(off&(domain.ActivityMonitor|domain.AIMonitor) != 0, s.Columns(s.Repeat(1, s.Fr(1))))).Children(func() {
				if off&domain.ActivityMonitor == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
						sectionHeader(locales.Apps(), func() {
							ui.Text(locales.ViewAll()).Style(stInlineLink).Label(locales.ViewAllApps()).OnClick(func() {
								st.page.Set(PageApps)
							})
						})
						overviewAppsList(st)
					})
				}

				if off&domain.AIMonitor == 0 {
					ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
						sectionHeader(locales.AiQuota(), func() {
							ui.Text(locales.ViewAll()).Style(stInlineLink).Label(locales.ViewAllAI()).OnClick(func() {
								st.page.Set(PageAI)
							})
						})
						overviewAISummary(st)
					})
				}
			})
		}
	})
}

func overviewLiveSystemStrip(st *appState, off domain.ResourceMask) {
	ui.Box().Style(
		s.Width(s.Fill),
		s.Margin(0, -10, 0, -10),
		s.Padding(10, 10),
		s.Radius(10),
		metricGrid(),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(colHover)),
	).Label(locales.LiveSystem()).OnClick(func() {
		st.page.Set(PageSystem)
	}).Children(func() {
		if off&domain.Memory == 0 {
			liveStripItem(locales.Memory(), func() string {
				pt := latestSystem(st.snap.Get())
				if pt == nil || pt.MemUsed == nil || pt.MemTotal == nil || *pt.MemTotal <= 0 {
					return "—"
				}
				pct := float64(*pt.MemUsed) * 100 / float64(*pt.MemTotal)
				return fmt.Sprintf("%.0f%% · %s", pct, fmtBytes(*pt.MemUsed))
			})
		}
		if off&domain.GPU == 0 {
			liveStripItem("GPU", func() string {
				pt := latestSystem(st.snap.Get())
				if pt == nil {
					return "—"
				}
				return fmtPct(pt.GPUPct)
			})
		}
		if off&domain.Network == 0 {
			liveStripItem(locales.Network(), func() string {
				pt := latestSystem(st.snap.Get())
				if pt == nil {
					return "—"
				}
				return fmt.Sprintf("↓ %s · ↑ %s", fmtRateBPS(pt.RxBPS), fmtRateBPS(pt.TxBPS))
			})
		}
		if off&domain.Power == 0 {
			liveStripItem(locales.Power(), func() string {
				return fmtPowerBrief(latestSystem(st.snap.Get()))
			})
		}
	})
}

func liveStripItem(label string, value func() string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Text(label).Style(stSubtle)
		ui.Text(value).Style(stNum, s.SingleLine(true))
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
		return fmt.Sprintf(locales.CollectorDetail(), friendlyCollectorName(cs), cs.Detail)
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
			for i := 0; i < len(h.Quotas) && i < 2; i++ {
				renderInlineQuotaRow(h.Quotas[i], snap.AsOfMS)
			}
			for i := 0; i < len(h.AI) && i < 5; i++ {
				a := h.AI[i]
				var inTok, outTok int64
				if a.InputTokens != nil {
					inTok = *a.InputTokens
				}
				if a.OutputTokens != nil {
					outTok = *a.OutputTokens
				}
				ui.Box().Style(
					s.Width(s.Fill),
					s.Columns(s.Tracks(s.Fixed(64), s.Fr(1), s.Fixed(124))),
					s.Gap(10),
					s.Align(s.Center),
					s.Padding(3, 0),
				).Children(func() {
					ui.Text(friendlyAgent(a.Agent, a.Source)).Style(stMuted, s.FontWeight(s.Medium))
					ui.Text(a.Model).Style(stBody, s.SingleLine(true))
					ui.Text(fmt.Sprintf("%s / %s", fmtCount(inTok), fmtCount(outTok))).Style(stNumMuted, s.TextAlign(s.End))
				})
			}
		})
	})
}

func renderInlineQuotaRow(q domain.Quota, nowMS int64) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Baseline), s.Gap(10)).Children(func() {
			ui.Text(friendlyQuotaTitle(q)).Style(stBody, s.FontWeight(s.Medium))
			ui.Spacer()
			if q.BalanceMicros != nil && q.Currency != nil {
				ui.Text(fmtMoney(*q.BalanceMicros, *q.Currency)).Style(stNum)
			} else if q.Remaining != nil && q.Unit != nil && *q.Unit == "percent" {
				reset := ""
				if q.ResetMS != nil {
					reset = " · " + fmtResetUntil(*q.ResetMS, nowMS)
				}
				ui.Text(fmt.Sprintf(locales.Remaining(), *q.Remaining, reset)).Style(stNumMuted)
			} else if q.UsedPct != nil {
				ui.Text(fmt.Sprintf(locales.Used(), *q.UsedPct)).Style(stNumMuted)
			}
		})
		if q.Remaining != nil && q.Unit != nil && *q.Unit == "percent" {
			rem := math.Max(0, math.Min(100, *q.Remaining))
			barCol := colTeal
			if rem < 15 {
				barCol = colRose
			} else if rem < 35 {
				barCol = colAmber
			}
			slimBar(rem, barCol, 6)
		} else if q.UsedPct != nil {
			used := math.Max(0, math.Min(100, *q.UsedPct))
			barCol := colTeal
			if used > 90 {
				barCol = colRose
			} else if used > 70 {
				barCol = colAmber
			}
			slimBar(used, barCol, 6)
		}
	})
}
