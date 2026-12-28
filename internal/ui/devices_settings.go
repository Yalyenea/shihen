package ui

import (
	"strings"
	"time"

	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/skip2/go-qrcode"
)

func (st *appState) revealDeviceRow(id string, row ui.Element) {
	ui.Watch(st.revealDevice.Get, func(target, _ string) {
		if target == id {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
			st.revealDevice.Set("")
		}
	})
}

func deviceSettings(st *appState) {
	m := st.host.Devices
	busy := ui.NewSignal(false)
	notice := ui.NewSignal("")
	editing := ui.NewSignal(st.addingDevice)
	st.addingDevice = false
	var original remote.Device
	disposed := false
	ui.OnCleanup(func() { disposed = true })
	run := func(work func() error) {
		if busy.Peek() {
			return
		}
		busy.Set(true)
		notice.Set("")
		go func() {
			err := work()
			st.post(func() {
				if disposed {
					return
				}
				busy.Set(false)
				st.refreshDevices()
				if err != nil {
					// A failed restart already has an inline status under Sharing.
					if editing.Peek() || st.devices.Peek().Err != err {
						notice.Set(deviceError(err))
					}
					return
				}
				if editing.Peek() {
					list := st.deviceList.Peek()
					if original.ID == "" && len(list) > 0 {
						st.revealDevice.Set(list[len(list)-1].ID)
					} else if deviceRow(st.devices.Peek(), original.ID).ID != "" {
						st.revealDevice.Set(original.ID)
					}
				}
				editing.Set(false)
			})
		}()
	}
	edit := func(d remote.Device) {
		original = d
		notice.Set("")
		editing.Set(true)
	}
	confirm := ui.NewSignal(false)
	ui.AlertDialog(confirm, func() string { return locales.RemoteRemove(original.Name) }, locales.RemoteRemoveDetail(),
		ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.AcctDelete(), Destructive: true, OnClick: func() { id := original.ID; run(func() error { return m.Remove(id) }) }})
	st.section().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		sectionHeader(locales.RemoteDevices(), func() {
			ui.Show(func() bool { return !editing.Get() }, func() {
				ui.Show(func() bool { return hasActiveDevices(st.deviceList.Get()) }, func() {
					ui.Text(locales.RemoteView()).Style(stInlineLink, s.TextColor(colAccent)).Role(ui.RoleButton).Focusable().OnClick(func() { st.deviceID.Set(""); st.openLiveSystem(sysTabDevices) })
				})
				ui.Text(locales.RemoteAdd()).Style(stActionBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { edit(remote.Device{}) })
			})
		})
		ui.Show(editing, func() {
			d := original
			name, address, link := ui.NewSignal(d.Name), ui.NewSignal(d.Address), ui.NewSignal("")
			direct := ui.NewSignal(d.Direct)
			alert := ui.NewSignal(d.Alert)
			save := func() {
				next := d
				next.Name, next.Direct = name.Peek(), direct.Peek()
				next.Alert = alert.Peek()
				key := ""
				if next.Direct {
					key = link.Peek()
				} else {
					next.Address = address.Peek()
				}
				run(func() error { return m.Save(next, key) })
			}
			field := func(label, placeholder string, value *ui.Signal[string], password bool) {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(label).Style(stMicroLabel)
					ui.TextInput(value).OnSubmit(save).Password(password).Placeholder(placeholder).Label(label).Style(s.Width(s.Fill), s.Height(32), s.FontSize(13), s.Padding(6, 1), s.Radius(0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(colInk.Alpha(.14)), s.Background(colInk.Alpha(0)), s.Focused(s.BorderColor(colAccent))).OnChange(func() { notice.Set("") })
				})
			}
			pageTabs(direct, choice[bool]{false, "SSH"}, choice[bool]{true, locales.RemoteDirect()})
			ui.Watch(direct.Get, func(_, _ bool) { notice.Set("") })
			ui.DynamicOn(direct.Get, func(paired bool) {
				if paired {
					hint := "shihen://…"
					if d.Direct {
						hint = locales.RemoteKeepLink()
					}
					field(locales.RemoteLink(), hint, link, true)
				} else {
					field(locales.RemoteAddress(), "host  /  user@host:22", address, false)
				}
			})
			field(locales.RemoteName(), locales.RemoteOptional(), name, false)
			settingRow(locales.RemoteUsageAlerts(), func() { ui.Switch(alert, "").Label(locales.RemoteUsageAlerts()) })
			ui.Show(alert, func() { ui.Text(locales.RemoteUsageRule()).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.4)) })
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
				if d.ID != "" {
					ui.Text(locales.AcctDelete()).Style(stDangerBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { confirm.Set(true) })
				}
				ui.Spacer()
				ui.Text(locales.Cancel()).Style(stInlineLink).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { st.revealDevice.Set(d.ID); editing.Set(false); notice.Set("") })
				ui.Text(locales.RemoteSave()).Style(stActionBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(save)
			})
		}, func() {
			ui.Dynamic(func() {
				for _, d := range st.deviceList.Get() {
					current := func() remote.Row { return deviceRow(st.devices.Get(), d.ID) }
					enabled := ui.NewSignal(!d.Paused)
					row := ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.MinHeight(44))
					st.revealDeviceRow(d.ID, row)
					row.Children(func() {
						ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(4)).Children(func() {
							ui.Text(d.Name).Style(stNum, deviceText(d.Name, st.devices.Peek())).Tooltip(d.Name)
							ui.Text(func() string {
								fields := []string{"SSH"}
								if d.Direct {
									fields[0] = "Shihen"
								}
								if d.Address != d.Name {
									fields = append(fields, d.Address)
								}
								if os := deviceOS(current().OS); os != "" {
									fields = append(fields, os)
								}
								return strings.Join(fields, " · ")
							}).Style(stMuted, s.NoWrap(false), s.SingleLine(true)).Tooltip(d.Address)
						})
						ui.Show(func() bool { return current().Err != nil }, func() {
							ui.Text(locales.RemoteRetry()).Style(stInlineLink).Label(locales.RemoteRetry() + " · " + d.Name).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { m.Retry(d.ID); st.refreshDevices() })
						}, func() {
							ui.Text(func() string { return deviceStatus(current()) }).Style(stMuted, s.When(func() bool { return current().Latest() != nil }, s.TextColor(colTeal)))
						})
						ui.Text(locales.AcctEdit()).Style(stInlineLink, s.TextColor(colAccent)).Label(locales.AcctEdit() + " · " + d.Name).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { edit(d) })
						ui.Switch(enabled, "").Label(locales.RemotePause(d.Name)).Disabled(busy).OnChange(func() {
							next := d
							next.Paused = !enabled.Peek()
							enabled.Set(!d.Paused)
							run(func() error { return m.Save(next, "") })
						})
					})
					ui.Show(func() bool { return current().Err != nil }, func() {
						ui.Text(func() string {
							row := current()
							detail := deviceError(row.Err)
							if ms := row.LastMS; ms > 0 {
								detail += " · " + time.UnixMilli(ms).Format("15:04:05")
							}
							return detail
						}).Style(stMuted, s.Width(s.Fill), s.TextColor(colRose))
					})
				}
			})
		})
		ui.Show(func() bool { return notice.Get() != "" || busy.Get() }, func() {
			ui.Text(func() string {
				if busy.Get() {
					return locales.AcctWorking()
				}
				return notice.Get()
			}).Style(stMuted, s.When(func() bool { return !busy.Get() }, s.TextColor(colRose)))
		})
	})
	ui.Show(func() bool { return !editing.Get() }, func() {
		deviceSharing(st, busy, run)
	})
}

func deviceSharing(st *appState, busy *ui.Signal[bool], run func(func() error)) {
	m := st.host.Devices
	stop := ui.NewSignal(false)
	ui.AlertDialog(stop, locales.RemoteRevoke(), "", ui.AlertButton{Label: locales.Cancel()},
		ui.AlertButton{Label: locales.RemoteStop(), Destructive: true, OnClick: func() { run(func() error { return m.Share("") }) }})
	label := func(addresses []remote.Address, ip string) string {
		for _, a := range addresses {
			if a.IP == ip {
				if a.Tailscale {
					return "Tailscale · " + ip
				}
				return locales.RemoteLAN() + " · " + ip
			}
		}
		return ip
	}
	st.section().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		st.revealDeviceRow(sharingTarget, sectionHeader(locales.RemoteShare(), nil))
		ui.DynamicOn(func() string { return st.devices.Get().Share }, func(ip string) {
			addresses := remote.Addresses()
			if ip != "" {
				copied := ui.NewSignal(false)
				showQR := ui.NewSignal(false)
				ui.Row().Style(s.Align(s.Center), s.Width(s.Fill), s.Gap(10), s.Wrap(true)).Children(func() {
					ui.Text(label(addresses, ip)).Style(stNum)
					ui.Spacer()
					ui.Show(func() bool { return st.devices.Get().Sharing }, func() {
						ui.Text(func() string {
							if showQR.Get() {
								return locales.RemoteHideQR()
							}
							return locales.RemoteQR()
						}).Style(stActionBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { showQR.Set(!showQR.Peek()) })
					})
					ui.Show(func() bool { return st.devices.Get().Sharing && st.host.CopyLink != nil }, func() {
						ui.Text(func() string {
							if copied.Get() {
								return locales.RemoteCopied()
							}
							return locales.RemoteCopy()
						}).Style(stActionBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() {
							st.host.CopyLink(m.Link())
							copied.Set(true)
						})
					})
					ui.Show(func() bool { return !st.devices.Get().Sharing && st.devices.Get().Err != nil }, func() {
						ui.Text(locales.RemoteRetry()).Style(stInlineLink, s.TextColor(colAccent)).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { run(m.RetryShare) })
					})
					ui.Text(locales.RemoteStop()).Style(stDangerBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { stop.Set(true) })
				})
				ui.Show(func() bool { return st.devices.Get().SharingUsage }, func() { ui.Text(locales.RemoteUsageActive()).Style(stMuted) })
				ui.Show(func() bool { return showQR.Get() && st.devices.Get().Sharing }, func() {
					// A QR code carries the same long-lived secret as the link.
					ui.OnCleanup(ui.Current().After(time.Minute, func() { showQR.Set(false) }))
					pairingCode(m.Link())
				})
				return
			}

			if len(addresses) == 0 {
				ui.Text(locales.RemoteNoIP()).Style(stMuted)
				return
			}
			start := ui.NewSignal(false)
			selected := ui.NewSignal(addresses[0].IP)
			details := ui.NewSignal(false)
			ui.AlertDialog(start, locales.RemoteConfirm(), func() string {
				if details.Get() {
					return locales.RemotePrivacy() + "\n" + locales.RemoteUsagePrivacy()
				}
				return locales.RemotePrivacy()
			}, ui.AlertButton{Label: locales.Cancel()},
				ui.AlertButton{Label: locales.RemoteStart(), OnClick: func() {
					ip, include := selected.Peek(), details.Peek()
					run(func() error { return m.ShareWithUsage(ip, include) })
				}})
			settingRow(locales.RemoteShareUsage(), func() { ui.Switch(details, "").Label(locales.RemoteShareUsage()).Disabled(busy) })
			ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(8)).Children(func() {
				for _, addr := range addresses {
					ui.Text(label(addresses, addr.IP)).Style(stRangeTab, s.When(func() bool { return selected.Get() == addr.IP }, stRangeTabActive)).Role(ui.RoleButton).Focusable().OnClick(func() { selected.Set(addr.IP) })
				}
				ui.Spacer()
				ui.Text(locales.RemoteStart()).Style(stActionBtn).Disabled(busy).Role(ui.RoleButton).Focusable().OnClick(func() { start.Set(true) })
			})
		})
		ui.Show(func() bool { return st.devices.Get().Err != nil }, func() {
			ui.Text(func() string { return deviceError(st.devices.Get().Err) }).Style(stMuted, s.TextColor(colRose))
		})
	})
}

func pairingCode(link string) {
	code, err := qrcode.New(link, qrcode.Medium)
	if err != nil || link == "" {
		ui.Text(locales.RemoteQRFailed()).Style(stMuted, s.TextColor(colRose))
		return
	}
	image := ui.NewBitmap(code.Image(-3)).Pixelated()
	ui.Image(image).Fit(ui.Contain).Style(s.Width(288), s.MaxWidth(s.Fill), s.Height(288), s.AlignSelf(s.Center))
}
