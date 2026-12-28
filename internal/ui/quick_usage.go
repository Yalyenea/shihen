package ui

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func flyoutUsage(snap *ui.Signal[*domain.Snapshot], shoot *screenshots, initial domain.Range, jump func(Destination), update func(func(*TrayConfig))) {
	span := ui.NewSignal(initial)
	usage := ui.NewMemo(func() *domain.TokenUsage {
		f := snap.Get()
		if f == nil || f.QuickUsage == nil || f.QuickUsage.Range != span.Get() {
			return nil
		}
		return f.QuickUsage
	})
	open := func() { jump(Destination{Page: PageAI}) }
	shoot.target(ui.Column()).Style(s.Width(s.Fill), s.Gap(2), s.MinHeight(flyoutRowHeight), s.Shrink(.1)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(2), s.NoShrink(true)).Children(func() {
			ui.Row().Style(stInlineLink, s.Padding(4, 6), s.Align(s.Center), s.Gap(3)).
				Role(ui.RoleButton).Focusable().Label(locales.QuickMetric(locales.AiUsage())).OnClick(open).Children(func() {
				ui.Text(locales.AiUsage()).Style(stNum)
				ui.Icon(icoChevronRight).Style(stChevron)
			})
			ui.Spacer()
			for _, item := range []choice[domain.Range]{{domain.Today, locales.DayOne()}, {domain.Last24Hours, "24h"}, {domain.Days7, "1w"}, {domain.Days30, "1m"}} {
				ui.Text(item.label).Style(stRangeTab, s.Padding(4, 5), s.FontSize(11), s.When(func() bool { return span.Get() == item.value }, stRangeTabActive)).
					Role(ui.RoleButton).Focusable().Label(locales.AiUsage() + " · " + item.label).Tooltip(formatRangeLabel(item.value, 0, 0)).OnClick(func() {
					if span.Peek() != item.value && update != nil {
						span.Set(item.value)
						update(func(c *TrayConfig) { c.TokenRange = item.value })
					}
				})
			}
			ui.Spacer()
			ui.Text(func() string {
				if u := usage.Get(); u != nil {
					return fmtCount(u.Total)
				}
				return "—"
			}).Style(stInlineLink, stNum, s.Padding(4, 6), s.MinWidth(62), s.TextAlign(s.End)).
				Role(ui.RoleButton).Focusable().Label(locales.TotalTokens()).Tooltip(func() string {
				if u := usage.Get(); u != nil {
					return fmt.Sprintf("%s  %d", locales.TotalTokens(), u.Total)
				}
				return ""
			}).OnClick(open)
		})
		ui.DynamicOn(usage.Get, func(u *domain.TokenUsage) {
			if u == nil || u.Total == 0 {
				return
			}
			ids := slices.SortedFunc(maps.Keys(u.ByAgent), func(a, b string) int {
				return cmp.Or(cmp.Compare(u.ByAgent[b], u.ByAgent[a]), cmp.Compare(a, b))
			})
			ui.Column().Style(s.Width(s.Fill), s.Height(float32(min(3, len(ids))*flyoutRowHeight)), s.MinHeight(flyoutRowHeight), s.Overflow(s.Scroll)).Children(func() {
				for _, id := range ids {
					name, n := friendlyAgent(id, ""), u.ByAgent[id]
					ui.Box().Style(stFlyoutRow, s.Columns(s.Tracks(s.Fr(1), s.Fixed(70), s.Fixed(82))), s.Gap(8), s.NoShrink(true)).Role(ui.RoleButton).Focusable().
						Label(locales.AiUsage() + " · " + name).Tooltip(fmt.Sprintf("%s · %s  %d", name, locales.TotalTokens(), n)).
						OnClick(func() { jump(Destination{Page: PageAI, UsageAgent: id}) }).Children(func() {
						ui.Text(name).Style(stBody, s.SingleLine(true))
						slimBar(100*float64(n)/float64(u.Total), colAccent, 4)
						ui.Text(fmtCount(n)).Style(stNum, s.TextAlign(s.End))
					})
				}
			})
		})
	})
}
