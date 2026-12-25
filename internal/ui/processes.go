package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func processToggle(open *ui.Set[string], a domain.AppResource) {
	label := func() string {
		if open.Has(a.AppID) {
			return locales.ProcCollapse(a.Name)
		}
		return locales.ProcExpand(a.Name)
	}
	ui.Box().Style(s.Width(20), s.Height(20), s.NoShrink(true), s.Radius(5), s.Align(s.Center), s.Justify(s.Center), s.Cursor(s.CursorPointer), s.TextColor(colMuted), s.Hover(s.TextColor(colInk), s.Background(colHover))).Label(label).Tooltip(label).OnClick(func() {
		open.Toggle(a.AppID)
	}).Children(func() {
		ui.Show(func() bool { return open.Has(a.AppID) }, func() { ui.Icon(icoChevronDown).Style(stChevron) }, func() { ui.Icon(icoChevronRight).Style(stChevron) })
	})
}

func processDetails(open *ui.Set[string], a domain.AppResource, cols s.Attr, metric, off domain.ResourceMask, totalRAM int64) {
	if a.Processes == nil {
		return
	}
	ui.Show(func() bool { return open.Has(a.AppID) }, func() {
		list := make([]*domain.ProcessResource, 0, a.Procs)
		for p := a.Processes; p != nil; p = p.Next {
			list = append(list, p)
		}
		// A stable order keeps the PID under the pointer as rates change.
		slices.SortFunc(list, func(x, y *domain.ProcessResource) int { return cmp.Compare(x.PID, y.PID) })
		gap := float32(12)
		if metric == domain.CPU || metric == domain.GPU {
			gap = 14
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(3, 0), s.Radius(8), s.Background(colInk.Alpha(.03))).Children(func() {
			for _, p := range list {
				ui.Box().Style(s.Width(s.Fill), cols, s.Gap(gap), s.Align(s.Center), s.Padding(6, 10)).Children(func() {
					tip := p.Name
					if p.ParentPID > 0 {
						tip += " · " + locales.ProcParent(strconv.Itoa(int(p.ParentPID)))
					}
					ui.Text(p.Name).Style(stMuted, s.SingleLine(true), s.Padding(0, 0, 0, 22)).Tooltip(tip)
					ui.Text("PID "+strconv.Itoa(int(p.PID))).Style(stSubtle, s.NoWrap(true))
					processMetrics(p, metric, off, totalRAM)
				})
			}
		})
	})
}

func processMetrics(p *domain.ProcessResource, metric, off domain.ResourceMask, totalRAM int64) {
	text := func(v string) { ui.Text(v).Style(stNumMuted, s.TextAlign(s.End)) }
	if p.Omitted&metric != 0 && metric != domain.CPU && metric != domain.GPU {
		text("—")
		text("—")
		if metric != domain.Memory {
			text("—")
		}
		return
	}
	switch metric {
	case domain.CPU, domain.GPU:
		if off&domain.CPU == 0 {
			text(appComputePct(p.CPUPct, p.Omitted&domain.CPU))
		}
		if off&domain.GPU == 0 {
			text(appComputePct(p.GPUPct, p.Omitted&domain.GPU))
		}
	case domain.Memory:
		mem := fmtBytes(p.MemBytes)
		if p.IncludesRSS {
			mem += " RSS"
		}
		text(mem)
		if totalRAM > 0 {
			text(fmt.Sprintf("%.1f%%", float64(p.MemBytes)*100/float64(totalRAM)))
		} else {
			text("—")
		}
	case domain.Disk:
		rate := p.DiskReadBPS + p.DiskWriteBPS
		text(fmtRateBPS(&rate))
		text(fmtBytes(p.DiskReadTotal))
		text(fmtBytes(p.DiskWriteTotal))
	case domain.Network:
		rate := p.NetRxBPS + p.NetTxBPS
		text(fmtRateBPS(&rate))
		text(fmtBytes(p.NetRxTotal))
		text(fmtBytes(p.NetTxTotal))
	}
}
