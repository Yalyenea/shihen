package ui

import (
	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var phoneCheck = systemGlyph("M4 12L9 17L20 6")

func (a *mobileDevices) settings() {
	language := ui.NewSignal(a.host.ChosenLocale())
	theme := ui.NewSignal(a.host.Theme())
	failed := ui.NewSignal(false)
	group := func(title string, selected *ui.Signal[string], choose func(string), items ...choice[string]) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(title).Style(phoneNote)
			for _, item := range items {
				on := func() bool { return selected.Get() == item.value }
				ui.Row().Role(ui.RoleButton).Label(title+" · "+item.label).Style(phoneAction, s.Width(s.Fill), s.MinHeight(50), s.TextColor(colInk),
					s.When(on, s.TextColor(colAccent), s.FontWeight(s.Semibold))).OnClick(func() {
					if !on() {
						choose(item.value)
					}
				}).Children(func() {
					ui.Text(item.label)
					ui.Spacer()
					ui.Show(on, func() { ui.Icon(phoneCheck).Style(s.Width(22), s.Height(22), s.TextColor(colAccent)) })
				})
			}
		})
	}
	toggle := func(label string, on *ui.Signal[bool], save func(bool) error) {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.MinHeight(48)).Children(func() {
			ui.Text(label).Style(s.TextColor(colInk), s.FontSize(16), s.Grow(1))
			ui.Switch(on, "").Label(label).OnChange(func() {
				next := on.Peek()
				err := save(next)
				failed.Set(err != nil)
				if err != nil {
					on.Set(!next)
				}
			})
		})
	}
	a.page(locales.Settings(), nil, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text(locales.DeviceOverview()).Style(phoneNote)
			toggle(locales.ShowTemperatures(), a.temperatures, a.host.SetTemperatures)
			if deviceRow(a.view.Peek(), remote.LocalID).OS != "android" {
				return
			}
			ui.Text(locales.DevicePhone()).Style(phoneNote, s.Margin(12, 0, 0, 0))
			for _, option := range []choice[domain.ResourceMask]{{domain.CPU, locales.CpuFrequency()}, {domain.Memory, locales.Memory()}, {domain.Disk, locales.DeviceStorage()}, {domain.Power, locales.DeviceBattery()}} {
				toggle(option.label, ui.NewSignal(a.overviewItems.Peek()&option.value != 0), func(show bool) error {
					items := a.overviewItems.Peek() &^ option.value
					if show {
						items |= option.value
					}
					if err := a.host.SetOverviewItems(items); err != nil {
						return err
					}
					a.overviewItems.Set(items)
					return nil
				})
			}
		})
		group(locales.Language(), language, func(tag string) { language.Set(tag); a.host.SetLocale(tag) },
			choice[string]{"", locales.SystemLanguage()}, choice[string]{"zh-Hans", "简体中文"}, choice[string]{"en", "English"})
		group(locales.Appearance(), theme, func(mode string) {
			err := a.host.SetTheme(mode)
			failed.Set(err != nil)
			if err == nil {
				theme.Set(mode)
			}
		}, choice[string]{ThemeModeSystem, locales.FollowSystem()}, choice[string]{ThemeModeLight, locales.Light()}, choice[string]{ThemeModeDark, locales.Dark()})
		ui.Show(failed, func() { ui.Text(locales.SettingsSaveFailed()).Style(phoneNote, s.TextColor(colRose)) })
	})
}
