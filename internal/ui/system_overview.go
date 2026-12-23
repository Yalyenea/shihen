package ui

import (
	"fmt"
	"math/bits"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func sysViewOverview(st *appState, off domain.ResourceMask) {
	size := ui.Current().Size()
	compact := narrowWindow()
	enabled := domain.SystemMetrics &^ off
	usage := enabled & (domain.CPU | domain.Memory | domain.GPU)
	rates := enabled & (domain.Disk | domain.Network)
	height := s.Dynamic(func() s.Attr {
		h := size.Get().Height
		if usage == 0 || rates == 0 {
			return s.Height(min(320, max(120, h-320)))
		}
		return s.Height(min(220, max(72, (h-386)/2)))
	})
	latest := func() *domain.SystemPoint { return latestSystem(st.snap.Get()) }
	row := func(mask domain.ResourceMask, body func()) {
		if mask == 0 {
			return
		}
		ui.Box().Style(s.Width(s.Fill), s.Margin(0, -8, 0, -8), s.Columns(s.Repeat(bits.OnesCount16(uint16(mask)), s.Fr(1))), s.Gap(16), s.When(compact, s.Gap(2))).Children(body)
	}
	panel := func(name, tab string, value func() string, body func()) {
		ui.Column().Style(s.Width(s.Fill), s.MinWidth(0), s.Padding(8), s.Gap(10), s.Radius(10),
			s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).Label(locales.SystemResource(name)).
			OnClick(func() { st.openLiveSystem(tab) }).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Baseline), s.Justify(s.SpaceBetween), s.Gap(4)).Children(func() {
				ui.Text(name).Style(stSecTitle, s.When(compact, s.FontSize(13)))
				v := ui.Text(value).Style(stKPIVal, s.FontSize(21), s.When(compact, s.FontSize(16)))
				switch tab {
				case SysTabNet:
					v.Tooltip(locales.TrafficSum())
				case SysTabDisk:
					v.Tooltip(locales.DiskSum())
				}
			})
			body()
		})
	}
	percent := func(name, tab, curve string, line liveSeries, detail func(*domain.SystemPoint) string) {
		panel(name, tab, func() string { return fmtPct(line.value(latest())) }, func() {
			livePlot{height: height, fixedMax: 100, grid: true}.draw(st.snap, curve, line)
			ui.Text(func() string {
				if pt := latest(); pt != nil {
					return detail(pt)
				}
				return "—"
			}).Style(stMuted, s.SingleLine(true), s.When(compact, s.FontSize(11)))
		})
	}
	activity := func(name, tab, curve, first, second string, a, b liveSeries) {
		panel(name, tab, func() string {
			pt := latest()
			if pt == nil {
				return "—"
			}
			v, w := a.value(pt), b.value(pt)
			if v == nil || w == nil {
				return "—"
			}
			return fmtRateBPS(new(*v + *w))
		}, func() {
			livePlot{height: height, grid: true}.draw(st.snap, curve, a, b)
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Wrap(true), s.GapX(20), s.GapY(4), s.When(compact, s.GapX(10))).Children(func() {
				legend := func(label string, line liveSeries) {
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						curveLegendDot(label, line.color)
						ui.Text(func() string {
							if pt := latest(); pt != nil {
								return fmtRateBPS(line.value(pt))
							}
							return "—"
						}).Style(stNum, s.When(compact, s.FontSize(11)))
					})
				}
				legend(first, a)
				legend(second, b)
			})
		})
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(20), s.When(compact, s.Gap(10))).Children(func() {
		row(usage, func() {
			if usage&domain.CPU != 0 {
				percent("CPU", SysTabCompute, locales.CpuCurve(), cpuUsage, func(pt *domain.SystemPoint) string {
					var parts []string
					if pt.CPUCores > 0 {
						parts = append(parts, fmt.Sprintf(locales.CpuCoreCount(), pt.CPUCores))
					}
					if pt.Load1 != nil {
						parts = append(parts, fmt.Sprintf(locales.CpuLoad(), *pt.Load1))
					}
					return strings.Join(parts, " · ")
				})
			}
			if usage&domain.Memory != 0 {
				percent(locales.Memory(), SysTabMem, locales.MemoryCurve(), ramUsage, func(pt *domain.SystemPoint) string {
					if pt.MemUsed == nil || pt.MemTotal == nil {
						return "—"
					}
					return fmtBytes(*pt.MemUsed) + " / " + fmtBytes(*pt.MemTotal)
				})
			}
			if usage&domain.GPU != 0 {
				percent("GPU", SysTabCompute, locales.GpuCurve(), gpuUsage, func(pt *domain.SystemPoint) string {
					if pt.GPUMemUsed == nil {
						return ""
					}
					return fmt.Sprintf(locales.VideoMemory(), fmtBytes(*pt.GPUMemUsed))
				})
			}
		})
		row(rates, func() {
			if rates&domain.Disk != 0 {
				activity(locales.DiskIO(), SysTabDisk, locales.DiskCurve(), locales.Read(), locales.Write(), diskRead, diskWrite)
			}
			if rates&domain.Network != 0 {
				activity(locales.Network(), SysTabNet, locales.NetCurve(), locales.Download(), locales.Upload(), netDown, netUp)
			}
		})
		row(enabled&(domain.Power|domain.Thermal|domain.Disk), func() {
			status := func(name, tab string, reading func(*domain.SystemPoint) string) {
				ui.Column().Style(s.MinWidth(0), s.Padding(8), s.Gap(4), s.Radius(8), s.Cursor(s.CursorPointer), s.Hover(s.Background(colHover))).
					Label(locales.SystemResource(name)).OnClick(func() { st.openLiveSystem(tab) }).Children(func() {
					ui.Text(name).Style(stMicroLabel)
					ui.Text(func() string {
						if pt := latest(); pt != nil {
							return reading(pt)
						}
						return "—"
					}).Style(stNum, s.SingleLine(true), s.When(compact, s.FontSize(12)))
				})
			}
			if enabled&domain.Power != 0 {
				status(locales.Power(), SysTabCompute, fmtPowerBrief)
			}
			if enabled&domain.Thermal != 0 {
				status(locales.ThermalState(), SysTabCompute, thermalLabel)
			}
			if enabled&domain.Disk != 0 {
				status(locales.DiskFree(), SysTabDisk, func(pt *domain.SystemPoint) string {
					if pt.DiskUsed == nil || pt.DiskTotal == nil || *pt.DiskUsed > *pt.DiskTotal {
						return "—"
					}
					return fmtDiskBytes(*pt.DiskTotal - *pt.DiskUsed)
				})
			}
		})
	})
}
