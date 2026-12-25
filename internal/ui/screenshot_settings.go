package ui

import (
	"errors"
	"math/bits"

	"shihen/internal/locales"
	"shihen/internal/shot"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	signWithName = iota
	signIcon
	signNone
)

func screenshotSettings(st *appState) {
	host := st.host.Screenshot
	prefs := host.Preferences()
	initial := signWithName
	if prefs.Plain {
		initial = signNone
	} else if prefs.IconOnly {
		initial = signIcon
	}
	mode := ui.NewSignal(initial)
	save := ui.NewSignal(prefs.Save)
	keys := st.shoot.keys
	apply := func() {
		host.SetPreferences(ScreenshotPrefs{
			Plain:    mode.Peek() == signNone,
			IconOnly: mode.Peek() == signIcon,
			Save:     save.Peek(),
			Keys:     &[2]string{keys[0].Peek().Accelerator(), keys[1].Peek().Accelerator()},
		})
	}
	ui.Box().Style(settingsGrid(st)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(26)).Children(func() {
			st.settingsGroup(locales.SettingsOutput(), func() {
				settingOptions(locales.ShotFrame(), mode.Get, func(v int) { mode.Set(v); apply() }, func(v string) string { return v },
					choice[int]{signWithName, locales.ShotName()}, choice[int]{signIcon, locales.IconOnly()}, choice[int]{signNone, locales.ShotNone()})
				settingOptions(locales.ShotOutput(), save.Get, func(v bool) { save.Set(v); apply() }, func(v string) string { return v },
					choice[bool]{false, locales.ShotCopy()}, choice[bool]{true, locales.ShotSave()})
			})
			st.settingsGroup(locales.ShotKeys(), func() {
				for i, label := range []string{locales.ShotWindow(), locales.ShotArea()} {
					settingRow(label, func() {
						rec := ui.ShortcutRecorder(keys[i]).Label(label)
						rec.Validate(func(k ui.KeyShortcut) error {
							return st.validateShotShortcut(k, keys[1-i].Peek())
						})
						rec.Style(s.Width(170)).OnChange(apply)
					})
				}
				ui.Text(locales.ShotHelp()).Style(stMuted, s.Width(s.Fill))
			})
		})
		st.settingsGroup(locales.ShotExample(), func() { screenshotExample(mode) })
	})
}

func (st *appState) validateShotShortcut(k, other ui.KeyShortcut) error {
	if bits.OnesCount8(uint8(k.Mods)) > 1 {
		return errors.New(locales.ShotLimit())
	}
	navigation := k.Mods == ui.Cmd && (k.Key >= ui.Key1 && k.Key <= ui.Key6 || k.Key == ui.KeyComma || k.Key == ui.KeyB)
	if k == other || navigation {
		return errors.New(locales.ShortcutUnavailable())
	}
	if st.host.QuickViewShortcut != nil {
		if quick, _ := st.host.QuickViewShortcut(); k == quick {
			return errors.New(locales.ShortcutUnavailable())
		}
	}
	return nil
}

func screenshotExample(mode *ui.Signal[int]) {
	c := ui.Current()
	examples := ui.NewSignal([3]*ui.Bitmap{})
	// Render outside the window frame. The sample contains no personal activity.
	ui.DynamicOn(c.Theme, func(theme *ui.Theme) {
		ui.OnCleanup(c.After(0, func() {
			sample := ui.Render(func() {
				ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(14), s.Background(theme.Resolve(colCanvas))).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
						ui.Text("CPU").Style(s.TextColor(theme.Resolve(colMuted)), s.FontWeight(s.Semibold), s.FontSize(16))
						ui.Spacer()
						ui.Text("24.8%").Style(s.TextColor(theme.Resolve(colInk)), s.FontSize(24), s.FontWeight(s.Semibold))
					})
					ui.Box().Style(s.Width(s.Fill), s.Grow(1)).Draw(func(p *ui.Painter, r ui.Rect) {
						bars := []int{22, 25, 20, 16, 33, 31, 54, 46, 29, 34, 26, 18, 19, 25, 42, 72, 89, 61, 52, 33, 28, 35, 21, 18, 25, 31, 24, 25}
						step := r.W / float32(len(bars))
						for i, n := range bars {
							h := float32(n) * r.H / 100
							p.Fill(ui.Rect{X: r.X + float32(i)*step, Y: r.Y + r.H - h, W: step - 3, H: h}, theme.Resolve(colAccent), 3)
						}
					})
				})
			}, 320, 166, 2)
			var images [3]*ui.Bitmap
			for _, i := range []int{signWithName, signIcon} {
				img, err := shot.Sign(sample, sample.RGBAAt(0, 0), i == signIcon)
				if err != nil {
					c.Toast(err.Error())
					return
				}
				images[i] = ui.NewBitmap(img)
			}
			images[signNone] = ui.NewBitmap(sample)
			examples.Set(images)
		}))
	})
	ui.Dynamic(func() {
		pic := examples.Get()[mode.Get()]
		if pic != nil {
			ui.Image(pic).Fit(ui.Contain).Style(s.Width(s.Fill), s.Height(260))
		}
	})
}
