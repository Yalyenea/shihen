package ui

import (
	"cmp"
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	settingsDevices     = "devices"
	settingsGeneral     = "general"
	settingsMonitor     = "monitor"
	settingsMenu        = "menu"
	settingsTools       = "tools"
	settingsAccounts    = "accounts"
	settingsStorage     = "storage"
	settingsScreenshots = "screenshots"
)

func (st *appState) openSettings(tab string) {
	st.settingsTab.Set(tab)
	st.page.Set(PageSettings)
}

func (st *appState) openHealthSettings(issue *domain.Status) {
	if strings.HasPrefix(issue.Source, "ai:") && st.host.SetAI != nil {
		st.openSettings(settingsTools)
	} else if issue.Source == "storage" {
		st.openSettings(settingsStorage)
	} else {
		st.openSettings(settingsMonitor)
	}
}

// Use the window's content width, including the narrower space available
// with sidebar navigation. The tab strip and form share the same insets.
func settingsWidth(st *appState) func() float32 {
	size := ui.Current().Size()
	return func() float32 {
		w := size.Get().Width
		if st.sidebarOpen.Get() {
			w -= sidebarWidth(w)
		}
		return w
	}
}

func viewSettings(st *appState) {
	trayLabel := locales.MenuBar()
	if runtime.GOOS != "darwin" {
		trayLabel = locales.SystemTray()
	}
	tabs := []choice[string]{{settingsGeneral, locales.General()}, {settingsMonitor, locales.SettingsMonitors()}, {settingsMenu, trayLabel}}
	if st.host.Devices != nil {
		tabs = append(tabs, choice[string]{settingsDevices, locales.Devices()})
	}
	if st.host.SetAI != nil {
		tabs = append(tabs, choice[string]{settingsTools, locales.SettingsTools()})
	}
	if st.host.Accounts != nil {
		tabs = append(tabs, choice[string]{settingsAccounts, locales.AcctTitle()})
	}
	tabs = append(tabs, choice[string]{settingsStorage, locales.SettingsStorage()})
	if st.host.Screenshot != nil {
		tabs = append(tabs, choice[string]{settingsScreenshots, locales.SettingsScreenshots()})
	}
	width := settingsWidth(st)
	tight := func() bool { return width() < 660 }
	const maxWidth = 880
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center)).Children(func() {
		ui.Box().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(16, 36, 12, 36), s.When(tight, s.Padding(12, 16, 8, 16))).Children(func() {
			navigationTabs(tight).Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.When(func() bool { return width() < 530 }, s.Gap(9))).Children(func() {
				for _, tab := range tabs {
					navigationTab(tab.label, tight, func() bool { return st.settingsTab.Get() == tab.value }, func() { st.settingsTab.Set(tab.value) })
				}
			})
		})
		ui.DynamicOn(st.settingsTab.Get, func(tab string) {
			scroll := ui.ScrollView().Scrollbars(false).Style(s.Width(s.Fill), s.MinHeight(0), s.Grow(1))
			st.scroll = scroll
			scroll.Children(func() {
				body := ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(12, 36, 32, 36), s.When(tight, s.Padding(8, 16, 24, 16)))
				if st.shoot != nil {
					st.shoot.page = shotPage{scroll: scroll, body: body}
				}
				body.Children(func() {
					ui.Column().Style(s.Width(s.Fill), s.MaxWidth(maxWidth), s.Gap(24), s.When(tight, s.Gap(16))).Children(func() {
						settingsContent(st, tab)
					})
				})
			})
		})
	})
}

func settingsContent(st *appState, tab string) {
	switch tab {
	case settingsDevices:
		deviceSettings(st)
	case settingsGeneral:
		generalSettings(st)
	case settingsMonitor:
		settingsColumns(st, func() {
			monitorSettings(st)
			collectionSettings(st)
		}, func() {
			if st.host.SetHistory != nil {
				historySettings(st)
			}
		})
	case settingsMenu:
		menuBarSettings(st)
	case settingsTools:
		aiCollectionSettings(st)
	case settingsAccounts:
		accountSettings(st)
	case settingsStorage:
		dataSettings(st)
	case settingsScreenshots:
		screenshotSettings(st)
	}
}

func settingsGrid(st *appState) s.Attr {
	width := settingsWidth(st)
	return s.Of(s.Width(s.Fill), s.Align(s.Start), s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(32), s.GapY(22), s.When(func() bool { return width() < 908 }, s.Columns(s.Repeat(1, s.Fr(1)))))
}

func settingsColumns(st *appState, left, right func()) {
	ui.Box().Style(settingsGrid(st)).Children(func() {
		for _, column := range []func(){left, right} {
			ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(24)).Children(column)
		}
	})
}

func dataSettings(st *appState) {
	st.refreshDBStats()
	confirmClear := ui.NewSignal(false)
	category := ui.NewSignal("all")
	confirmCategory := ui.NewSignal(false)
	choices := []choice[string]{{"all", locales.AllData()}, {"apps", locales.Apps()}, {"keys", locales.Keyboard()}, {"system", locales.System()}, {"ai", locales.AiUsage()}}
	ui.AlertDialog(confirmCategory, locales.ClearData(), func() string {
		if category.Get() == "ai" {
			return locales.AcctClear()
		}
		for _, o := range choices {
			if o.value == category.Get() {
				return locales.ClearCategory(o.label)
			}
		}
		return ""
	}, ui.AlertButton{Label: locales.Cancel()}, ui.AlertButton{Label: locales.ClearSelected(), Destructive: true, OnClick: func() { st.clearData(category.Peek()) }})

	ui.AlertDialog(
		confirmClear,
		locales.ConfirmClear(),
		locales.ConfirmMessage(),
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{
			Label:       locales.ClearAll(),
			Destructive: true,
			OnClick: func() {
				st.clearData("all")
			},
		},
	)

	storageSettings(st, category, choices, func() {
		if st.storageBusy.Load() {
			return
		}
		if category.Peek() == "all" {
			confirmClear.Set(true)
		} else {
			confirmCategory.Set(true)
		}
	})
}

func (st *appState) settingsGroup(title string, body func()) { st.settingsGroupHint(title, "", body) }

func (st *appState) settingsGroupHint(title, hint string, body func()) {
	st.section().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(7)).Children(func() {
		heading := ui.Text(title).Style(stSecTitle, s.MinHeight(23))
		if hint != "" {
			heading.Tooltip(hint)
		}
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(2)).Children(body)
	})
}

func settingRow(title string, control func()) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(title).Style(stBody, s.FontWeight(s.Medium), s.Grow(1), s.MinWidth(0))
		control()
	})
}

type choice[T comparable] struct {
	value T
	label string
}

func settingOptions[T comparable](title string, current func() T, selectValue func(T), labelFor func(string) string, options ...choice[T]) {
	settingRow(title, func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Wrap(true)).Children(func() {
			for _, o := range options {
				ui.Text(o.label).Style(stRangeTab, s.Padding(6, 10), s.Radius(7), s.NoWrap(true),
					s.When(func() bool { return current() == o.value }, stRangeTabActive),
				).Label(labelFor(o.label)).OnClick(func() { selectValue(o.value) })
			}
		})
	})
}

func menuBarPreview(st *appState) {
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(42), s.Gap(10), s.Align(s.Center)).Children(func() {
		ui.Text(locales.Preview()).Style(stBody, s.FontWeight(s.Medium))
		ui.Spacer()
		ui.Dynamic(func() {
			cfg := st.trayCfg.Get().Visible(st.disabled())
			snap := cfg.TrayFrame(st.snap.Get(), st.temperatureSource(), st.disabled())
			if cfg.Style == TrayStyleStacked && snap != nil && cfg.HasMetrics() {
				for _, col := range BuildTrayColumns(snap, cfg) {
					ui.Column().Style(s.Gap(1), s.Align(s.End)).Children(func() {
						line := func(r TrayRow) {
							ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
								if r.Label != "" {
									ui.Text(r.Label).Style(stMuted, s.FontSize(10))
								}
								ui.Text(r.Value).Style(stNum, s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(r.ink()))
							})
						}
						line(col.Top)
						if col.Bot.Value != "" {
							line(col.Bot)
						}
					})
				}
			} else if cfg.Style == TrayStyleIconOnly || !cfg.HasMetrics() {
				ui.Text("◉").Style(stNum, s.FontSize(18)).Tooltip(locales.IconOnly())
			} else {
				ui.RichText(func() {
					if snap == nil {
						ui.Text("—")
						return
					}
					for i, col := range BuildTrayColumns(snap, cfg) {
						r := col.Top
						if i > 0 {
							ui.Text("  ")
						}
						if r.Label != "" {
							ui.Text(r.Label + " ")
						}
						ui.Text(r.Value).Style(s.TextColor(r.ink()))
					}
				}).Style(stBody, s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
			}
		})
	})
}

func menuBarSettings(st *appState) {
	st.settingsGroup(locales.SettingsDisplay(), func() {
		if runtime.GOOS == "darwin" {
			menuBarPreview(st)
		} else {
			desktopTrayPreview(st)
		}
		settingOptions(locales.DisplayStyle(), func() string { return st.trayCfg.Get().Style }, func(style string) {
			st.updateTray(func(c *TrayConfig) { c.Style = style })
		}, locales.StyleLabel,
			choice[string]{TrayStyleStacked, locales.Stacked()},
			choice[string]{TrayStyleCompact, locales.Compact()},
			choice[string]{TrayStyleIconOnly, locales.IconOnly()})
		ui.Show(func() bool {
			return st.trayCfg.Get().Style != TrayStyleIconOnly && (domain.AppMetrics|domain.AIMonitor)&^st.disabled() != 0
		}, func() {
			trayMetricChoices(st)
			ui.Show(func() bool { return st.trayCfg.Get().Visible(st.disabled()).hasMetricLabels() }, func() {
				settingRow(locales.ShowMetricNames(), func() {
					show := ui.NewSignal(!st.trayCfg.Peek().HideLabels)
					ui.Switch(show, "").Label(locales.ShowMetricNames()).OnChange(func() {
						st.updateTray(func(c *TrayConfig) { c.HideLabels = !show.Peek() })
					})
				})
			})
		})
		trayOrderSettings(st)
	})
	st.settingsGroup(locales.QuickView(), func() {
		if st.host.SetQuickViewShortcut != nil {
			current, registered := st.host.QuickViewShortcut()
			shortcut := ui.NewSignal(current)
			conflict := ui.NewSignal(!registered)
			settingRow(locales.SettingsShortcut(), func() {
				ui.ShortcutRecorder(shortcut).Label(locales.QuickViewShortcut()).Style(s.Width(170)).OnChange(func() {
					next := shortcut.Peek()
					if err := st.host.SetQuickViewShortcut(next); err != nil {
						shortcut.Set(current)
						conflict.Set(true)
						return
					}
					current = next
					conflict.Set(false)
				})
			})
			ui.Show(conflict, func() { ui.Text(locales.ShortcutUnavailable()).Style(stMuted, s.TextColor(colRose)) })
		}
		quickViewChoices(st)
		settingRow(locales.QuickTemperatures(), func() {
			show := ui.NewSignal(st.trayCfg.Peek().QuickTemperatures)
			ui.Switch(show, "").Label(locales.QuickTemperatures()).OnChange(func() {
				st.updateTray(func(c *TrayConfig) { c.QuickTemperatures = show.Peek() })
			})
		})
		settingRow(locales.TrayShowDevices(), func() {
			show := ui.NewSignal(!st.trayCfg.Peek().HideDevices)
			ui.Switch(show, "").Label(locales.TrayShowDevices()).OnChange(func() {
				st.updateTray(func(c *TrayConfig) { c.HideDevices = !show.Peek() })
			})
		})
		quickDeviceChoices(st)
		trayPreferences(st)
	})
}

func generalSettings(st *appState) {
	st.settingsGroup(locales.SettingsInterface(), func() {
		chosen := ""
		if st.host.ChosenLocale != nil {
			chosen = st.host.ChosenLocale()
		}
		language := ui.NewSignal(chosen)
		settingOptions(locales.Language(), language.Get, func(tag string) {
			language.Set(tag)
			if st.host.SetLocale != nil {
				st.host.SetLocale(tag)
			}
		}, locales.LanguageLabel, choice[string]{"", locales.SystemLanguage()}, choice[string]{"zh-Hans", "简体中文"}, choice[string]{"en", "English"})
		settingOptions(locales.Appearance(), st.theme.Get, st.setTheme, locales.AppearanceLabel,
			choice[string]{ThemeModeSystem, locales.FollowSystem()}, choice[string]{ThemeModeLight, locales.Light()}, choice[string]{ThemeModeDark, locales.Dark()})
		settingOptions(locales.Navigation(), st.sidebarOpen.Get, st.setSidebarOpen, locales.NavigationLabel,
			choice[bool]{false, locales.TopBar()}, choice[bool]{true, locales.Sidebar()})
		settingRow(locales.ShowTemperatures(), func() {
			show := ui.NewSignal(st.trayCfg.Peek().ShowTemperatures)
			ui.Switch(show, "").Label(locales.ShowTemperatures()).OnChange(func() {
				st.updateTray(func(c *TrayConfig) { c.ShowTemperatures = show.Peek() })
			})
		})
		settingRow(locales.SeparateRanges(), func() {
			separate := ui.NewSignal(st.pageRanges != nil)
			ui.Switch(separate, "").Label(locales.SeparateRanges()).OnChange(func() {
				on := separate.Peek()
				st.setSeparateRanges(on)
				if st.host.SetSeparateRanges != nil {
					st.host.SetSeparateRanges(on)
				}
			})
		})
	})
	st.settingsGroup(locales.SettingsStartup(), func() {
		if st.host.AutostartSupported {
			settingRow(locales.LaunchAtLogin(), func() {
				ui.Switch(st.autostart, "").Label(locales.LaunchAtLogin()).OnChange(func() { st.setAutostart(st.autostart.Peek()) })
			})
			ui.Show(func() bool { return st.loginError.Get() != "" }, func() { ui.Text(st.loginError.Get).Style(stMuted, s.Width(s.Fill), s.TextColor(colRose)) })
		}
		settingRow(locales.StartHidden(), func() {
			ui.Switch(st.startHidden, "").Label(locales.StartHidden()).OnChange(func() { st.setStartHidden(st.startHidden.Peek()) })
		})
		settingOptions(locales.IdleAfter(), st.idleMinutes.Get, st.setIdleMinutes, locales.IdleLabel,
			choice[int]{3, locales.ThreeMinutes()}, choice[int]{5, locales.FiveMinutes()}, choice[int]{10, locales.TenMinutes()}, choice[int]{15, locales.FifteenMinutes()})
	})
	if updates := st.host.Updates; updates != nil {
		st.settingsGroup(locales.SettingsUpdates(), func() {
			toggle := func(label string, on *ui.Signal[bool], save func(bool)) {
				settingRow(label, func() {
					ui.Switch(on, "").Label(locales.SettingsUpdates() + " · " + label).OnChange(func() { save(on.Peek()) })
				})
			}
			settingRow("Shihen "+updates.Version, func() {
				ui.Button(locales.CheckForUpdates()).Style(stActionBtn).OnClick(updates.Check)
			})
			toggle(locales.AutomaticChecks(), updates.AutomaticChecks, updates.SetAutomaticChecks)
			ui.Show(updates.AutomaticChecks, func() {
				toggle(locales.AutomaticDownloads(), updates.AutomaticDownloads, updates.SetAutomaticDownloads)
			})
		})
	}
}

func collectionSettings(st *appState) {
	st.settingsGroup(locales.Permissions(), func() {
		ui.Dynamic(func() {
			snap := st.historyFrame.Get()
			if snap == nil || len(snap.Status) == 0 {
				ui.Text(locales.WaitingCollectors()).Style(stMuted)
				return
			}
			items := slices.Clone(snap.Status)
			slices.SortFunc(items, func(a, b domain.Status) int {
				return cmp.Or(cmp.Compare(statusSortRank(a.State), statusSortRank(b.State)), cmp.Compare(friendlyCollectorName(a), friendlyCollectorName(b)))
			})
			off := st.disabled()
			for _, cs := range items {
				if !collectorVisible(cs.Source, off) {
					continue
				}
				if st.host.SetAI == nil || !strings.HasPrefix(cs.Source, "ai:") {
					renderCollectorStatusRow(st, cs, snap.AsOfMS)
				}
			}
		})
	})
}

func (st *appState) updateAI(next domain.AISettings) {
	st.aiSettings = next
	st.host.SetAI(next)
}

func aiMonitorSwitch(st *appState) {
	ui.Switch(st.aiEnabled, "").Label(locales.MonitorItem(locales.AiUsage())).OnChange(func() {
		next := st.aiSettings
		next.Disabled = !st.aiEnabled.Peek()
		st.updateAI(next)
	})
}

func aiCollectionSettings(st *appState) {
	query := ui.NewSignal("")
	st.section().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.MinHeight(34), s.Gap(12)).Children(func() {
			ui.Text(locales.AiUsage()).Style(stSecTitle)
			aiMonitorSwitch(st)
			ui.Spacer()
			if len(st.host.AIAgents) > 8 {
				ui.Show(st.aiEnabled, func() { compactSearchField(query, locales.AcctToolSearch(), locales.AcctToolSearch()) })
			}
		})
	})
	ui.Show(st.aiEnabled, func() {
		current := ui.NewSignal(int(st.aiSettings.UsageRefresh() / time.Second))
		quickChoices(locales.UsageRefresh(), func() {
			for _, n := range []int{0, 5, 15, 30, 60} {
				label := locales.UsageDefault()
				if n > 0 {
					label = locales.IntervalSeconds(strconv.Itoa(n))
				}
				ui.Text(label).Style(stRangeTab, s.Padding(5, 6), s.NoWrap(true), s.When(func() bool { return current.Get() == n }, stRangeTabActive)).
					Role(ui.RoleButton).Focusable().Label(locales.UsageRefresh() + " · " + label).OnClick(func() {
					current.Set(n)
					next := st.aiSettings
					next.UsageRefreshSeconds = n
					st.updateAI(next)
				})
			}
		})
		ui.Dynamic(func() {
			filter := strings.ToLower(strings.TrimSpace(query.Get()))
			count := 0
			ui.Box().Style(settingsGrid(st), s.GapY(1), s.GapX(40)).Children(func() {
				for _, agent := range st.host.AIAgents {
					name := friendlyAgent(agent, "")
					if agent == "agy" {
						name = "Antigravity CLI (agy)"
					}
					if !strings.Contains(strings.ToLower(name), filter) && !strings.Contains(agent, filter) {
						continue
					}
					count++
					on := ui.NewSignal(st.aiSettings.Selected(agent))
					settingRow(name, func() {
						ui.Dynamic(func() {
							if !on.Get() {
								return
							}
							if snap := st.historyFrame.Get(); snap != nil {
								var selected *domain.Status
								for i := range snap.Status {
									cs := &snap.Status[i]
									if cs.Source == "ai:"+agent && (selected == nil || statusSortRank(cs.State) < statusSortRank(selected.State)) {
										selected = cs
									}
								}
								if selected != nil {
									_, col, text := collectorStatus(*selected, snap.AsOfMS)
									label := text
									if selected.State == domain.Active {
										label = locales.Running()
										col = colTeal
									}
									ui.Text(label).Style(stMuted, s.TextColor(col), s.MaxWidth(160), s.SingleLine(true)).Tooltip(text)
								}
							}
						})
						ui.Switch(on, "").Label(locales.CollectAgent(name)).OnChange(func() { st.updateAI(st.aiSettings.WithAgent(agent, on.Peek())) })
					})
				}
			})
			if count == 0 {
				ui.Text(locales.SettingsNoTools()).Style(stMuted)
			}
		})
	})
}

type monitorOption struct {
	key   domain.ResourceMask
	label string
}

func resourceOptions() []monitorOption {
	return []monitorOption{
		{domain.CPU, "CPU"}, {domain.GPU, "GPU"}, {domain.Memory, locales.Memory()}, {domain.Disk, locales.Disk()},
		{domain.Network, locales.Network()}, {domain.Power, locales.Power()}, {domain.Thermal, locales.ThermalState()},
	}
}

func (st *appState) updateRecording(change func(*domain.HistorySettings)) {
	next := st.recording.Peek()
	change(&next)
	st.recording.Set(next)
	st.host.SetHistory(next)
}

func monitorSettings(st *appState) {
	toggle := func(label string, enabled *ui.Signal[bool], change func(bool)) {
		settingRow(label, func() {
			ui.Switch(enabled, "").Label(locales.MonitorItem(label)).OnChange(func() { change(enabled.Peek()) })
		})
	}
	resource := func(option monitorOption) {
		enabled := ui.NewSignal(st.recording.Peek().MonitorOff&option.key == 0)
		toggle(option.label, enabled, func(on bool) {
			st.updateRecording(func(cfg *domain.HistorySettings) {
				if on {
					cfg.MonitorOff &^= option.key
				} else {
					cfg.MonitorOff |= option.key
				}
			})
		})
	}
	st.settingsGroupHint(locales.MonitorItems(), locales.MonitorHelp(), func() {
		if st.host.SetHistory != nil {
			var choices []choice[int]
			for _, n := range []int{1, 2, 3, 5, 10} {
				choices = append(choices, choice[int]{n, locales.IntervalSeconds(strconv.Itoa(n))})
			}
			settingOptions(locales.SystemRefresh(), func() int { return st.recording.Get().Refresh.Seconds() }, func(n int) {
				st.updateRecording(func(cfg *domain.HistorySettings) { cfg.Refresh = domain.RefreshSeconds(n) })
			}, locales.RefreshChoice, choices...)
		}

		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(24)).Children(func() {
			if st.host.SetHistory != nil {
				resource(monitorOption{domain.ActivityMonitor, locales.Apps()})
			}
			toggle(locales.KeyStats(), st.keyboard, st.toggleKeyboard)
			if st.host.SetAI != nil {
				settingRow(locales.AiUsage(), func() { aiMonitorSwitch(st) })
			}
			if st.host.SetHistory != nil {
				for _, option := range resourceOptions() {
					resource(option)
				}
			}
		})
	})
}

func historySettings(st *appState) {
	toggle := func(label string, off func(*domain.HistorySettings) *bool) {
		current := st.recording.Peek()
		enabled := ui.NewSignal(!*off(&current))
		settingRow(label, func() {
			ui.Switch(enabled, "").Label(label).OnChange(func() {
				st.updateRecording(func(s *domain.HistorySettings) { *off(s) = !enabled.Peek() })
			})
		})
	}
	options := resourceOptions()
	metrics := func(title string, mask func(*domain.HistorySettings) *domain.ResourceMask, kinds domain.ResourceMask) {
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(5), s.Padding(0, 0, 6, 0)).Children(func() {
			for _, option := range options {
				key, name := option.key, option.label
				if key&kinds == 0 {
					continue
				}
				ui.Show(func() bool { return st.recording.Get().MonitorOff&key == 0 }, func() {
					selected := func() bool { current := st.recording.Get(); return *mask(&current)&key == 0 }
					ui.Text(name).Style(stRangeTab, s.Padding(5, 8), s.When(selected, stRangeTabActive)).Label(locales.HistoryMetric(title, name)).OnClick(func() {
						st.updateRecording(func(cfg *domain.HistorySettings) { *mask(cfg) ^= key })
					})
				})
			}
		})
	}
	st.settingsGroupHint(locales.RecordHistory(), locales.HistoryHelp(), func() {

		ui.Show(func() bool { return st.disabled()&domain.ActivityMonitor == 0 }, func() {
			toggle(locales.RecordActivity(), func(s *domain.HistorySettings) *bool { return &s.ActivityOff })
		})
		ui.Show(st.keyboard, func() {
			toggle(locales.Heatmap(), func(s *domain.HistorySettings) *bool { return &s.KeyCodesOff })
			toggle(locales.RecordShortcuts(), func(s *domain.HistorySettings) *bool { return &s.ShortcutsOff })
		})
		ui.Show(func() bool { return domain.SystemMetrics&^st.disabled() != 0 }, func() {
			ui.Box().Style(s.Height(8))
			toggle(locales.RecordSystem(), func(s *domain.HistorySettings) *bool { return &s.SystemOff })
			ui.Show(func() bool { return !st.recording.Get().SystemOff }, func() {
				metrics(locales.RecordSystem(), func(s *domain.HistorySettings) *domain.ResourceMask { return &s.SystemOmit }, domain.SystemMetrics)
			})
		})
		ui.Show(func() bool {
			off := st.disabled()
			return off&domain.ActivityMonitor == 0 && appResourceKinds()&^off != 0
		}, func() {
			ui.Box().Style(s.Height(8))
			toggle(locales.RecordApps(), func(s *domain.HistorySettings) *bool { return &s.AppsOff })
			ui.Show(func() bool { return !st.recording.Get().AppsOff }, func() {
				metrics(locales.RecordApps(), func(s *domain.HistorySettings) *domain.ResourceMask { return &s.AppsOmit }, appResourceKinds())
				settingOptions(locales.AppPeriod(), func() int { return st.recording.Get().AppPeriod() }, func(n int) {
					st.updateRecording(func(s *domain.HistorySettings) { s.AppMinutes = n })
				}, locales.PeriodLabel, choice[int]{1, locales.OneMinute()}, choice[int]{15, locales.FifteenMinutes()}, choice[int]{60, locales.OneHour()})
			})
		})
	})
}

func retentionOptions(st *appState) {
	confirm := ui.NewSignal(false)
	message := ui.NewSignal("")
	var pending int
	var cutoff int64
	var request int
	ui.OnCleanup(func() {
		request++
		if st.settingsNotice.Peek() == locales.CheckingRetention() {
			st.settingsNotice.Set("")
		}
	})
	ui.AlertDialog(confirm, locales.ShortenRetention(), message.Get,
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.DeleteOlder(), Destructive: true, OnClick: func() {
			if domain.RetentionCutoff(time.Now(), pending) != cutoff {
				st.settingsNotice.Set(locales.RetentionDateChanged())
				return
			}
			st.setRetentionDays(pending)
		}})
	choose := func(days int) {
		request++
		current := st.retentionDays.Peek()
		st.settingsNotice.Set("")
		if days == current {
			return
		}
		if days == 0 || (current > 0 && days > current) {
			st.setRetentionDays(days)
			return
		}
		if st.dash == nil {
			return
		}
		id := request
		before := domain.RetentionCutoff(time.Now(), days)
		st.settingsNotice.Set(locales.CheckingRetention())
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			count, err := st.dash.CountBefore(ctx, before)
			st.post(func() {
				if request != id {
					return
				}
				if err != nil {
					st.settingsNotice.Set(locales.RetentionCheckFailed())
					return
				}
				st.settingsNotice.Set("")
				if domain.RetentionCutoff(time.Now(), days) != before {
					st.settingsNotice.Set(locales.RetentionDateChanged())
					return
				}
				if count == 0 {
					st.setRetentionDays(days)
					return
				}
				pending, cutoff = days, before
				message.Set(fmt.Sprintf(locales.RetentionWarning(), days, time.UnixMilli(before).Format(time.DateOnly), count))
				confirm.Set(true)
			})
		}()
	}
	settingOptions(locales.Retention(), st.retentionDays.Get, choose, locales.RetentionLabel,
		choice[int]{30, locales.DaysThirty()}, choice[int]{90, locales.DaysNinety()}, choice[int]{365, locales.YearOne()}, choice[int]{0, locales.Forever()})
}

func statusDetail(cs domain.Status) string {
	switch cs.Detail {
	case "agent_space":
		return locales.AgentSpaceFailed()
	case "commit_failed":
		return locales.WriteRetry()
	case "growth_failed":
		return locales.GrowthFailed()
	case "ai_rollup_failed":
		return locales.AiRollupFailed()
	case "rollup_failed":
		return locales.RollupFailed()
	case "backup_failed":
		return locales.BackupScheduledFailed()
	case "backup_prune_failed":
		return locales.BackupPruneFailed()
	case "prune_failed":
		return locales.RetentionFailed()
	case "quota_refresh":
		return locales.QuotaFailed()
	case "read_failed":
		return locales.HistoryReadFailed()
	}
	return cs.Detail
}

func collectorStatus(cs domain.Status, nowMS int64) (s.Color, s.Color, string) {
	dotCol := colSubtle
	stateCol := colMuted
	stateText := ""

	switch cs.State {
	case domain.Active:
		dotCol = colTeal
		stateCol = colMuted
		if cs.LastOKMS > 0 && nowMS > 0 {
			stateText = locales.RunningSince(fmtRelativeAgo(cs.LastOKMS, nowMS))
		} else {
			stateText = locales.Running()
		}
	case domain.NeedsPermission:
		dotCol = colAmber
		stateCol = colAmber
		if cs.Permission != "" {
			stateText = locales.StatusPermission(permissionName(cs.Permission))
		} else {
			stateText = locales.NeedsAccess()
		}
	case domain.Error:
		dotCol = colRose
		stateCol = colRose
		if cs.Detail != "" {
			stateText = locales.StatusError(statusDetail(cs))
		} else {
			stateText = locales.ErrorState()
		}
	default:
		dotCol = colSubtle
		stateCol = colSubtle
		if cs.Detail == "no_sessions" {
			stateText = locales.NoRecords()
		} else {
			stateText = locales.Disabled()
		}
	}

	return dotCol, stateCol, stateText
}

func renderCollectorStatusRow(st *appState, cs domain.Status, nowMS int64) {
	dotCol, stateCol, stateText := collectorStatus(cs, nowMS)
	permKind := permissionKindForStatus(cs)
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(5, 0),
		s.Gap(10),
		s.Align(s.Center),
	).Children(func() {
		ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.Background(dotCol), s.NoShrink(true))
		ui.Text(friendlyCollectorName(cs)).Style(stBody, s.FontWeight(s.Medium), s.Grow(1), s.SingleLine(true))
		label := stateText
		if cs.State == domain.Active {
			label = locales.Running()
		}
		ui.Text(label).Style(stMuted, s.TextColor(stateCol), s.MaxWidth(210), s.SingleLine(true)).Tooltip(stateText)
		if cs.State == domain.NeedsPermission && permKind != "" {
			kind := permKind
			ui.Text(locales.OpenSettings()).Style(stInlineLink, s.TextColor(colAccent)).Label(locales.Authorize(kind)).OnClick(func() {
				st.openPermission(kind)
			})
		}
	})
}

func statusSortRank(st domain.State) int {
	switch st {
	case domain.NeedsPermission:
		return 0
	case domain.Error:
		return 1
	case domain.Active:
		return 2
	default:
		return 3
	}
}

func friendlyCollectorName(cs domain.Status) string {
	switch {
	case cs.Source == "app_usage":
		return locales.AppActivity()
	case cs.Source == "key_stats":
		return locales.KeyStats()
	case cs.Source == "sys_metrics":
		return locales.SystemMonitor()
	case cs.Source == "storage":
		return locales.LocalStorage()
	case strings.HasPrefix(cs.Source, "ai:"):
		return "AI · " + friendlyAgent(strings.TrimPrefix(cs.Source, "ai:"), cs.Source)
	default:
		if cs.Capability != "" {
			return cs.Source + " · " + cs.Capability
		}
		return cs.Source
	}
}

func fmtRelativeAgo(atMS, nowMS int64) string {
	if atMS <= 0 {
		return ""
	}
	diff := max(nowMS-atMS, 0) / 1000
	switch {
	case diff < 15:
		return locales.Now()
	case diff < 60:
		return fmt.Sprintf(locales.SecondsAgo(), diff)
	case diff < 3600:
		return fmt.Sprintf(locales.MinutesAgo(), diff/60)
	case diff < 86400:
		return fmt.Sprintf(locales.HoursAgo(), diff/3600)
	default:
		return fmt.Sprintf(locales.DaysAgo(), diff/86400)
	}
}

func fmtDBDateSpan(oldestMS, newestMS int64) string {
	if oldestMS <= 0 || newestMS <= 0 {
		return ""
	}
	a := time.UnixMilli(oldestMS).Local().Format("2006/01/02")
	b := time.UnixMilli(newestMS).Local().Format("2006/01/02")
	if a == b {
		return a
	}
	return a + " – " + b
}
