package ui

import (
	"fmt"
	"slices"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func deviceRing(metric liveSeries, current func() remote.Row, phone bool) {
	size := ui.Current().Size()
	diameter, font, width := float32(15), float32(11), float32(32)
	if phone {
		diameter, font, width = 17, 13, 38
	}
	value := ui.NewMemo(func() *float64 { return metric.value(current().Latest()) })
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.End), s.Gap(2)).Children(func() {
		ring := ui.Box().Style(s.Width(diameter), s.Height(diameter), s.When(func() bool { return value.Get() == nil || phone && size.Get().Width < 360 }, s.Opacity(0))).Draw(func(p *ui.Painter, r ui.Rect) {
			drawProgressRing(p, r, number(value.Peek()), 2.5, metric.color)
		})
		ui.Effect(func() { value.Get(); ring.Repaint() })
		ui.Text(func() string { return fmtShortPct(value.Get()) }).Style(stNum, s.Width(width), s.FontSize(font), s.TextAlign(s.End),
			s.When(func() bool { return value.Get() == nil }, s.TextColor(colMuted)))
	})
}

func deviceRingTip(row remote.Row) string {
	name := deviceName(row)
	p := row.Latest()
	if p == nil {
		return name + " · " + deviceStatus(row)
	}
	return fmt.Sprintf("%s\n%s  ↓ %s   ↑ %s\n%s  %s %s   %s %s", name,
		locales.Network(), fmtRateBPS(p.RxBPS), fmtRateBPS(p.TxBPS),
		locales.Disk(), locales.ReadShort(), fmtRateBPS(p.ReadBPS), locales.WriteShort(), fmtRateBPS(p.WriteBPS))
}

func (cfg TrayConfig) showDeviceRows(list []remote.Device) bool {
	const percentages = domain.CPU | domain.Memory | domain.GPU
	if cfg.HideDevices || cfg.DeviceHidden&percentages == percentages {
		return false
	}
	total := !slices.Contains(cfg.HiddenRows, remote.TotalID)
	return slices.ContainsFunc(list, func(d remote.Device) bool {
		return !d.Paused && (total || !slices.Contains(cfg.HiddenRows, d.ID))
	})
}

func flyoutDevices(local *ui.Signal[*domain.Snapshot], m *remote.Monitor, cfg TrayConfig, navigate func(Destination)) {
	view := ui.NewMemo(func() *remote.View {
		v := m.View(time.Now(), local.Get())
		return &v
	})
	rowHeight := float32(22)
	if cfg.QuickTemperatures {
		rowHeight = 38
	}
	const maxRows = 3
	metrics := cfg.flyoutMetrics(cfg.DeviceHidden)
	tracks := []s.Track{s.Fr(1)}
	for range metrics {
		tracks = append(tracks, s.Fixed(56))
	}
	columns := s.Of(s.Width(s.Fill), s.Columns(s.Tracks(tracks...)),
		s.Gap(12), s.Align(s.Center), s.Padding(0, 10, 0, 6))
	ui.Box().Style(columns).Children(func() {
		ui.Text(func() string { return locales.RemoteConnected(fmt.Sprint(view.Get().Online)) }).Style(stMicroLabel)
		for _, metric := range metrics {
			ui.Text(metric.label).Style(stMicroLabel, s.TextAlign(s.End))
		}
	})
	row := func(d remote.Device) {
		name := deviceName(remote.Row{Device: d})
		current := func() remote.Row { return deviceRow(view.Get(), d.ID) }
		showTemp := cfg.QuickTemperatures && d.ID != remote.TotalID
		ui.Box().Style(stFlyoutRow, columns, s.Height(22), s.When(showTemp, s.Height(rowHeight))).
			Label(locales.RemoteMonitoring(name)).
			Tooltip(func() string { return deviceRingTip(current()) }).
			OnClick(func() { navigate(Destination{Page: PageSystem, DeviceID: d.ID}) }).
			Children(func() {
				ui.Column().Style(s.MinWidth(0), s.Gap(2)).Children(func() {
					ui.Text(name).Style(stNum, deviceText(name, view.Peek()), s.FontSize(12),
						s.When(d.ID == remote.TotalID, s.FontWeight(s.Semibold)),
						s.When(func() bool { return current().Latest() == nil }, s.TextColor(colMuted)))
					if showTemp {
						temperatureCaption(func() string { return batteryTemperature(current()) })
					}
				})
				for _, metric := range metrics {
					ui.Column().Style(s.Width(s.Fill), s.Gap(2), s.Align(s.End)).Children(func() {
						deviceRing(metric.liveSeries, current, false)
						if showTemp {
							componentCaption(current, metric.kind, func() bool { return hasComponentTemperatures(current()) })
						}
					})
				}
			})
	}
	peers := ui.NewMemoFunc(func() []remote.Device {
		var list []remote.Device
		for _, r := range view.Get().Rows {
			if !r.Paused && r.ID != remote.LocalID && !slices.Contains(cfg.HiddenRows, r.ID) {
				list = append(list, r.Device)
			}
		}
		return list
	}, slices.Equal[[]remote.Device])
	ui.Dynamic(func() {
		list := peers.Get()
		body := func() {
			ui.Column().Style(s.Width(s.Fill)).Children(func() {
				for _, d := range list {
					row(d)
				}
			})
		}
		if len(list) > maxRows {
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(maxRows*rowHeight)).Children(body)
		} else {
			body()
		}
	})
	if !slices.Contains(cfg.HiddenRows, remote.TotalID) {
		row(remote.Device{ID: remote.TotalID})
	}
}
