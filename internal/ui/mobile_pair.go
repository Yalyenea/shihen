package ui

import (
	"strings"

	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *mobileDevices) editor(d remote.Device, startScanner bool) {
	c := ui.Current()
	adding := d.ID == ""
	title, submit := locales.RemoteAdd(), locales.RemoteConnect()
	if !adding {
		title, submit = locales.AcctEdit(), locales.RemoteSave()
	}
	name, link := ui.NewSignal(d.Name), ui.NewSignal("")
	enabled, scanning := ui.NewSignal(!d.Paused), ui.NewSignal(startScanner)
	busy, confirm := ui.NewSignal(false), ui.NewSignal(false)
	notice := ui.NewSignal("")
	closed := false
	ui.OnCleanup(func() { closed = true; link.Set("") })
	run := func(remove bool) {
		if busy.Peek() {
			return
		}
		next, key := d, strings.TrimSpace(link.Peek())
		next.Name, next.Paused = name.Peek(), !enabled.Peek()
		if !remove && (adding || key != "") {
			if _, err := remote.PairAddress(key); err != nil {
				notice.Set(deviceError(err))
				return
			}
		}
		busy.Set(true)
		notice.Set("")
		go func() {
			var err error
			if remove {
				err = a.monitor.Remove(d.ID)
			} else {
				err = a.monitor.Save(next, key)
			}
			c.Post(func() {
				if closed {
					return
				}
				busy.Set(false)
				if err != nil {
					if err == remote.ErrAddress {
						notice.Set(locales.RemoteInvalidName())
					} else {
						notice.Set(deviceError(err))
					}
					return
				}
				a.refresh()
				if remove || adding {
					a.router.Reset("/")
				} else {
					a.router.Back()
				}
			})
		}()
	}
	save := func() { run(false) }
	ui.AlertDialog(confirm, locales.RemoteRemove(d.Name), locales.RemoteRemoveDetail(),
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.AcctDelete(), Destructive: true, OnClick: func() { run(true) }})
	accept := func(raw string) {
		if closed || busy.Peek() {
			return
		}
		if _, err := remote.PairAddress(raw); err != nil {
			link.Set("")
			notice.Set(deviceError(err))
			return
		}
		notice.Set("")
		link.Set(strings.TrimSpace(raw))
		scanning.Set(false)
	}
	field := func(label, hint string, value *ui.Signal[string], secret bool) {
		ui.Column().Style(s.Width(s.Fill), s.Gap(5)).Children(func() {
			ui.Text(label).Style(phoneNote)
			ui.TextInput(value).Password(secret).Autocorrect(false).
				Capitalize(ui.CapitalizeNone).OnSubmit(save).Placeholder(hint).Label(label).OnChange(func() { notice.Set("") }).Disabled(busy).
				Style(s.Width(s.Fill), s.Height(48), s.FontSize(16), s.Padding(6, 1), s.Radius(0),
					s.Background(colInk.Alpha(0)), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colInk.Alpha(.18)), s.Focused(s.BorderColor(colAccent)))
		})
	}
	a.page(title, nil, func() {
		ui.Show(scanning, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(288), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
				a.host.Scan(accept)
			})
			phoneButton(locales.RemoteLink(), nil, func() { notice.Set(""); scanning.Set(false) })
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Wrap(true)).Children(func() {
				phoneButton(locales.RemoteScan(), phoneScan, func() { notice.Set(""); scanning.Set(true) }).Disabled(busy)
				phoneButton(locales.RemotePaste(), nil, func() { accept(a.host.Paste()) }).Disabled(busy)
			})
			ui.DynamicOn(func() string {
				address, _ := remote.PairAddress(link.Get())
				return address
			}, func(address string) {
				if address != "" {
					ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
						ui.Text(locales.RemotePreview()).Style(phoneNote)
						ui.Text(address).Style(phoneTitle, s.FontSize(21))
					})
					return
				}
				hint := "shihen://…"
				if !adding {
					hint = locales.RemoteKeepLink()
				}
				field(locales.RemoteLink(), hint, link, true)
			})
			field(locales.RemoteName(), locales.RemoteOptional(), name, false)
			if !adding {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.MinHeight(46)).Children(func() {
					ui.Text(locales.SystemMonitor()).Style(stBody, s.FontSize(16))
					ui.Switch(enabled, "").Label(locales.RemotePause(d.Name)).Disabled(busy)
				})
			}
		})
		ui.Show(func() bool { return notice.Get() != "" }, func() {
			ui.Text(notice).Style(phoneNote, s.TextColor(colRose), s.Width(s.Fill))
		})
		ui.Show(func() bool { return !scanning.Get() }, func() {
			primaryPhoneButton(submit, nil, save).Disabled(busy)
			if !adding {
				phoneButton(locales.AcctDelete(), nil, func() { confirm.Set(true) }).Style(s.TextColor(colRose), s.AlignSelf(s.Center)).Disabled(busy)
			}
		})
	})
}
