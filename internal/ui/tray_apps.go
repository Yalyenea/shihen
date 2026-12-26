package ui

import (
	"cmp"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"
)

type resourceMetric struct {
	kind        domain.ResourceMask
	label, hint string
	value       func(domain.AppResource) float64
	format      func(float64) string
}

func appResourceKinds() domain.ResourceMask {
	if runtime.GOOS == "darwin" {
		return domain.AppMetrics
	}
	return domain.AppMetrics &^ domain.Network
}

func (cfg TrayConfig) trayMetrics(off domain.ResourceMask) []resourceMetric {
	if off&domain.ActivityMonitor != 0 {
		return nil
	}
	list := []resourceMetric{
		{domain.CPU, "CPU", locales.CoreUsage(), func(a domain.AppResource) float64 { return a.CPUPct }, appPercent},
		{domain.Memory, locales.ShortMemory(), locales.MemoryNow(), func(a domain.AppResource) float64 { return float64(a.MemBytes) }, func(v float64) string { return fmtBytes(int64(v)) }},
		{domain.GPU, "GPU", locales.GpuNow(), func(a domain.AppResource) float64 { return a.GPUPct }, appPercent},
		{domain.Network, locales.ShortNetwork(), locales.TrafficSum(), func(a domain.AppResource) float64 { return a.NetRxBPS + a.NetTxBPS }, appRate},
		{domain.Disk, locales.Disk(), locales.DiskSum(), func(a domain.AppResource) float64 { return a.DiskReadBPS + a.DiskWriteBPS }, appRate},
	}
	available := appResourceKinds() &^ off
	list = slices.DeleteFunc(list, func(m resourceMetric) bool { return available&m.kind == 0 })
	if cfg.Order.valid() {
		slices.SortFunc(list, func(x, y resourceMetric) int {
			return slices.Index(cfg.Order[:], x.kind) - slices.Index(cfg.Order[:], y.kind)
		})
	}
	return list
}

func (cfg TrayConfig) rankIndex(metrics []resourceMetric) int {
	return max(0, slices.IndexFunc(metrics, func(m resourceMetric) bool { return m.kind == cfg.RankBy }))
}

func appPercent(v float64) string {
	if v > 0 && v < 0.1 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", v)
}

func appRate(v float64) string { return fmtRateBPS(&v) }

func (m resourceMetric) compare(x, y domain.AppResource) int {
	return cmp.Or(cmp.Compare(m.value(y), m.value(x)), cmp.Compare(x.Name, y.Name), cmp.Compare(x.AppID, y.AppID))
}

func (m resourceMetric) top(apps []domain.AppResource, limit int) []domain.AppResource {
	// Keep only the small visible prefix. Snapshots are shared with the main window.
	top := make([]domain.AppResource, 0, limit+1)
	for _, a := range apps {
		if a.Omitted&m.kind != 0 || !(m.value(a) > 0) {
			continue
		}
		i, _ := slices.BinarySearchFunc(top, a, m.compare)
		if i < limit {
			top = slices.Insert(top, i, a)
			if len(top) > limit {
				top = top[:limit]
			}
		}
	}
	return top
}

func writeWarning(snap *domain.Snapshot) string {
	if snap != nil {
		for _, s := range snap.Status {
			if s.Source == "storage" && s.Capability == "write" && s.State == domain.Error {
				msg := locales.WriteRetry()
				if snap.LastCommitMS > 0 {
					msg += " · " + fmt.Sprintf(locales.LastSaved(), time.UnixMilli(snap.LastCommitMS).Format("01/02 15:04:05"))
				}
				return msg
			}
		}
	}
	return ""
}

func trayDetail(pt *domain.SystemPoint, kind domain.ResourceMask) string {
	if pt == nil {
		return ""
	}
	switch kind {
	case domain.CPU:
		if pt.CPUPct != nil && pt.CPUCores > 0 {
			cores := *pt.CPUPct * float64(pt.CPUCores) / 100
			return fmt.Sprintf("%.1f / %s", cores, fmt.Sprintf(locales.CpuCoreCount(), pt.CPUCores))
		}
	case domain.Memory:
		if pt.MemUsed != nil && pt.MemTotal != nil && *pt.MemTotal > 0 {
			used, total := fmtBytes(*pt.MemUsed), fmtBytes(*pt.MemTotal)
			value, unit, _ := strings.Cut(total, " ")
			return strings.TrimSuffix(used, " "+unit) + " / " + strings.TrimSuffix(value, ".0") + " " + unit
		}
	case domain.GPU:
		if pt.GPUMemUsed != nil {
			return fmt.Sprintf(locales.VideoMemory(), fmtBytes(*pt.GPUMemUsed))
		}
	}
	return ""
}

func TrayTooltip(appName string, snap *domain.Snapshot, off domain.ResourceMask, cfg TrayConfig) string {
	if snap == nil {
		return appName
	}
	var b strings.Builder
	b.WriteString(appName)
	if msg := writeWarning(snap); msg != "" {
		b.WriteString("\n" + msg + "\n")
	}
	if cfg.overview != nil {
		metrics := quickDeviceMetrics(cfg)
		for _, row := range cfg.overview.Rows {
			if !cfg.includesDevice(row) {
				continue
			}
			fmt.Fprintf(&b, "\n%s  ", deviceName(row))
			if p := row.Latest(); p != nil {
				for i, m := range metrics {
					if i > 0 {
						b.WriteString("   ")
					}
					if m.value == domain.Network || m.value == domain.Disk {
						fmt.Fprintf(&b, "%s %s %s", m.label, quickDeviceRate(p, m.value, false), quickDeviceRate(p, m.value, true))
					} else {
						fmt.Fprintf(&b, "%s %s", m.label, fmtShortPct(comparisonValue(p, m.value)))
					}
				}
			} else {
				b.WriteString(deviceStatus(row))
			}
		}
		return b.String()
	}
	pt := latestSystem(snap)
	if pt != nil {
		reading := func(kind domain.ResourceMask, label, pct string) {
			fmt.Fprintf(&b, "\n%s %s", label, pct)
			if detail := trayDetail(pt, kind); detail != "" {
				fmt.Fprintf(&b, "  ·  %s", detail)
			}
		}
		for _, kind := range cfg.order() {
			if off&kind != 0 {
				continue
			}
			switch kind {
			case domain.CPU:
				reading(domain.CPU, "CPU", fmtPct(pt.CPUPct))
			case domain.Memory:
				reading(domain.Memory, locales.Memory(), fmtShortPct(ptMemPct(pt)))
			case domain.GPU:
				reading(domain.GPU, "GPU", fmtPct(pt.GPUPct))
			case domain.Network:
				fmt.Fprintf(&b, "\n%s %s   %s %s", locales.Download(), fmtRateBPS(pt.RxBPS), locales.Upload(), fmtRateBPS(pt.TxBPS))
			case domain.Disk:
				fmt.Fprintf(&b, "\n%s %s   %s %s", locales.Read(), fmtRateBPS(pt.ReadBPS), locales.Write(), fmtRateBPS(pt.WriteBPS))
			}
		}
	}
	for _, m := range cfg.trayMetrics(off) {
		if m.kind != domain.CPU && m.kind != domain.Memory {
			continue
		}
		apps := m.top(snap.LiveApps, 3)
		if len(apps) == 0 {
			continue
		}
		fmt.Fprintf(&b, locales.TrayUsage(), m.label)
		if m.label == "CPU" {
			b.WriteString(locales.OneCore())
		}
		for _, a := range apps {
			fmt.Fprintf(&b, "\n%s   %s", a.Name, m.format(m.value(a)))
		}
	}
	return b.String()
}
