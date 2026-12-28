package ui

import (
	"fmt"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const resourceIndent = 20

func disclosureIcon(open bool) {
	icon := icoChevronRight
	if open {
		icon = icoChevronDown
	}
	ui.Icon(icon).Style(stChevron, s.TextColor(colMuted))
}

func resourceDisclosure[T ui.StringValue](label T, count int, expanded *ui.Signal[bool]) ui.Element {
	return ui.Row().Style(s.Align(s.Center), s.MinHeight(30), s.Gap(8), s.Cursor(s.CursorPointer), s.TextColor(colMuted), s.Hover(s.TextColor(colAccent))).Role(ui.RoleButton).Focusable().Label(label).OnClick(func() { expanded.Set(!expanded.Peek()) }).Children(func() {
		ui.Show(expanded, func() { disclosureIcon(true) }, func() { disclosureIcon(false) })
		ui.Text(label).Style(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
		if count > 0 {
			ui.Text(strconv.Itoa(count)).Style(stNumMuted, s.TextColor(colSubtle))
		}
	})
}

// Both the live page and device inspector use the same time axis. CPU is a
// share of the whole machine, while the agent memory line is in bytes.
func resourcePlots(st *appState, snap *ui.Signal[*domain.Snapshot], metric *ui.Signal[domain.ResourceMask], agent bool, off domain.ResourceMask) {
	width := settingsWidth(st)
	compact := func() bool { return width() < 740 }
	size := ui.Current().Size()
	plot := livePlot{grid: true, height: s.Dynamic(func() s.Attr {
		h := max(float32(58), min(108, (size.Get().Height-400)*.31))
		if compact() {
			h = min(h, 74)
		}
		return s.Height(h)
	})}
	if agent {
		plot.read = func(f *domain.Snapshot) []domain.SystemPoint { return f.Agents.Recent }
	}
	latest := func() *domain.SystemPoint {
		f := snap.Get()
		if f == nil {
			return nil
		}
		if !agent {
			return latestSystem(f)
		}
		if n := len(f.Agents.Recent); n > 0 {
			return &f.Agents.Recent[n-1]
		}
		return nil
	}
	st.section().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(32), s.When(compact, s.Gap(20))).Children(func() {
			for _, kind := range []domain.ResourceMask{domain.CPU, domain.Memory} {
				if off&kind != 0 {
					continue
				}
				label, curve, icon, line := "CPU", locales.CpuTrend(), icoChip, cpuUsage
				plot.fixedMax = 100
				if kind == domain.Memory {
					label, curve, icon, line = locales.Memory(), locales.MemoryTrend(), icoRAM, ramUsage
					if agent {
						plot.fixedMax = 0
						line.value = func(p *domain.SystemPoint) *float64 {
							if p == nil || p.MemUsed == nil {
								return nil
							}
							return new(float64(*p.MemUsed))
						}
					}
				}
				title := locales.AgentLive() + " · " + label
				if !agent {
					title = locales.RemoteUsage() + " · " + label
				}
				hover := ui.NewSignal(false)
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(7), s.Cursor(s.CursorPointer)).
					Role(ui.RoleButton).Focusable().Label(title).OnHover(hover.Set).OnClick(func() { metric.Set(kind) }).Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Icon(icon).Style(s.Width(16), s.Height(16), s.TextColor(line.color))
						caption := ui.Text(label).Style(stMicroLabel, s.When(hover.Get, s.TextColor(line.color)))
						if kind == domain.CPU {
							caption.Tooltip(locales.AgentCPUHint() + " · " + locales.LiveWindow())
						} else {
							caption.Tooltip(locales.LiveWindow())
						}
						ui.Spacer()
						ui.Text(func() string {
							p := latest()
							if kind == domain.CPU {
								return fmtPct(ptCPU(p))
							}
							if !agent {
								return fmtPct(ptMemPct(p))
							}
							if p == nil || p.MemUsed == nil {
								return "—"
							}
							return fmtBinarySize(*p.MemUsed)
						}).Style(stKPIVal, s.FontSize(23), s.When(compact, s.FontSize(19)))
					})
					plot.draw(snap, curve, line)
					if !agent {
						ui.Text(func() string {
							p := latest()
							if p == nil {
								return "—"
							}
							if kind == domain.CPU && p.CPUCores > 0 {
								return fmt.Sprintf(locales.CpuCoreCount(), p.CPUCores)
							}
							if kind == domain.Memory && p.MemUsed != nil && p.MemTotal != nil {
								return fmtBinarySize(*p.MemUsed) + " / " + fmtBinarySize(*p.MemTotal)
							}
							return "—"
						}).Style(stNumMuted, s.SingleLine(true), s.When(compact, s.FontSize(11)))
					}
				})
			}
		})
	})
}

func resourceSortHeaders(metric *ui.Signal[domain.ResourceMask], available domain.ResourceMask) {
	if available&domain.CPU != 0 {
		resourceSortHeader("CPU", domain.CPU, metric)
	}
	if available&domain.Memory != 0 {
		resourceSortHeader(locales.Memory(), domain.Memory, metric)
	}
}

func resourceMore(count int, expanded *ui.Signal[bool]) {
	label := func() string {
		if expanded.Get() {
			return locales.Collapse()
		}
		return locales.ShowAll()
	}
	resourceDisclosure(label, count, expanded)
}

func resourceSortHeader(label string, kind domain.ResourceMask, metric *ui.Signal[domain.ResourceMask]) {
	selected := func() bool { return metric.Get() == kind }
	ui.Row().Style(stMicroLabel, s.Gap(4), s.Justify(s.End), s.Align(s.Center), s.MinHeight(28), s.Cursor(s.CursorPointer),
		s.When(selected, s.TextColor(colInk), s.FontWeight(s.Semibold)), s.Hover(s.TextColor(colAccent))).
		Role(ui.RoleButton).Focusable().Label(locales.SortBy(label)).OnClick(func() { metric.Set(kind) }).Children(func() {
		ui.Show(selected, func() { ui.Icon(icoChevronDown).Style(stChevron, s.Width(10), s.Height(10)) })
		text := ui.Text(label).Style(s.SingleLine(true))
		if kind == domain.CPU {
			text.Tooltip(locales.AgentCPUHint())
		}
	})
}
