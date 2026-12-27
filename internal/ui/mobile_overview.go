package ui

import (
	"fmt"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *mobileDevices) overview(list []remote.Device) {
	local := func() remote.Row { return deviceRow(a.view.Get(), remote.LocalID) }
	hasLocal := func() bool { return local().OS == "android" && local().Latest() != nil && a.overviewItems.Get() != 0 }
	hasPeers := ui.NewMemo(func() bool {
		for _, r := range a.view.Get().Rows {
			if r.ID != remote.LocalID && r.Latest() != nil {
				return true
			}
		}
		return false
	})
	viewport := a.homeScroll.Size()
	ui.Column().Style(s.Width(s.Fill), s.Gap(24), s.Justify(s.SpaceAround), s.SnapAlign(s.Start), s.Dynamic(func() s.Attr {
		if !hasPeers.Get() || !hasLocal() {
			return s.MinHeight(0)
		}
		return s.MinHeight(max(0, viewport.Get().Height-24))
	})).Children(func() {
		a.overviewTable(list)
		ui.Show(hasLocal, func() { a.localPanel(local) })
	})
	ui.Show(hasPeers.Get, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(30), s.SnapAlign(s.Start)).Children(func() {
			for _, d := range list {
				if d.ID == remote.LocalID || d.Paused {
					continue
				}
				current := func() remote.Row { return deviceRow(a.view.Get(), d.ID) }
				ui.Show(func() bool { return current().Latest() != nil }, func() {
					a.deviceSection(d.ID, func() string { return d.Name }, func() string { return deviceOS(current().OS) }, func() {
						a.phoneReadings(current, false)
					})
				})
			}
		})
	})
}

func (a *mobileDevices) deviceSection(id string, title, subtitle func() string, body func()) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(16), s.Padding(8, 0), s.Pressed(s.Opacity(.62))).Role(ui.RoleButton).
		Label(locales.RemoteView() + " · " + title()).OnClick(func() { a.router.Push("/device/" + id) }).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
			ui.Text(title).Style(phoneTitle, s.FontSize(21), s.Grow(1))
			ui.Text(subtitle).Style(phoneNote, s.SingleLine(true), s.MaxWidth(s.Percent(45)))
			ui.Icon(icoChevronRight).Style(s.Width(16), s.Height(16), s.TextColor(colMuted))
		})
		body()
	})
}

func (a *mobileDevices) localPanel(current func() remote.Row) {
	size := ui.Current().Size()
	a.deviceSection(remote.LocalID, func() string { return current().Info.Model }, func() string { return networkLabel(current().Info) }, func() {
		ui.Column().Style(s.Width(s.Fill), s.Dynamic(func() s.Attr { return s.Gap(min(30, max(14, (size.Get().Height-550)/12))) })).Children(func() {
			enabled := func(kind domain.ResourceMask) bool { return a.overviewItems.Get()&kind != 0 }
			labelRow := func(title string, extra func() string) {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(9)).Children(func() {
					ui.Text(func() string {
						if title == locales.CpuFrequency() && size.Get().Width < 370 {
							return "CPU"
						}
						return title
					}).Style(phoneNote, s.NoShrink(true))
					ui.Text(extra).Style(stNum, s.FontSize(15), s.MinWidth(0), s.Grow(1), s.TextAlign(s.End), s.SingleLine(true))
				})
			}
			ui.Show(func() bool { return enabled(domain.CPU) && current().Info.CPUFrequency != "" }, func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
					labelRow(locales.CpuFrequency(), func() string { return current().Info.CPU })
					ui.Text(func() string { return current().Info.CPUFrequency }).Style(stKPIVal, s.FontSize(20), s.Width(s.Fill))
				})
			})
			capacity := func(title string, kind domain.ResourceMask, color s.Color, format func(int64) string) {
				values := func() (int64, int64) {
					if p := current().Latest(); p != nil {
						if kind == domain.Memory && p.MemUsed != nil && p.MemTotal != nil {
							return *p.MemUsed, *p.MemTotal
						}
						if kind == domain.Disk && p.DiskUsed != nil && p.DiskTotal != nil {
							return *p.DiskUsed, *p.DiskTotal
						}
					}
					return 0, 0
				}
				ui.Show(func() bool { _, total := values(); return enabled(kind) && total > 0 }, func() {
					deviceMeter(func() *float64 {
						used, total := values()
						if total <= 0 {
							return nil
						}
						return new(100 * float64(used) / float64(total))
					}, color, 5, func() {
						labelRow(title, func() string {
							used, total := values()
							return format(used) + " / " + format(total)
						})
					})
				})
			}
			capacity(locales.Memory(), domain.Memory, colTeal, fmtBytes)
			capacity(locales.DeviceStorage(), domain.Disk, colCyan, fmtDiskBytes)
			ui.Show(func() bool { return enabled(domain.Power) && current().Info.Battery != nil }, func() {
				deviceMeter(func() *float64 { return current().Info.Battery }, colAccent, 5, func() {
					labelRow(locales.DeviceBattery(), func() string {
						i := current().Info
						label := batteryLabel(i)
						if a.temperatures.Get() && i.BatteryTemp != nil {
							label += fmt.Sprintf("  ·  %.1f °C", *i.BatteryTemp)
						}
						return label
					})
				})
			})
		})
	})
}

func (a *mobileDevices) overviewTable(list []remote.Device) {
	size := ui.Current().Size()
	cols := s.Of(s.Width(s.Fill), s.Align(s.Center), s.Dynamic(func() s.Attr {
		width := min(float32(90), max(58, (size.Get().Width-170)/3))
		return s.Columns(s.Tracks(s.Fr(1), s.Fixed(width), s.Fixed(width), s.Fixed(width)))
	}))
	metrics := DefaultTrayConfig().flyoutMetrics(0)
	ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.Box().Style(cols, s.Margin(0, 0, 5, 0)).Children(func() {
			ui.Text(func() string { return locales.RemoteConnected(strconv.Itoa(a.view.Get().Online)) }).Style(phoneNote, s.SingleLine(true))
			for _, metric := range metrics {
				ui.Text(metric.label).Style(phoneNote, s.FontSize(13), s.TextAlign(s.End))
			}
		})
		row := func(d remote.Device) {
			current := func() remote.Row { return deviceRow(a.view.Get(), d.ID) }
			total := d.ID == remote.TotalID
			name := deviceName(remote.Row{Device: d})
			item := ui.Box().Style(cols, s.Dynamic(func() s.Attr { return s.MinHeight(min(70, max(48, (size.Get().Height-160)/10))) }), s.When(total, s.MinHeight(38)))
			if !total {
				item.Style(s.Pressed(s.Opacity(.6))).Role(ui.RoleButton).Label(locales.RemoteMonitoring(name)).
					OnClick(func() { a.router.Push("/device/" + d.ID) })
			}
			item.Children(func() {
				ui.Column().Style(s.Gap(5), s.MinWidth(0), s.Padding(0, 4, 0, 0)).Children(func() {
					ui.Text(name).Style(phoneTitle, s.FontSize(16), s.When(total, s.FontSize(15)))
					if !total {
						ui.Text(func() string {
							r := current()
							if r.Latest() == nil {
								return deviceStatus(r)
							}
							if a.temperatures.Get() && r.Info.BatteryTemp != nil {
								return batteryTemperature(r)
							}
							if r.ID == remote.LocalID && r.Info.Model != "" {
								return r.Info.Model
							}
							return deviceOS(r.OS)
						}).Style(phoneNote, s.FontSize(12), s.SingleLine(true), s.When(func() bool { return current().Err != nil }, s.TextColor(colRose)))
					}
				})
				for _, metric := range metrics {
					ui.Column().Style(s.Width(s.Fill), s.Gap(5), s.Align(s.End)).Children(func() {
						deviceRing(metric.liveSeries, current, true)
						if !total {
							ui.Show(func() bool { return a.temperatures.Get() && hasComponentTemperatures(current()) }, func() {
								ui.Text(func() string { return componentTemperature(current(), metric.kind) }).Style(stNumMuted, s.FontSize(12), s.Height(16))
							})
						}
					})
				}
			})
		}
		active := 0
		for _, d := range list {
			row(d)
			if !d.Paused {
				active++
			}
		}
		if active > 1 {
			row(remote.Device{ID: remote.TotalID})
		}
	})
}
