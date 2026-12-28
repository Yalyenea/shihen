package ui

import (
	"slices"
	"time"

	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *mobileDevices) share() {
	c := ui.Current()
	m := a.monitor
	busy := ui.NewSignal(false)
	message := ui.NewSignal("")
	selected := ui.NewSignal("")
	confirm, stop := ui.NewSignal(false), ui.NewSignal(false)
	closed := false
	ui.OnCleanup(func() { closed = true })
	run := func(work func() error) {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		message.Set("")
		go func() {
			err := work()
			c.Post(func() {
				if closed {
					return
				}
				busy.Set(false)
				a.refresh()
				if err != nil {
					message.Set(deviceError(err))
				}
			})
		}()
	}
	ui.AlertDialog(confirm, locales.DevicePhoneConfirm(), locales.DevicePhonePrivacy(), ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.RemoteStart(), OnClick: func() { ip := selected.Peek(); run(func() error { return m.Share(ip) }) }})
	ui.AlertDialog(stop, locales.RemoteRevoke(), "", ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.RemoteStop(), Destructive: true, OnClick: func() { run(func() error { return m.Share("") }) }})
	addresses := ui.NewMemoFunc(func() []remote.Address {
		a.view.Get()
		return m.Addresses()
	}, slices.Equal[[]remote.Address])
	ui.WatchFunc(addresses.Get, func(list, _ []remote.Address) {
		if slices.ContainsFunc(list, func(addr remote.Address) bool { return addr.IP == selected.Peek() }) {
			return
		}
		confirm.Set(false)
		if len(list) == 0 {
			selected.Set("")
		} else {
			selected.Set(list[0].IP)
		}
	}, slices.Equal[[]remote.Address])
	a.page(locales.DeviceSharePhone(), nil, func() {
		ui.DynamicOn(func() string { return a.view.Get().Share }, func(address string) {
			if address == "" {
				ui.Dynamic(func() {
					list := addresses.Get()
					if len(list) == 0 {
						ui.Text(locales.RemoteNoIP()).Style(phoneNote)
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
						for _, item := range list {
							label := locales.RemoteLAN()
							if item.Tailscale {
								label = "Tailscale"
							}
							phoneButton(label+"  ·  "+item.IP, nil, func() { selected.Set(item.IP) }).
								Style(s.Width(s.Fill), s.Justify(s.Start), s.TextColor(colMuted),
									s.When(func() bool { return item.IP == selected.Get() }, s.TextColor(colAccent), s.FontWeight(s.Bold)))
						}
					})
					primaryPhoneButton(locales.RemoteStart(), nil, func() { confirm.Set(true) }).Disabled(busy)
				})
				return
			}
			ui.Text(address).Style(phoneTitle)
			ui.Show(func() bool { return a.view.Get().Sharing }, func() {
				copied, show := ui.NewSignal(false), ui.NewSignal(false)
				primaryPhoneButton(locales.RemoteCopy(), nil, func() { c.WriteClipboard(m.Link()); copied.Set(true) })
				ui.Show(copied, func() { ui.Text(locales.RemoteCopied()).Style(phoneNote, s.TextColor(colTeal)) })
				ui.DynamicOn(show.Get, func(revealed bool) {
					label := locales.RemoteQR()
					if revealed {
						label = locales.RemoteHideQR()
					}
					phoneButton(label, phoneScan, func() { show.Set(!revealed) })
					if revealed {
						ui.OnCleanup(c.After(time.Minute, func() { show.Set(false) }))
						pairingCode(m.Link())
					}
				})
			}, func() {
				ui.Text(func() string {
					if e := a.view.Get().Err; e != nil {
						return deviceError(e)
					}
					return locales.RemoteStarting()
				}).Style(phoneNote)
				phoneButton(locales.RemoteRetry(), icoRefresh, func() { run(m.RetryShare) }).Disabled(busy)
			})
			phoneButton(locales.RemoteStop(), nil, func() { stop.Set(true) }).Style(s.TextColor(colRose)).Disabled(busy)
		})
		ui.Show(func() bool { return message.Get() != "" }, func() { ui.Text(message).Style(phoneNote, s.TextColor(colRose)) })
	})
}
