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
	drawSystemOverview(st, st.snap, off, true)
}

func drawSystemOverview(st *appState, snap *ui.Signal[*domain.Snapshot], off domain.ResourceMask, linked bool) {
	size := ui.Current().Size()
	compact := narrowWindow()
	enabled := domain.SystemMetrics &^ off
	usage := enabled & (domain.CPU | domain.Memory | domain.GPU)
	rates := enabled & (domain.Disk | domain.Network)
	height := s.Dynamic(func() s.Attr {
		h := size.Get().Height
		if !linked {
			return s.Height(min(168, max(48, (h-566)/2)))
		}
		if usage == 0 || rates == 0 {
			return s.Height(min(320, max(120, h-310)))
		}
		reserved := float32(440)
		if compact() {
			reserved = 376
		}
		return s.Height(min(268, max(50, (h-reserved)/2)))
	})
	latest := func() *domain.SystemPoint { return latestSystem(snap.Get()) }
	row := func(mask domain.ResourceMask, body func()) {
		if mask == 0 {
			return
		}
		strip := ui.Box().Style(s.Width(s.Fill), s.Columns(s.Repeat(bits.OnesCount16(uint16(mask)), s.Fr(1))), s.Gap(36), s.When(compact, s.Gap(16))).Children(body)
		if !linked {
			// A Quick View destination can arrive before the first reading.
			id := st.deviceID.Peek()
			ui.Watch(st.deviceJump.Get, func(target, _ Destination) {
				if target.DeviceID == id && target.Metric&mask != 0 {
					strip.ScrollIntoView(ui.ScrollIntoViewOptions{Align: s.Center})
					st.deviceJump.Set(Destination{})
				}
			})
		}
	}
	resource := func(name, tab string, icon *ui.SVG, color s.Color, value func() string, body func()) {
		hover := ui.NewSignal(false)
		section := st.section().Style(s.Width(s.Fill), s.MinWidth(0), s.Gap(10), s.When(compact, s.Gap(6))).Label(locales.SystemResource(name))
		if linked {
			section.Style(s.Cursor(s.CursorPointer)).OnHover(hover.Set).OnClick(func() { st.openLiveSystem(tab) })
		} else {
			section.Style(s.Gap(5))
		}
		section.Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(7)).Children(func() {
				ui.Icon(icon).Style(s.Width(18), s.Height(18), s.TextColor(color), s.When(compact, s.Width(15), s.Height(15)))
				ui.Text(name).Style(stSecTitle, s.FontSize(14), s.When(hover.Get, s.TextColor(color)), s.When(compact, s.FontSize(12)))
				ui.Spacer()
				if linked && (tab == SysTabCompute || tab == SysTabMem) {
					st.temperature(name)
				}
				if !linked && (tab == SysTabCompute || tab == SysTabMem) {
					kind := domain.CPU
					if tab == SysTabMem {
						kind = domain.Memory
					} else if name == "GPU" {
						kind = domain.GPU
					}
					temperatureCaption(func() string { return componentTemperature(st.previewRow(st.deviceID.Get()), kind) })
				}
				ui.Show(func() bool { return linked && !compact() }, func() {
					ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colSubtle), s.When(hover.Get, s.TextColor(color)))
				})
			})
			v := ui.Text(value).Style(stKPIVal, s.FontSize(28), s.When(!linked, s.FontSize(22)), s.When(compact, s.FontSize(20)))
			switch tab {
			case SysTabNet:
				v.Tooltip(locales.TrafficSum())
			case SysTabDisk:
				v.Tooltip(locales.DiskSum())
			}
			body()
		})
	}
	percent := func(name, tab, curve string, line liveSeries, detail func(*domain.SystemPoint) string) {
		icon := icoChip
		if name == "GPU" {
			icon = icoGPU
		} else if tab == SysTabMem {
			icon = icoRAM
		}
		resource(name, tab, icon, line.color, func() string { return fmtPct(line.value(latest())) }, func() {
			livePlot{height: height, fixedMax: 100, grid: true}.draw(snap, curve, line)
			ui.Text(func() string {
				if pt := latest(); pt != nil {
					return detail(pt)
				}
				return "—"
			}).Style(stMuted, s.SingleLine(true), s.When(compact, s.FontSize(11)))
		})
	}
	activity := func(name, tab, curve, first, second string, a, b liveSeries) {
		icon := icoNetwork
		if tab == SysTabDisk {
			icon = icoDrive
		}
		resource(name, tab, icon, a.color, func() string {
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
			livePlot{height: height, grid: true}.draw(snap, curve, a, b)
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

	ui.Column().Style(s.Width(s.Fill), s.Gap(32), s.When(compact, s.Gap(22)), s.When(!linked, s.Gap(20))).Children(func() {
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
		if !linked {
			return
		}
		row(enabled&(domain.Power|domain.Thermal|domain.Disk), func() {
			status := func(name, tab string, icon *ui.SVG, reading func(*domain.SystemPoint) string) {
				hover := ui.NewSignal(false)
				st.shoot.target(ui.Row()).Style(s.MinWidth(0), s.Align(s.Center), s.Gap(10), s.When(compact, s.Gap(5)), s.Cursor(s.CursorPointer)).OnHover(hover.Set).
					Label(locales.SystemResource(name)).OnClick(func() { st.openLiveSystem(tab) }).Children(func() {
					ui.Icon(icon).Style(s.Width(19), s.Height(19), s.TextColor(colAccent), s.When(compact, s.Height(15), s.Width(15)))
					ui.Column().Style(s.MinWidth(0), s.Grow(1), s.Gap(3)).Children(func() {
						ui.Text(name).Style(stMicroLabel, s.When(compact, s.FontSize(11)))
						ui.Text(func() string {
							if pt := latest(); pt != nil {
								return reading(pt)
							}
							return "—"
						}).Style(stNum, s.SingleLine(true), s.When(hover.Get, s.TextColor(colAccent)), s.When(compact, s.FontSize(12)))
					})
				})
			}
			if enabled&domain.Power != 0 {
				status(locales.Power(), SysTabCompute, icoPower, fmtPowerBrief)
			}
			if enabled&domain.Thermal != 0 {
				status(locales.ThermalState(), SysTabCompute, icoThermometer, thermalLabel)
			}
			if enabled&domain.Disk != 0 {
				status(locales.DiskFree(), SysTabDisk, icoDrive, func(pt *domain.SystemPoint) string {
					if pt.DiskUsed == nil || pt.DiskTotal == nil || *pt.DiskUsed > *pt.DiskTotal {
						return "—"
					}
					return fmtDiskBytes(*pt.DiskTotal - *pt.DiskUsed)
				})
			}
		})
	})
}
