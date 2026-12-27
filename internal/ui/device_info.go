package ui

import (
	"fmt"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The same fields, in the same order, for the local machine and its peers.
func deviceInfo(current func() remote.Row, phone bool) {
	labelWidth, size := float32(116), float32(13)
	if phone {
		labelWidth, size = 94, 15
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(15)).Children(func() {
		item := func(label string, read func(remote.Row) string) {
			value := ui.NewMemo(func() string { return read(current()) })
			ui.Show(func() bool { return value.Get() != "" }, func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Start)).Children(func() {
					ui.Text(label).Style(s.Width(labelWidth), s.FontSize(size), s.TextColor(colMuted))
					ui.Text(value.Get).Style(s.Grow(1), s.MinWidth(0), s.FontSize(size), s.TextColor(colInk), s.FontWeight(s.Medium))
				})
			})
		}
		item(locales.DeviceModel(), func(r remote.Row) string { return r.Info.Model })
		item(locales.System(), func(r remote.Row) string {
			if r.Info.System != "" {
				return r.Info.System
			}
			return deviceOS(r.OS)
		})
		item(locales.DeviceKernel(), func(r remote.Row) string { return r.Info.Kernel })
		item(locales.DeviceArch(), func(r remote.Row) string { return r.Info.Arch })
		item(locales.DeviceUptime(), func(r remote.Row) string {
			if r.Info.BootTime == 0 || r.Latest() == nil {
				return ""
			}
			d := time.Since(time.Unix(r.Info.BootTime, 0))
			if d <= 0 {
				return ""
			}
			if d < 24*time.Hour {
				return fmtDurationMS(d.Milliseconds())
			}
			return fmt.Sprintf(locales.Days(), int(d/(24*time.Hour))) + " " + fmtDurationMS((d % (24 * time.Hour)).Milliseconds())
		})
		item("CPU", func(r remote.Row) string {
			value := r.Info.CPU
			if p := r.Latest(); p != nil && p.CPUCores > 0 {
				if value != "" {
					value += " · "
				}
				value += fmt.Sprintf(locales.CpuCoreCount(), p.CPUCores)
			}
			return value
		})
		item(locales.CpuFrequency(), func(r remote.Row) string {
			if r.Latest() == nil {
				return ""
			}
			return r.Info.CPUFrequency
		})
		item("GPU", func(r remote.Row) string { return r.Info.GPU })
		item(locales.Memory(), func(r remote.Row) string {
			if p := r.Latest(); p != nil && p.MemTotal != nil && p.MemUsed != nil {
				return fmtBytes(*p.MemUsed) + " / " + fmtBytes(*p.MemTotal)
			}
			return ""
		})
		item(locales.DeviceStorage(), func(r remote.Row) string {
			if p := r.Latest(); p != nil && p.DiskTotal != nil && p.DiskUsed != nil {
				return fmtDiskBytes(*p.DiskUsed) + " / " + fmtDiskBytes(*p.DiskTotal)
			}
			return ""
		})
		item(locales.DeviceDisplay(), func(r remote.Row) string { return r.Info.Display })
		item(locales.DeviceDesktop(), func(r remote.Row) string { return r.Info.Desktop })
		item("Shell", func(r remote.Row) string { return r.Info.Shell })
		item(locales.DevicePackages(), func(r remote.Row) string { return r.Info.Packages })
		item(locales.DeviceLocale(), func(r remote.Row) string { return r.Info.Locale })
		item(locales.DeviceConnection(), func(r remote.Row) string {
			if r.Latest() == nil {
				return ""
			}
			return networkLabel(r.Info)
		})
		item(locales.Battery(), func(r remote.Row) string {
			if r.Latest() == nil {
				return ""
			}
			if r.Info.Battery != nil {
				return batteryLabel(r.Info)
			}
			p := r.Latest()
			return batteryLabel(remote.DeviceInfo{Battery: p.BatteryPct, Charging: p.Charging})
		})
		item(locales.DeviceBatteryTemp(), func(r remote.Row) string {
			if r.Latest() == nil || r.Info.BatteryTemp == nil {
				return ""
			}
			return fmt.Sprintf("%.1f °C", *r.Info.BatteryTemp)
		})
	})
}

func batteryLabel(i remote.DeviceInfo) string {
	if i.Battery == nil {
		return ""
	}
	v := fmt.Sprintf("%.0f%%", *i.Battery)
	if i.Charging != nil && *i.Charging {
		v += locales.ChargingSuffix()
	}
	return v
}

func networkLabel(i remote.DeviceInfo) string {
	return strings.ReplaceAll(i.Network, "Cellular", locales.DeviceCellular())
}

func phoneVitals(current func() remote.Row) {
	ui.Row().Style(s.Width(s.Fill), s.GapX(20), s.GapY(12), s.Wrap(true)).Children(func() {
		value := func(label string, text func() string) {
			ui.Show(func() bool { return text() != "" }, func() {
				ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
					ui.Text(label).Style(stMicroLabel)
					ui.Text(text).Style(stNum, s.FontSize(16))
				})
			})
		}
		value(locales.DeviceCharge(), func() string { return batteryLabel(current().Info) })
		value(locales.DeviceBatteryTemp(), func() string {
			if t := current().Info.BatteryTemp; t != nil {
				return fmt.Sprintf("%.1f °C", *t)
			}
			return ""
		})
		value(locales.DeviceAvailable(), func() string {
			p := current().Latest()
			if p == nil || p.DiskTotal == nil || p.DiskUsed == nil {
				return ""
			}
			return fmtDiskBytes(*p.DiskTotal - *p.DiskUsed)
		})
		value(locales.DeviceConnection(), func() string { return networkLabel(current().Info) })
	})
}

func hasComponentTemperatures(r remote.Row) bool {
	return r.Latest() != nil && (r.Info.CPUTemp > 0 || r.Info.GPUTemp > 0 || r.Info.MemoryTemp > 0)
}

func batteryTemperature(r remote.Row) string {
	if r.Latest() == nil || r.Info.BatteryTemp == nil {
		return ""
	}
	return fmt.Sprintf("%s %.1f °C", locales.DeviceBattery(), *r.Info.BatteryTemp)
}

func temperatureCaption(text func() string) {
	ui.Show(func() bool { return text() != "" }, func() {
		ui.Text(text).Style(stNumMuted, s.FontSize(11), s.SingleLine(true))
	})
}

// Reserve a matching baseline for the other columns when a sensor is missing.
func componentCaption(current func() remote.Row, kind domain.ResourceMask, visible func() bool) {
	ui.Show(visible, func() {
		ui.Text(func() string { return componentTemperature(current(), kind) }).Style(stNumMuted, s.FontSize(11), s.Height(14), s.SingleLine(true))
	})
}

func componentTemperature(r remote.Row, kind domain.ResourceMask) string {
	if r.Latest() == nil {
		return ""
	}
	return componentLabel(r.Info, kind)
}

func componentLabel(info remote.DeviceInfo, kind domain.ResourceMask) string {
	var t float64
	switch kind {
	case domain.CPU:
		t = info.CPUTemp
	case domain.GPU:
		t = info.GPUTemp
	case domain.Memory:
		t = info.MemoryTemp
	}
	if t <= 0 {
		return ""
	}
	return fmt.Sprintf("%.0f °C", t)
}
