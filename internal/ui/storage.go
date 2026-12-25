package ui

import (
	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func storageBreakdown(st *appState) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Margin(7, 0, 2, 0)).Children(func() {
		ui.Text(locales.StorageBreakdown()).Style(stMuted, s.Grow(1))
		ui.Text(locales.StorageRefresh()).Style(stInlineLink).OnClick(st.refreshDBStats)
	})
	ui.Dynamic(func() {
		stats := st.dbStats.Get()
		if stats == nil {
			return
		}
		v := stats.Space
		type part struct {
			label string
			bytes int64
			color s.Color
		}
		parts := []part{
			{locales.AiUsage(), v.AIUsage, colAccent},
			{locales.AiQuota(), v.Quotas, colAccent.Alpha(.55)},
			{locales.Keyboard(), v.Keys, colTeal},
			{locales.StorageApps(), v.Apps, colAmber},
			{locales.StorageSystem(), v.System, colRose},
			{locales.StorageAppSystem(), v.AppSystem, colRose.Alpha(.55)},
			{locales.StorageAccounts(), v.Accounts, colCyan},
			{locales.StorageOther(), v.Other, colMuted},
		}
		if v.Free > 0 {
			parts = append(parts, part{locales.StorageFree(), v.Free, colBarIdle})
		}
		total := stats.SizeBytes - stats.JournalBytes
		if total <= 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Height(8), s.Radius(4), s.Overflow(s.Clip), s.Margin(3, 0, 6, 0)).Children(func() {
			for _, p := range parts {
				if p.bytes > 0 {
					ui.Box().Style(s.Width(s.Percent(100*float32(p.bytes)/float32(total))), s.Height(s.Fill), s.Background(p.color))
				}
			}
		})
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(2, s.Fr(1))), s.GapX(20), s.GapY(6)).Children(func() {
			for _, p := range parts {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Box().Style(s.Width(7), s.Height(7), s.Radius(4), s.Background(p.color))
					ui.Text(p.label).Style(stBody, s.FontSize(12), s.Grow(1))
					ui.Text(storageSize(p.bytes)).Style(stNumMuted)
				})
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
	for _, text := range []string{locales.RollupRecent(), locales.RollupMedium(), locales.RollupOld()} {
		ui.Text(text).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.35))
	}
	ui.Dynamic(func() {
		snap := st.snap.Get()
		if snap == nil {
			return
		}
		if snap.RollingUp {
			ui.Text(locales.RollupWorking()).Style(stMuted)
		}
		for _, status := range snap.Status {
			if status.Detail == "rollup_failed" {
				ui.Text(locales.RollupFailed()).Style(stMuted, s.TextColor(colRose))
			}
		}
	})
}
