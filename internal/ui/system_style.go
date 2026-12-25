package ui

import (
	"fmt"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func systemGlyph(d string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="` + d + `"/></svg>`))
}

var (
	icoChip        = systemGlyph("M7 5H17Q19 5 19 7V17Q19 19 17 19H7Q5 19 5 17V7Q5 5 7 5Z M9 9H15V15H9Z M9 2V5M15 2V5M9 19V22M15 19V22M2 9H5M2 15H5M19 9H22M19 15H22")
	icoRAM         = systemGlyph("M2 6H22V17H2Z M6 10V13M10 10V13M14 10V13M18 10V13 M6 17V20M10 17V20M14 17V20M18 17V20")
	icoDrive       = systemGlyph("M2 14L5.5 5H18.5L22 14V18Q22 20 20 20H4Q2 20 2 18Z M2 14H22 M6 17H7M10 17H11")
	icoNetwork     = systemGlyph("M2 8Q12 -1 22 8M5.5 12Q12 6 18.5 12M9 16Q12 13 15 16M12 20H12.01")
	icoGPU         = systemGlyph("M3 5H21V17H3Z M8 21H16M12 17V21 M7 13L10 10L13 12L17 8")
	icoThermometer = systemGlyph("M9 14V5A3 3 0 0 1 15 5V14A5 5 0 1 1 9 14Z M12 9V18M19 6H21M19 10H20")
	icoPower       = systemGlyph("M3 6H19V18H3Z M22 10V14 M12 8L9 12H13L10 16")
	icoFolder      = systemGlyph("M2 6Q2 4 4 4H9L12 7H20Q22 7 22 9V18Q22 20 20 20H4Q2 20 2 18Z M2 10H22")
	icoRefresh     = systemGlyph("M20 10A8.5 8.5 0 1 0 19 17 M20 4V10H14")
	icoJump        = systemGlyph("M5 19L19 5M7 5H19V17")
	systemOnAccent = s.LightDark(s.Hex("#ffffff"), s.Hex("#292139"))
)

func (st *appState) watchTemperatures(off domain.ResourceMask, active func() string) {
	readings := ui.NewSignal(domain.Temperatures{})
	st.temperatures = readings
	read := st.host.Temperatures
	if read == nil || off&domain.Thermal != 0 || (domain.CPU|domain.GPU|domain.Memory)&^off == 0 {
		return
	}
	focused := ui.Current().WindowActive()
	ui.DynamicOn(func() domain.ResourceMask {
		if !focused.Get() {
			return 0
		}
		switch active() {
		case SysTabOverview:
			return (domain.Memory | domain.CPU | domain.GPU) &^ off
		case SysTabCompute:
			if st.sysMode.Get() == SysModeLive {
				return (domain.CPU | domain.GPU) &^ off
			}
		case SysTabMem:
			if st.sysMode.Get() == SysModeLive {
				return domain.Memory &^ off
			}
		}
		return 0
	}, func(enabled domain.ResourceMask) {
		if enabled == 0 {
			return
		}
		done := make(chan struct{})
		ui.OnCleanup(func() { close(done) })
		go func() {
			// Only poll while these readings are on screen. A slow sensor cannot
			// delay the regular collector or queue up a second request.
			tick := time.NewTicker(5 * time.Second)
			defer tick.Stop()
			for {
				v := read(off | ((domain.CPU | domain.GPU | domain.Memory) &^ enabled))
				st.post(func() {
					select {
					case <-done:
						return
					default:
						readings.Set(v)
					}
				})
				if v == (domain.Temperatures{}) {
					return
				}
				select {
				case <-done:
					return
				case <-tick.C:
				}
			}
		}()
	})
}

func (st *appState) temperature(name string) {
	value := func() float64 {
		t := st.temperatures.Get()
		if name != "CPU" && name != "GPU" {
			return t.Memory
		}
		if name == "CPU" {
			return t.CPU
		}
		return t.GPU
	}
	ui.Show(func() bool { return value() > 0 }, func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(3), s.TextColor(colMuted)).Tooltip(func() string {
			tip := fmt.Sprintf(locales.SensorTemperature(), name)
			if key := st.temperatures.Get().MemorySensor; name == locales.Memory() && key != "" {
				tip += " · " + key
			}
			return tip
		}).Children(func() {
			ui.Icon(icoThermometer).Style(s.Width(14), s.Height(14))
			ui.Text(func() string { return fmt.Sprintf("%.0f °C", value()) }).Style(stNumMuted)
		})
	})
}

func (st *appState) chipKPI(name string, read func(*domain.SystemPoint) *float64) {
	st.section().Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(10)).Children(func() {
			ui.Text(name).Style(stMicroLabel)
			st.temperature(name)
		})
		ui.Text(func() string { return fmtPct(read(latestSystem(st.snap.Get()))) }).Style(stKPIVal)
	})
}
