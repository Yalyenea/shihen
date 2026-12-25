package ui

import (
	"strconv"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const sysTabLoad = "load"
const loadMetrics = domain.CPU | domain.GPU | domain.Memory

func sysViewLoad(st *appState, off domain.ResourceMask) {
	expanded := ui.NewSignal(false)
	st.section().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Icon(icoSystem).Style(s.Width(21), s.Height(21), s.TextColor(colAccent))
			ui.Text(locales.AnomalyEvents()).Style(stSecTitle, s.FontSize(19))
		})
		ui.Text(locales.AnomalyRules()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4))
		ui.Show(func() bool {
			cfg := st.recording.Get()
			return cfg.SystemOff || loadMetrics&^(off|cfg.SystemOmit) == 0
		}, func() { ui.Text(locales.AnomalyPaused()).Style(stMuted, s.TextColor(colAmber)) })
		ui.Dynamic(func() {
			snap := st.systemHistory.Get()
			if snap == nil || snap.History == nil {
				return
			}
			events := snap.History.Anomalies
			visible := make([]domain.LoadEvent, 0, min(defaultTableLimit, len(events)))
			total := 0
			for _, e := range events {
				if e.Metric()&off != 0 {
					continue
				}
				total++
				if total <= defaultTableLimit || expanded.Get() {
					visible = append(visible, e)
				}
			}
			if total == 0 {
				ui.Column().Style(s.Width(s.Fill), s.Padding(42, 16), s.Align(s.Center), s.Gap(14)).Children(func() {
					ui.Icon(icoSystem).Style(s.Width(38), s.Height(38), s.TextColor(colSubtle))
					ui.Text(locales.AnomalyEmpty()).Style(stMuted, s.FontSize(14))
				})
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				ui.Text(locales.Records(strconv.Itoa(total))).Style(stNum, s.TextColor(colAccent))
				ui.Text(locales.AnomalyNote()).Style(stMuted, s.Grow(1), s.MinWidth(0), s.LineHeight(1.4))
			})
			cols := s.Of(s.Width(s.Fill), s.Columns(s.Tracks(s.Fixed(118), s.Fixed(112), s.Fixed(84), s.Fr(1))), s.Gap(10), s.Align(s.Center), s.Padding(8, 0),
				s.When(narrowWindow(), s.Columns(s.Tracks(s.Fixed(88), s.Fixed(94), s.Fixed(64), s.Fr(1))), s.Gap(6)))
			ui.Box().Style(cols).Children(func() {
				for _, title := range []string{locales.AnomalyPeakTime(), locales.AnomalyMetric() + " · " + locales.Peak(), locales.AnomalyDuration(), locales.AnomalyTopApp()} {
					ui.Text(title).Style(stMicroLabel)
				}
			})
			for _, e := range visible {
				loadRow(e, cols, off)
			}
			expandToggle(total, defaultTableLimit, expanded.Get(), expanded, locales.ShowAll())
		})
	})
}

func loadRow(e domain.LoadEvent, cols s.Attr, off domain.ResourceMask) {
	metric, peak, app := "CPU", fmtPct(&e.Peak), fmtPct(&e.AppValue)
	color := colAmber
	switch e.Kind {
	case domain.LoadGPU:
		metric = "GPU"
	case domain.LoadPressure:
		metric, peak = locales.Pressure(), locales.AnomalyWarning()
		if e.Peak >= 2 {
			peak, color = locales.AnomalyCritical(), colRose
		}
	case domain.LoadStall:
		metric = locales.AnomalyStall()
	}
	if e.Metric() == domain.Memory {
		app = fmtBytes(int64(e.AppValue))
	}
	stamp := func(at int64) string { return time.UnixMilli(at).Format("2006/01/02 15:04:05") }
	ui.Box().Style(cols, s.Radius(8), s.Hover(s.Background(colHover))).Children(func() {
		at := time.UnixMilli(e.PeakMS)
		ui.Column().Style(s.Gap(3)).Tooltip(stamp(e.PeakMS)).Children(func() {
			ui.Text(at.Format("15:04:05")).Style(stNum)
			ui.Text(at.Format("2006/01/02")).Style(stSubtle)
		})
		ui.Column().Style(s.Gap(3)).Children(func() {
			ui.Text(metric).Style(stBody)
			ui.Text(peak).Style(stNum, s.AlignSelf(s.Start), s.TextColor(color))
		})
		ui.Text(fmtDurationMS(e.EndMS - e.StartMS)).Style(stNumMuted).Tooltip(stamp(e.StartMS) + " – " + stamp(e.EndMS))
		if e.AppName == "" || off&domain.ActivityMonitor != 0 {
			ui.Text("—").Style(stMuted)
			return
		}
		tip := e.AppName + " · " + app
		if e.Kind == domain.LoadCPU {
			tip += " · " + locales.PerCore()
		}
		ui.Column().Style(s.MinWidth(0), s.Gap(3)).Tooltip(tip).Children(func() {
			ui.Text(e.AppName).Style(stBody, s.SingleLine(true))
			ui.Text(app).Style(stNumMuted)
		})
	})
}
