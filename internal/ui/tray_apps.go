package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"
)

type resourceMetric struct {
	label, hint string
	value       func(domain.AppResource) float64
	format      func(float64) string
}

func trayMetrics() []resourceMetric {
	return []resourceMetric{
		{"CPU", locales.CoreUsage(), func(a domain.AppResource) float64 { return a.CPUPct }, appPercent},
		{locales.ShortMemory(), locales.MemoryNow(), func(a domain.AppResource) float64 { return float64(a.MemBytes) }, func(v float64) string { return fmtBytes(int64(v)) }},
		{"GPU", locales.GpuNow(), func(a domain.AppResource) float64 { return a.GPUPct }, appPercent},
		{locales.ShortNetwork(), locales.TrafficSum(), func(a domain.AppResource) float64 { return a.NetRxBPS + a.NetTxBPS }, appRate},
		{locales.Disk(), locales.DiskSum(), func(a domain.AppResource) float64 { return a.DiskReadBPS + a.DiskWriteBPS }, appRate},
	}
}

func appPercent(v float64) string {
	if v > 0 && v < 0.1 {
		return "<0.1%"
	}
	return fmt.Sprintf("%.1f%%", v)
}

func appRate(v float64) string { return fmtRateBPS(&v) }

func (m resourceMetric) top(apps []domain.AppResource, limit int) []domain.AppResource {
	// Keep only the small visible prefix. Snapshots are shared with the main window.
	top := make([]domain.AppResource, 0, limit+1)
	for _, a := range apps {
		if !(m.value(a) > 0) {
			continue
		}
		i, _ := slices.BinarySearchFunc(top, a, func(x, y domain.AppResource) int {
			return cmp.Or(cmp.Compare(m.value(y), m.value(x)), cmp.Compare(x.Name, y.Name), cmp.Compare(x.AppID, y.AppID))
		})
		if i < limit {
			top = slices.Insert(top, i, a)
			if len(top) > limit {
				top = top[:limit]
			}
		}
	}
	return top
}

func TrayTooltip(appName string, snap *domain.Snapshot) string {
	if snap == nil {
		return appName
	}
	var b strings.Builder
	b.WriteString(appName)
	pt := latestSystem(snap)
	if pt != nil {
		fmt.Fprintf(&b, locales.TraySummary(), fmtPct(pt.CPUPct), fmtShortPct(ptMemPct(pt)), fmtPct(pt.GPUPct), fmtRateBPS(pt.RxBPS), fmtRateBPS(pt.TxBPS), fmtRateBPS(pt.ReadBPS), fmtRateBPS(pt.WriteBPS))
	}
	for _, m := range trayMetrics()[:2] {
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
