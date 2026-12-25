package ui

import (
	"runtime"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopTrayPreview(st *appState) {
	ui.Dynamic(func() {
		cfg := st.trayCfg.Get().Visible(st.disabled())
		title, tip := DesktopTrayText("Shihen", st.snap.Get(), cfg)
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
	fields := map[domain.ResourceMask]func(*TrayConfig) *bool{
		domain.CPU:       func(c *TrayConfig) *bool { return &c.ShowCPU },
		domain.Memory:    func(c *TrayConfig) *bool { return &c.ShowMem },
		domain.GPU:       func(c *TrayConfig) *bool { return &c.ShowGPU },
		domain.Network:   func(c *TrayConfig) *bool { return &c.ShowNet },
		domain.Disk:      func(c *TrayConfig) *bool { return &c.ShowDisk },
		domain.AIMonitor: func(c *TrayConfig) *bool { return &c.ShowAI },
	}
	settingRow(locales.Metrics(), func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Dynamic(func() {
				cfg, off := st.trayCfg.Get(), st.disabled()
				for _, kind := range cfg.order() {
					if off&kind != 0 {
						continue
					}
					label, field := labels[kind], fields[kind]
					ui.Text(label).Style(stRangeTab, s.Padding(5, 8), s.When(*field(&cfg), stRangeTabActive)).Label(locales.MetricLabel(label)).OnClick(func() {
						st.updateTray(func(c *TrayConfig) { v := field(c); *v = !*v })
					})
				}
			})
		})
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
		ui.Text(locales.TrayOrderHelp()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
		ui.Dynamic(func() {
			order, off := st.trayCfg.Get().order(), st.disabled()
			for i, kind := range order {
				name := labels[kind]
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
		if len(metrics) == 0 {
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
