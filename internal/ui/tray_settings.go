package ui

import (
	"runtime"
	"slices"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopTrayPreview(st *appState) {
	ui.Dynamic(func() {
		cfg := st.trayCfg.Get().Visible(st.disabled())
		title, tip := DesktopTrayText("Shihen", cfg.TrayFrame(st.snap.Get(), st.temperatureSource(), st.disabled()), cfg)
		line := func(label, text string) {
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Padding(6, 0)).Children(func() {
				ui.Text(label).Style(stBody, s.FontWeight(s.Medium))
				ui.Text(text).Style(stNum, s.MinWidth(0), s.Grow(1), s.TextAlign(s.End))
			})
		}
		if runtime.GOOS == "linux" && title != "" {
			line(locales.TrayPanel(), title)
		}
		line(locales.TrayTooltip(), tip)
	})
	help := locales.TrayWindowsHelp()
	if runtime.GOOS == "linux" {
		help = locales.TrayLinuxHelp()
	}
	ui.Text(help).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
}

func trayLabels() map[domain.ResourceMask]string {
	labels := map[domain.ResourceMask]string{domain.AIMonitor: locales.AiQuota()}
	for _, option := range resourceOptions() {
		labels[option.key] = option.label
	}
	return labels
}

func trayMetricChoices(st *appState) {
	labels := trayLabels()
	quickChoices(locales.Metrics(), func() {
		ui.Dynamic(func() {
			cfg := st.trayCfg.Get()
			off := st.disabled()
			toggle := func(label string, selected bool, change func(*TrayConfig)) {
				ui.Text(label).Style(stRangeTab, s.Padding(5, 8), s.NoWrap(true), s.When(selected, stRangeTabActive)).Role(ui.RoleButton).Focusable().Label(locales.MetricLabel(label)).OnClick(func() { st.updateTray(change) })
			}
			for _, kind := range cfg.order() {
				if off&kind != 0 {
					continue
				}
				toggle(labels[kind], *cfg.metricFlag(kind), func(c *TrayConfig) { v := c.metricFlag(kind); *v = !*v })
				if kind == domain.AIMonitor {
					toggle(locales.AiUsage(), cfg.ShowTokens, func(c *TrayConfig) { c.ShowTokens = !c.ShowTokens })
				}
			}
			if off&agentMemoryMonitors == 0 {
				toggle(locales.QuickAgentMemory(), cfg.TrayAgentMemory, func(c *TrayConfig) { c.TrayAgentMemory = !c.TrayAgentMemory })
			}
			if off&domain.Thermal == 0 {
				toggle(locales.DriveTemp(), cfg.TrayTemperatures, func(c *TrayConfig) { c.TrayTemperatures = !c.TrayTemperatures })
			}
		})
	})
	ui.Show(func() bool { return st.trayCfg.Get().Visible(st.disabled()).ShowTokens }, func() {
		settingOptions(locales.TotalTokens(), func() domain.Range { return st.trayCfg.Get().TokenRange }, func(span domain.Range) {
			st.updateTray(func(c *TrayConfig) { c.TokenRange = span })
		}, func(label string) string { return locales.TotalTokens() + " · " + label },
			choice[domain.Range]{domain.Last24Hours, "24h"}, choice[domain.Range]{domain.Today, locales.DayOne()},
			choice[domain.Range]{domain.Days7, "1w"}, choice[domain.Range]{domain.Days30, "1m"})
	})
}

func trayOrderSettings(st *appState) {
	labels := trayLabels()
	open := ui.NewSignal(false)
	settingRow(locales.TrayOrder(), func() {
		ui.Show(open, func() {
			ui.Text(locales.TrayResetOrder()).Style(stInlineLink).OnClick(func() {
				st.updateTray(func(c *TrayConfig) { c.Order = trayOrder{} })
			})
		})
		ui.Row().Style(stInlineLink, s.Align(s.Center), s.Gap(5)).Label(locales.TraySort()).OnClick(func() {
			open.Set(!open.Peek())
		}).Children(func() {
			ui.Show(open, func() {
				ui.Text(locales.Collapse())
				ui.Icon(icoChevronUp).Style(stChevron)
			}, func() {
				ui.Text(locales.TraySort())
				ui.Icon(icoChevronDown).Style(stChevron)
			})
		})
	})
	ui.Show(open, func() {
		ui.Dynamic(func() {
			order, off := st.trayCfg.Get().order(), st.disabled()
			for i, kind := range order {
				name := labels[kind]
				if kind == domain.AIMonitor && st.trayCfg.Get().ShowTokens {
					name = locales.AiUsage()
					if st.trayCfg.Get().ShowAI {
						name = labels[kind] + " / " + name
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.MinHeight(30)).Children(func() {
					ui.Text(strconv.Itoa(i+1)).Style(stSubtle, s.Width(14))
					ui.Text(name).Style(stBody)
					if off&kind != 0 {
						ui.Text(locales.Disabled()).Style(stSubtle)
					}
					ui.Spacer()
					move := func(target int, label string, icon *ui.SVG) {
						ui.Box().Style(stIconBtn, s.Width(28), s.Height(26)).Label(label).Tooltip(label).Disabled(target < 0 || target >= len(order)).OnClick(func() {
							st.updateTray(func(c *TrayConfig) {
								c.Order = order
								c.Order[i], c.Order[target] = order[target], order[i]
							})
						}).Children(func() { ui.Icon(icon).Style(stChevron) })
					}
					move(i-1, locales.TrayEarlier(name), icoChevronUp)
					move(i+1, locales.TrayLater(name), icoChevronDown)
				})
			}
		})
	})
}

func trayPreferences(st *appState) {
	labels := trayLabels()
	ui.Dynamic(func() {
		cfg := st.trayCfg.Get()
		metrics := cfg.trayMetrics(st.disabled())
		if cfg.HideRanking || len(metrics) == 0 {
			return
		}
		options := make([]choice[domain.ResourceMask], 0, len(metrics))
		for _, m := range metrics {
			options = append(options, choice[domain.ResourceMask]{m.kind, m.label})
		}
		selected := metrics[cfg.rankIndex(metrics)]
		settingOptions(locales.TrayRank(), func() domain.ResourceMask { return selected.kind }, func(kind domain.ResourceMask) {
			st.updateTray(func(c *TrayConfig) { c.RankBy = kind })
		}, locales.TrayRankLabel, options...)
		if cfg.RankBy != selected.kind {
			ui.Text(locales.TrayRankPaused(labels[cfg.RankBy], selected.label)).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
		}
		settingOptions(locales.TrayRows(), func() int { return cfg.Rows }, func(n int) {
			st.updateTray(func(c *TrayConfig) { c.Rows = n })
		}, locales.TrayRowsLabel, choice[int]{3, "3"}, choice[int]{5, "5"}, choice[int]{8, "8"})
	})
}

func quickChoices(title string, body func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Align(s.Center), s.Gap(10)).Children(func() {
		ui.Text(title).Style(stBody, s.FontWeight(s.Medium), s.NoShrink(true))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Justify(s.End), s.Gap(4), s.Wrap(true)).Children(body)
	})
}

func quickChoice(st *appState, group, name string, selected bool, edit func(*TrayConfig)) {
	ui.Text(name).Style(stRangeTab, s.Padding(5, 8), s.SingleLine(true), s.MaxWidth(165), s.When(selected, stRangeTabActive)).
		Role(ui.RoleButton).Focusable().Label(group + " · " + name).OnClick(func() { st.updateTray(edit) })
}

func quickViewChoices(st *appState) {
	labels := trayLabels()
	labels[domain.Power] = locales.Battery()
	labels[domain.ActivityMonitor] = locales.ActiveTime()
	ui.Dynamic(func() {
		cfg, off := st.trayCfg.Get(), st.disabled()
		toggle := func(title string, kind domain.ResourceMask) {
			if off&kind == 0 {
				quickChoice(st, title, labels[kind], cfg.QuickHidden&kind == 0, func(c *TrayConfig) { c.QuickHidden ^= kind })
			}
		}
		if (domain.AppMetrics|domain.Power)&^off != 0 {
			quickChoices(locales.QuickLocalMetrics(), func() {
				for _, kind := range cfg.order() {
					if kind != domain.AIMonitor {
						toggle(locales.QuickLocalMetrics(), kind)
					}
				}
				toggle(locales.QuickLocalMetrics(), domain.Power)
			})
		}
		if (domain.ActivityMonitor|domain.AIMonitor)&^off != 0 {
			quickChoices(locales.QuickExtras(), func() {
				if len(cfg.trayMetrics(off)) > 0 {
					quickChoice(st, locales.QuickExtras(), locales.TopApps(), !cfg.HideRanking, func(c *TrayConfig) { c.HideRanking = !c.HideRanking })
				}
				toggle(locales.QuickExtras(), domain.ActivityMonitor)
				toggle(locales.QuickExtras(), domain.AIMonitor)
				if off&agentMemoryMonitors == 0 {
					quickChoice(st, locales.QuickExtras(), locales.QuickAgentMemory(), cfg.QuickAgentMemory, func(c *TrayConfig) { c.QuickAgentMemory = !c.QuickAgentMemory })
				}
			})
		}
	})
}

func quickDeviceChoices(st *appState) {
	if st.deviceList == nil {
		return
	}
	ui.Dynamic(func() {
		cfg := st.trayCfg.Get()
		if cfg.HideDevices || !hasActiveDevices(st.deviceList.Get()) {
			return
		}
		quickChoices(locales.QuickDeviceMetrics(), func() {
			for _, metric := range cfg.flyoutMetrics(0) {
				quickChoice(st, locales.QuickDeviceMetrics(), metric.label, cfg.DeviceHidden&metric.kind == 0, func(c *TrayConfig) {
					c.DeviceHidden ^= metric.kind
				})
			}
		})
		quickChoices(locales.QuickDeviceRows(), func() {
			choice := func(d remote.Device) {
				name := deviceName(remote.Row{Device: d})
				quickChoice(st, locales.QuickDeviceRows(), name, !slices.Contains(cfg.HiddenRows, d.ID), func(c *TrayConfig) {
					ids := slices.Clone(c.HiddenRows)
					if i := slices.Index(ids, d.ID); i >= 0 {
						c.HiddenRows = slices.Delete(ids, i, i+1)
					} else {
						c.HiddenRows = append(ids, d.ID)
					}
				})
			}
			for _, d := range st.deviceList.Peek() {
				if !d.Paused {
					choice(d)
				}
			}
			choice(remote.Device{ID: remote.TotalID})
		})
	})
}
