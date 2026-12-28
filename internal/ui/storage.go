package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type storagePart struct {
	label string
	bytes int64
}

// Daily readings exclude transient files. Keep this order stable for deltas.
func storageParts(v domain.StorageSpace) []storagePart {
	return []storagePart{
		{locales.AiUsage(), v.AIUsage}, {locales.AiQuota(), v.Quotas},
		{locales.Keyboard(), v.Keys}, {locales.StorageApps(), v.Apps},
		{locales.StorageSystem(), v.System}, {locales.StorageAppSystem(), v.AppSystem},
		{locales.StorageAccounts(), v.Accounts}, {locales.StorageOther(), v.Other},
		{locales.StorageFree(), v.Free},
	}
}

var (
	icoStorageReset   = ui.MustParseSVG([]byte(`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M3 3v5h5M3.5 8A7 7 0 1 1 4 14"/></svg>`))
	icoStorageRefresh = ui.MustParseSVG([]byte(`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><path d="M17 4v5h-5M16.8 8.8A7 7 0 1 0 16 14"/></svg>`))
	icoStorageFolder  = ui.MustParseSVG([]byte(`<svg viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><path d="M2 6a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H4a2 2 0 0 1-2-2ZM2 8.5h16"/></svg>`))
)

func storageOverview(st *appState) {
	st.section().Style(s.Width(s.Fill), s.Padding(0, 10), s.Gap(14)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
				ui.Dynamic(func() {
					stats := st.dbStats.Get()
					if stats == nil {
						if st.statsFailed.Get() {
							ui.Text(locales.StorageFailed()).Style(stMuted)
						} else {
							ui.Text(locales.Loading()).Style(stMuted)
						}
						return
					}
					ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
						ui.Text(fmtBinarySize(stats.SizeBytes)).Style(stKPIVal).Label(locales.Database()).Tooltip(locales.DatabaseSize(fmtBinarySize(stats.SizeBytes-stats.JournalBytes), fmtBinarySize(stats.JournalBytes)))
						ui.Text(locales.Database()).Style(stMuted)
					})
					details := locales.Records(fmtCount(stats.AppRows + stats.KeyRows + stats.SystemRows + stats.AppSysRows + stats.AIRows))
					if span := fmtDBDateSpan(stats.OldestMS, stats.NewestMS); span != "" {
						details += "  ·  " + span
					}
					ui.Text(details).Style(stMuted, s.SingleLine(true))
				})
			})
			action := func(icon *ui.SVG, label string, run func()) {
				ui.Box().Style(stIconBtn).Label(label).Tooltip(label).OnClick(run).Children(func() {
					ui.Icon(icon).Style(s.Width(18), s.Height(18))
				})
			}
			if st.host.ShowDBInFolder != nil {
				action(icoStorageFolder, locales.Reveal(), st.showDBInFolder)
			}
			action(icoStorageRefresh, locales.StorageRefresh(), st.refreshDBStats)
		})
		ui.Dynamic(func() {
			stats := st.dbStats.Get()
			if stats == nil || stats.SizeBytes <= 0 {
				return
			}
			parts := append(storageParts(stats.Space), storagePart{locales.StorageJournal(), stats.JournalBytes})
			slices.SortStableFunc(parts, func(a, b storagePart) int { return cmp.Compare(b.bytes, a.bytes) })
			if parts[0].bytes <= 0 {
				return
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Label(locales.StorageBreakdown()).Children(func() {
				for _, p := range parts {
					if p.bytes <= 0 {
						break
					}
					ui.Row().Style(s.Width(s.Fill), s.Height(26), s.Align(s.Center), s.Gap(14)).Tooltip(fmt.Sprintf("%s  ·  %.1f%%", p.label, 100*float64(p.bytes)/float64(stats.SizeBytes))).Children(func() {
						ui.Text(p.label).Style(stBody, s.Width(128), s.SingleLine(true))
						ui.Box().Style(s.Grow(1), s.MinWidth(0), s.Height(6)).Children(func() {
							ui.Box().Style(s.Width(s.Percent(100*float32(p.bytes)/float32(parts[0].bytes))), s.MinWidth(2), s.Height(s.Fill), s.Radius(3), s.Background(colAccent.Alpha(.74)))
						})
						ui.Box().Style(s.Width(80), s.Align(s.End)).Children(func() { ui.Text(fmtBinarySize(p.bytes)).Style(stNum) })
					})
				}
			})
		})
		ui.Dynamic(func() {
			if snap := st.snap.Get(); snap != nil {
				for _, cs := range snap.Status {
					if cs.Source != "storage" || cs.State != domain.Error {
						continue
					}
					msg := statusDetail(cs)
					if cs.Capability == "write" {
						msg = writeWarning(snap)
					}
					ui.Text(msg).Style(stMuted, s.TextColor(colRose), s.Width(s.Fill))
				}
			}
		})
	})
}

type storageSection int

const (
	storageClosed storageSection = iota
	storageTrend
	storageRetention
	storageBackups
	storageExport
	storageCleanup
)

func storageSettings(st *appState, category *ui.Signal[string], choices []choice[string], confirm func()) {
	storageOverview(st)
	active := ui.NewSignal(storageClosed)
	section := func(id storageSection, title string, summary func() string, body func()) {
		open := func() bool { return active.Get() == id }
		hover := ui.NewSignal(false)
		container := st.section().Style(s.Width(s.Fill))
		container.Children(func() {
			ui.Row().Label(title).Style(s.Width(s.Fill), s.Height(46), s.Padding(0, 10), s.Gap(12), s.Align(s.Center), s.Cursor(s.CursorPointer)).OnHover(hover.Set).OnClick(func() {
				if st.storageBusy.Load() {
					return
				}
				st.settingsNotice.Set("")
				if active.Peek() == id {
					active.Set(storageClosed)
				} else {
					active.Set(id)
				}
			}).Children(func() {
				ui.Text(title).Style(stBody, s.FontWeight(s.Medium), s.Grow(1), s.When(open, s.FontWeight(s.Semibold)), s.When(hover.Get, s.TextColor(colAccent)))
				if summary != nil {
					ui.Text(summary).Style(stMuted, s.SingleLine(true))
				}
				ui.Show(open, func() { ui.Icon(icoChevronDown).Style(stChevron, s.TextColor(colMuted)) }, func() { ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colMuted)) })
			})
			ui.Show(open, func() {
				ui.Column().Style(s.Width(s.Fill), s.Padding(2, 10, 18, 10), s.Gap(7)).Children(func() {
					body()
					ui.Show(func() bool { return st.settingsNotice.Get() != "" }, func() {
						ui.Text(st.settingsNotice.Get).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
					})
				})
				container.ScrollIntoView(ui.ScrollIntoViewOptions{})
			})
		})
	}
	ui.Column().Style(s.Width(s.Fill)).Children(func() {
		ui.Show(func() bool { stats := st.dbStats.Get(); return stats != nil && len(stats.Growth) > 0 }, func() {
			section(storageTrend, locales.GrowthTitle(), func() string { return growthToday(st.dbStats.Get()) }, func() { storageGrowth(st) })
		})
		section(storageRetention, locales.SettingsRetention(), func() string {
			switch days := st.retentionDays.Get(); days {
			case 0:
				return locales.Forever()
			case 365:
				return locales.YearOne()
			default:
				return fmt.Sprintf(locales.Days(), days)
			}
		}, func() {
			retentionOptions(st)
			if st.host.SetHistory != nil {
				rollupSettings(st)
			}
		})
		if st.host.Backups != nil {
			section(storageBackups, locales.BackupTitle(), locales.BackupHelp, func() { backupSettings(st, choices) })
		}
		if st.host.ExportData != nil {
			section(storageExport, locales.SettingsExport(), nil, func() {
				storageActionRow(st, locales.ExportRange(), func() { rangePicker(st.exportRange) }, func() {
					for _, item := range []struct{ format, label string }{{"JSON", locales.ExportJSON()}, {"CSV", locales.ExportCSV()}} {
						ui.Box().Style(stActionBtn, s.Width(62), s.Height(32), s.Align(s.Center), s.Justify(s.Center), s.Padding(0)).Label(item.label).Tooltip(item.label).OnClick(func() { st.exportData(strings.ToLower(item.format)) }).Children(func() { ui.Text(item.format) })
					}
				})
			})
		}
		section(storageCleanup, locales.SettingsCleanup(), nil, func() {
			storageActionRow(st, locales.ClearScope(), func() { storageScope(st, locales.ClearScope(), choices, category) }, func() {
				ui.Text(locales.ClearData()).Style(stDangerBtn, s.Padding(8, 11), s.Background(colDangerBg)).OnClick(confirm)
			})
		})
	})
}

// Line up the label, choice and action across backup, restore, export and cleanup.
func storageActionRow(st *appState, title string, controls, actions func()) {
	compact := compactStorage(st)
	ui.Row().Style(s.Width(s.Fill), s.MinHeight(40), s.Align(s.Center), s.Gap(12), s.When(compact, s.Gap(8))).Children(func() {
		ui.Text(title).Style(stBody, s.FontWeight(s.Medium), s.Width(126), s.NoShrink(true), s.When(compact, s.Width(92)))
		ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Align(s.Center), s.Gap(6)).Children(controls)
		ui.Row().Style(s.NoShrink(true), s.Align(s.Center), s.Gap(8)).Children(actions)
	})
}

func storageActionButton(label string, click func()) ui.Element {
	return ui.Box().Style(stActionBtn, s.Width(132), s.Height(32), s.Align(s.Center), s.Justify(s.Center), s.Padding(0)).Label(label).OnClick(click).Children(func() {
		ui.Text(label).Style(s.NoWrap(true))
	})
}

func compactStorage(st *appState) func() bool {
	width := settingsWidth(st)
	return func() bool { return width() < 730 }
}

func storageScope(st *appState, title string, choices []choice[string], selected *ui.Signal[string]) {
	ui.Show(compactStorage(st), func() {
		values := make([]string, len(choices))
		labels := make(map[string]string, len(choices))
		for i, o := range choices {
			values[i] = o.value
			labels[o.value] = o.label
		}
		ui.SelectNamed(selected, values, func(v string) string { return labels[v] }).Label(title).Style(s.Width(136), s.Height(32), s.Radius(8), s.FontSize(12))
	}, func() {
		ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
			for _, o := range choices {
				ui.Text(o.label).Style(stRangeTab, s.Padding(6, 10), s.Radius(7), s.NoWrap(true), s.When(func() bool { return selected.Get() == o.value }, stRangeTabActive)).Label(title + " · " + o.label).OnClick(func() { selected.Set(o.value) })
			}
		})
	})
}

func rollupSettings(st *appState) {
	enabled := ui.NewSignal(st.recording.Peek().AutoRollup)
	confirm := ui.NewSignal(false)
	apply := func(on bool) {
		enabled.Set(on)
		st.updateRecording(func(s *domain.HistorySettings) { s.AutoRollup = on })
	}
	ui.AlertDialog(confirm, locales.RollupConfirm(), locales.RollupWarning(),
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.RollupEnable(), OnClick: func() { apply(true) }})
	settingRow(locales.AutoRollup(), func() {
		ui.Switch(enabled, "").Label(locales.AutoRollup()).OnChange(func() {
			if enabled.Peek() {
				enabled.Set(false)
				confirm.Set(true)
			} else {
				apply(false)
			}
		})
	})
	rule := func(period, detail string) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Text(period).Style(stMuted, s.NoShrink(true))
			ui.Spacer()
			ui.Text(detail).Style(stMuted, s.TextAlign(s.End))
		})
	}
	ui.Show(enabled, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(7), s.Padding(6, 0, 6, 0)).Children(func() {
			rule(locales.RollupFresh(), locales.RollupDetail())
			rule(locales.RollupEarlier(), locales.RollupAppBudget())
			rule(locales.RollupMedium(), locales.RollupMediumRates())
			rule(locales.RollupOld(), locales.RollupOldRates())
		})
	})
	rule(locales.QuotaHistoryLimit(), locales.QuotaHistoryRate())
	ui.Dynamic(func() {
		snap := st.snap.Get()
		if snap == nil {
			return
		}
		if snap.RollingUp {
			ui.Text(locales.RollupWorking()).Style(stMuted)
		}
	})
}
