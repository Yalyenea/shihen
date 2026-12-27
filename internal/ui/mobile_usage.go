package ui

import (
	"context"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *mobileDevices) usage() {
	c := ui.Current()
	ctx, cancel := context.WithCancel(context.Background())
	ui.OnCleanup(cancel)
	week := ui.NewSignal[*domain.AppUsageWeek](nil)
	date := ui.NewSignal("")
	failed := ui.NewSignal(false)
	busy := false
	load := func() {
		if busy || ctx.Err() != nil {
			return
		}
		busy = true
		failed.Set(false)
		go func() {
			result, err := a.host.Usage(ctx)
			c.Post(func() {
				if ctx.Err() != nil {
					return
				}
				busy = false
				if err != nil || result.Granted && len(result.Days) != 7 {
					week.Set(nil)
					failed.Set(true)
					return
				}
				week.Set(&result)
			})
		}()
	}
	open := func() {
		go func() {
			if err := a.host.UsageSettings(ctx); err != nil {
				c.Post(func() {
					if ctx.Err() == nil {
						failed.Set(true)
					}
				})
			}
		}()
	}
	ui.OnCleanup(a.host.OnResume(func() { c.Post(load) }))
	load()
	ui.Dynamic(func() {
		report := week.Get()
		switch {
		case failed.Get():
			ui.Text(locales.UsageError()).Style(phoneNote)
			phoneButton(locales.RemoteRetry(), icoRefresh, load)
		case report == nil:
			ui.Text(locales.Loading()).Style(phoneNote)
		case !report.Granted:
			ui.Text(locales.UsagePermission()).Style(phoneNote, s.Width(s.Fill))
			primaryPhoneButton(locales.UsageAllow(), nil, open)
			phoneButton(locales.RemoteRetry(), icoRefresh, load).Style(s.AlignSelf(s.Center))
		default:
			usageChart(report.Days, date, load)
		}
	})
}

func usageDuration(day domain.AppUsageDay) string {
	if day.Missing {
		return "—"
	}
	return fmtDurationMS(day.ActiveMS)
}

func usageChart(days []domain.AppUsageDay, date *ui.Signal[string], reload func()) {
	selected := ui.NewMemo(func() int {
		key := date.Get()
		for i, day := range days {
			if day.Date == key {
				return i
			}
		}
		return len(days) - 1
	})
	dayLabel := func(i int) string {
		if i == len(days)-1 {
			return locales.DayOne()
		}
		return days[i].Date
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1)).Children(func() {
				ui.Text(func() string {
					i := selected.Get()
					if days[i].Partial && !days[i].Missing {
						return dayLabel(i) + " · " + locales.UsagePartial()
					}
					return dayLabel(i) + " · " + locales.UsageTotal()
				}).Style(phoneNote)
				ui.Text(func() string { return usageDuration(days[selected.Get()]) }).Style(stKPIVal, s.FontSize(33))
			})
			ui.Box().Style(phoneAction).Role(ui.RoleButton).Label(locales.RemoteRetry()).OnClick(reload).Children(func() {
				ui.Icon(icoRefresh).Style(s.Width(21), s.Height(21))
			})
		})
		ui.Text(locales.RollupRecent()).Style(phoneNote, s.Margin(14, 0, 0, 0))
		var peak int64
		for _, day := range days {
			peak = max(peak, day.ActiveMS)
		}
		ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(len(days), s.Fr(1)))).Children(func() {
			for i, day := range days {
				active := func() bool { return i == selected.Get() }
				ui.Column().Style(s.MinWidth(0), s.Height(138), s.Justify(s.End), s.Align(s.Center), s.Gap(10), s.Pressed(s.Opacity(.7))).
					Role(ui.RoleButton).Label(day.Date + " · " + usageDuration(day)).OnClick(func() { date.Set(day.Date) }).Children(func() {
					if day.Missing {
						ui.Text("—").Style(stNumMuted, s.FontSize(12))
					} else if day.ActiveMS > 0 {
						h := max(3, 100*float32(day.ActiveMS)/float32(peak))
						ui.Box().Style(s.Width(s.Percent(55)), s.MaxWidth(38), s.Height(h), s.Radius(4), s.Background(colAccent.Alpha(.32)), s.When(active, s.Background(colAccent)))
					}
					ui.Text(day.Date).Style(stNumMuted, s.FontSize(12), s.SingleLine(true), s.When(active, s.TextColor(colAccent), s.FontWeight(s.Bold)))
				})
			}
		})
	})
	ui.DynamicOn(selected.Get, func(i int) {
		if days[i].Missing {
			ui.Text(locales.UsageMissing()).Style(phoneNote)
			return
		}
		apps := days[i].Apps
		if len(apps) == 0 {
			ui.Text(locales.NoAppActivity()).Style(phoneNote)
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(18)).Children(func() {
			ui.Text(locales.Ranking()).Style(stSecTitle, s.FontSize(18))
			for rank, app := range apps {
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(strconv.Itoa(rank+1)).Style(stNumMuted, s.FontSize(13), s.Width(24))
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(6)).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
							ui.Text(app.Name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontSize(16), s.TextColor(colInk))
							ui.Text(fmtDurationMS(app.ActiveMS)).Style(stNum, s.FontSize(15), s.NoShrink(true))
						})
						slimBar(float64(app.ActiveMS)*100/float64(apps[0].ActiveMS), colTeal, 3)
					})
				})
			}
		})
	})
}
