package ui

import (
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func storageDelta(n int64) string {
	if n < 0 {
		return "−" + storageSize(-n)
	}
	if n > 0 {
		return "+" + storageSize(n)
	}
	return storageSize(0)
}

// Only compare complete, non-overlapping weeks of daily observations. The
// current partial day should never be extrapolated to a year.
func annualGrowth(days []domain.StorageReading) (low, high int64, ok bool) {
	if len(days) < 15 {
		return
	}
	end := len(days) - 1
	date, err := time.Parse(time.DateOnly, days[end].Day)
	if err != nil {
		return
	}
	var weeks int
	for i := end - 1; i >= 0; i-- {
		date = date.AddDate(0, 0, -1)
		if date.Format(time.DateOnly) != days[i].Day {
			break
		}
		if (end-i)%7 != 0 {
			continue
		}
		delta := days[i+7].Space.Used() - days[i].Space.Used()
		projected := max(0, delta) * 365 / 7
		if weeks == 0 || projected < low {
			low = projected
		}
		high = max(high, projected)
		weeks++
	}
	return low, high, weeks >= 2
}

func growthToday(stats *domain.DBStats) string {
	if stats == nil || len(stats.Growth) < 2 {
		return ""
	}
	n := len(stats.Growth)
	start, now := stats.Growth[n-2], stats.Growth[n-1]
	if start.Day != now.Day {
		return ""
	}
	return locales.GrowthToday() + "  " + storageDelta(now.Space.Used()-start.Space.Used())
}

func storageGrowth(st *appState) {
	ui.Dynamic(func() {
		stats := st.dbStats.Get()
		if stats == nil || len(stats.Growth) == 0 {
			return
		}
		all := stats.Growth
		samples, now := all[:len(all)-1], all[len(all)-1]
		if len(samples) == 0 {
			ui.Text(locales.GrowthFirst()).Style(stMuted)
			return
		}
		first := samples[0]
		if first.Day != now.Day {
			growthChart(all)
		}
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(locales.GrowthDetails()).Style(stMicroLabel)
			ui.Spacer()
			period := first.Day
			if first.Day != now.Day {
				period += " – " + now.Day
			}
			ui.Text(period).Style(stNumMuted)
		})
		before, after := storageParts(first.Space), storageParts(now.Space)
		for i, p := range after {
			if delta := p.bytes - before[i].bytes; delta != 0 {
				growthDetail(p.label, storageDelta(delta))
			}
		}
		change := now.Space.Used() - first.Space.Used()
		growthDetail(locales.GrowthUsed(), storageDelta(change))
		growthDetail(locales.GrowthFile(), storageDelta(change+now.Space.Free-first.Space.Free))
		note := func(body string) { ui.Text(body).Style(stMuted, s.Width(s.Fill), s.LineHeight(1.35)) }
		note(locales.GrowthScope())
		if first.HourlyBefore < now.HourlyBefore || first.DailyBefore < now.DailyBefore {
			note(locales.GrowthRollup())
		}
		low, high, ok := annualGrowth(samples)
		switch {
		case !ok || samples[len(samples)-1].Day != now.Day:
			note(locales.GrowthNeedData())
		case high == 0:
			note(locales.GrowthNoIncrease())
		default:
			estimate := fmtBytes(low)
			if upper := fmtBytes(high); estimate != upper {
				estimate += " – " + upper
			}
			growthDetail(locales.GrowthEstimate(), estimate)
			note(locales.GrowthMethod())
		}
	})
}

func growthDetail(label, value string) {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(6)).Children(func() {
		ui.Text(label).Style(stMuted, s.Grow(1))
		ui.Text(value).Style(stNum, s.FontSize(12))
	})
}

func growthChart(all []domain.StorageReading) {
	// Replace today's baseline only in the graph. The saved first reading
	// remains available for today's change and complete-week projections.
	byDay := make(map[string]domain.StorageSpace, len(all))
	for _, reading := range all {
		byDay[reading.Day] = reading.Space
	}
	today := time.UnixMilli(all[len(all)-1].MeasuredMS)
	var slots []domain.Bucket
	var used, free []barDatum
	for i := 1 - domain.StorageHistoryDays; i <= 0; i++ {
		start := domain.DayStart(today, i)
		key := start.Format(time.DateOnly)
		if key < all[0].Day {
			continue
		}
		v, ok := byDay[key]
		slots = append(slots, domain.Bucket{StartMS: start.UnixMilli(), EndMS: domain.DayStart(today, i+1).UnixMilli()})
		point := barDatum{Value: float64(v.Used()), HasData: ok}
		if prior, exists := byDay[domain.DayStart(today, i-1).Format(time.DateOnly)]; ok && exists {
			point.Tip = storageSize(v.Used()) + " · " + locales.GrowthChange() + " " + storageDelta(v.Used()-prior.Used())
		}
		used = append(used, point)
		free = append(free, barDatum{Value: float64(v.Free), HasData: ok})
	}
	trendChart(locales.GrowthChart(), slots, []trendLine{
		{name: locales.GrowthUsed(), color: colAccent, points: used},
		{name: locales.StorageFree(), color: colTeal, points: free},
	}, 0, func(v float64) string { return storageSize(int64(v)) })
}
