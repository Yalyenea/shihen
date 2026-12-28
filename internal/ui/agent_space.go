package ui

import (
	"cmp"
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"shihen/internal/diskinfo"
	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func agentFolders(st *appState) {
	if st.disabled()&domain.Disk != 0 {
		ui.Text(locales.NoMonitors()).Style(stInlineLink).Role(ui.RoleButton).Focusable().OnClick(func() { st.openSettings(settingsMonitor) })
		return
	}
	selected := ui.NewSignal("")
	all, trend := ui.NewSignal(false), ui.NewSignal(false)
	data := ui.NewMemoFunc(func() domain.AgentResources {
		d := agentData(st)
		return domain.AgentResources{Spaces: d.Spaces, Readings: d.Readings, Scanning: d.Scanning}
	}, func(a, b domain.AgentResources) bool {
		return a.Scanning == b.Scanning && slices.Equal(a.Spaces, b.Spaces) && len(a.Readings) == len(b.Readings) && (len(a.Readings) == 0 || &a.Readings[0] == &b.Readings[0])
	})
	sorted := ui.NewMemoFunc(func() []domain.AgentSpace {
		spaces := slices.DeleteFunc(slices.Clone(data.Get().Spaces), func(v domain.AgentSpace) bool { return v.Missing || v.Reading.AtMS == 0 })
		slices.SortStableFunc(spaces, func(a, b domain.AgentSpace) int { return cmp.Compare(b.Reading.Bytes, a.Reading.Bytes) })
		return spaces
	}, slices.Equal[[]domain.AgentSpace])
	type focus struct{ agent, path string }
	current := func() focus {
		if id := selected.Get(); id != "" {
			for _, s := range sorted.Get() {
				if s.Reading.Agent == id {
					return focus{id, s.Path}
				}
			}
		}
		return focus{}
	}
	st.section().Style(s.Width(s.Fill), s.Gap(14)).Children(func() {
		// A background size scan must not unmount a folder being browsed.
		ui.DynamicOn(current, func(f focus) {
			if f.path != "" {
				reload := ui.NewSignal(0)
				busy := ui.NewSignal(true)
				ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Row().Style(stBackLink).Role(ui.RoleButton).Focusable().
						Label(locales.AgentStorage() + " · " + locales.All()).OnClick(func() { selected.Set("") }).Children(func() { ui.Icon(icoChevronLeft).Style(stChevron); ui.Text(locales.All()) })
					ui.Text(friendlyAgent(f.agent, "")).Style(stSecTitle)
					ui.Spacer()
					folderRefresh(busy.Get, func() { reload.Set(reload.Peek() + 1) })
				})
				agentDirectory(st, f.path, reload, busy)
				ui.Dynamic(func() { agentTrend(sorted.Get(), data.Get().Readings, trend, f.agent) })
				return
			}
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Width(s.Fill), s.Wrap(true)).Children(func() {
				ui.Dynamic(func() {
					if spaces := sorted.Get(); len(spaces) > 0 {
						size, _ := folderShares(spaces)
						ui.Text(locales.AgentTotal()).Style(stMicroLabel)
						ui.Text(fmtBinarySize(size)).Style(stKPIVal, s.FontSize(23)).Tooltip(fmtDiskBytes(size))
					}
				})
				ui.Spacer()
				ui.Dynamic(func() {
					var latest int64
					for _, v := range sorted.Get() {
						latest = max(latest, v.Reading.AtMS)
					}
					if latest > 0 && !data.Get().Scanning {
						ui.Text(time.UnixMilli(latest).Format("15:04")).Style(stNumMuted)
					}
				})
				folderRefresh(func() bool { return data.Get().Scanning }, st.host.RefreshAgentSpace)
			})
			ui.Dynamic(func() {
				spaces := sorted.Get()
				if len(spaces) == 0 {
					if !data.Get().Scanning {
						ui.Text(locales.AgentFolderEmpty()).Style(stMuted)
					}
					return
				}
				readings := data.Get().Readings
				folderRankings(st, spaces, readings, selected, all)
				agentTrend(spaces, readings, trend, "")
			})
		})
	})
}

func folderRefresh(scanning func() bool, refresh func()) {
	ui.Show(scanning, func() { ui.Text(locales.AgentMeasure()).Style(stMuted) }, func() {
		if refresh != nil {
			ui.Box().Style(stIconBtn).Role(ui.RoleButton).Focusable().Label(locales.AgentRefresh()).Tooltip(locales.AgentRefresh()).OnClick(refresh).
				Children(func() { ui.Icon(icoRefresh).Style(s.Width(16), s.Height(16)) })
		}
	})
}

// Show each tool's own size, but include a shared or nested directory only
// once in the total and the proportional bar.
func folderShares(spaces []domain.AgentSpace) (int64, []bool) {
	var total int64
	included := make([]bool, len(spaces))
	for i, folder := range spaces {
		for j, other := range spaces {
			if i == j || folder.Path == "" || other.Path == "" {
				continue
			}
			rel, err := filepath.Rel(other.Path, folder.Path)
			if err == nil && (rel == "." && j < i || rel != "." && filepath.IsLocal(rel)) {
				included[i] = true
				break
			}
		}
		if !included[i] {
			total += folder.Reading.Bytes
		}
	}
	return total, included
}

func folderRankings(st *appState, spaces []domain.AgentSpace, readings []domain.AgentReading, selected *ui.Signal[string], all *ui.Signal[bool]) {
	total, included := folderShares(spaces)
	hover := ui.NewSignal("")
	days := make([][2]string, len(spaces))
	hasDay, hasWeek := false, false
	for i, v := range spaces {
		days[i][0], days[i][1] = folderChanges(v, readings)
		hasDay = hasDay || days[i][0] != "—"
		hasWeek = hasWeek || days[i][1] != "—"
	}
	linkHover := func(id string) func(bool) {
		return func(in bool) {
			if in {
				hover.Set(id)
			} else if hover.Peek() == id {
				hover.Set("")
			}
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Height(12), s.Align(s.Center)).Children(func() {
		for i, v := range spaces {
			if v.Reading.Bytes <= 0 || included[i] || total == 0 {
				continue
			}
			id := v.Reading.Agent
			ui.Box().Style(s.Width(s.Percent(100*float32(v.Reading.Bytes)/float32(total))), s.Height(8), s.Background(diskColors[i%len(diskColors)]), s.Cursor(s.CursorPointer),
				s.When(func() bool { return hover.Get() == id }, s.Height(12)), s.When(func() bool { return hover.Get() != "" && hover.Get() != id }, s.Opacity(.45))).
				Tooltip(friendlyAgent(id, "") + " · " + fmtBinarySize(v.Reading.Bytes)).OnHover(linkHover(id)).OnClick(func() { selected.Set(id) })
		}
	})
	width := settingsWidth(st)
	compact := func() bool { return width() < 735 }
	splitShare := func() bool { return compact() && (hasDay || hasWeek) }
	cols := s.Dynamic(func() s.Attr {
		gap, amount, delta := float32(16), float32(112), float32(116)
		if compact() {
			gap, amount, delta = 6, 94, 92
		}
		tracks := []s.Track{s.Fr(1), s.Fixed(amount)}
		if !splitShare() {
			tracks = append(tracks, s.Fixed(66))
		}
		if hasDay {
			tracks = append(tracks, s.Fixed(delta))
		}
		if hasWeek {
			tracks = append(tracks, s.Fixed(delta))
		}
		return s.Of(s.Columns(s.Tracks(tracks...)), s.Gap(gap), s.Align(s.Center), s.Grow(1), s.Basis(0), s.MinWidth(0))
	})
	line := s.Of(s.Width(s.Fill), s.Gap(10), s.Align(s.Center))
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Row().Style(line, s.MinHeight(28)).Children(func() {
			ui.Box().Style(cols).Children(func() {
				ui.Text("Agent").Style(stMicroLabel, s.Padding(0, 0, 0, resourceIndent))
				agentHeading(locales.AgentStorage())
				ui.Show(func() bool { return !splitShare() }, func() { agentHeading(locales.AgentFolderShare()) })
				if hasDay {
					agentHeading(locales.GrowthToday())
				}
				if hasWeek {
					agentHeading(locales.AgentWeek())
				}
			})
			if st.host.RevealDiskItem != nil {
				ui.Box().Style(s.Width(28))
			}
		})
		row := func(i int) {
			v := spaces[i]
			p := v.Reading
			id := p.Agent
			color := diskColors[i%len(diskColors)]
			name := friendlyAgent(id, "")
			active := func() bool { return hover.Get() == id }
			share := percentTrend(100 * float64(p.Bytes) / float64(max(1, total)))
			if included[i] {
				share = locales.AgentShared()
			}
			ui.Row().Style(line).OnHover(linkHover(id)).Children(func() {
				ui.Box().Style(cols, s.MinHeight(48), s.Cursor(s.CursorPointer), s.When(splitShare, s.Align(s.Start), s.Padding(7, 0))).Role(ui.RoleButton).Focusable().Label(locales.AgentOpenSpace(name)).OnClick(func() { selected.Set(id) }).Children(func() {
					ui.Row().Style(s.Gap(12), s.MinWidth(0), s.Align(s.Center)).Tooltip(v.Path).Children(func() {
						diskDot(color)
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
							ui.Text(name).Style(stBody, s.FontWeight(s.Medium), s.SingleLine(true), s.When(active, s.TextColor(colAccent)))
							ui.Text(filepath.Base(v.Path)).Style(stSubtle, s.SingleLine(true)).TruncateMiddle()
						})
						ui.Icon(icoChevronRight).Style(stChevron, s.TextColor(colSubtle), s.When(active, s.TextColor(colAccent)))
					})
					ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
						val := fmtBinarySize(p.Bytes)
						if v.Partial {
							val += "+"
						}
						ui.Text(val).Style(stNum, s.SingleLine(true), s.TextAlign(s.End), s.When(compact, s.FontSize(12)), s.When(active, s.TextColor(colAccent))).Tooltip(fmtDiskBytes(p.Bytes))
						ui.Show(splitShare, func() { ui.Text(share).Style(stSubtle, s.TextAlign(s.End)) })
					})
					ui.Show(func() bool { return !splitShare() }, func() { agentNumber(share, false) })
					if hasDay {
						agentNumber(days[i][0], false)
					}
					if hasWeek {
						agentNumber(days[i][1], false)
					}
				})
				if reveal := st.host.RevealDiskItem; reveal != nil {
					ui.Box().Style(stIconBtn, s.Width(28)).Role(ui.RoleButton).Focusable().Label(locales.DriveReveal() + " · " + name).Tooltip(locales.DriveReveal()).OnClick(func() { reveal(v.Path) }).Children(func() { ui.Icon(icoJump).Style(s.Width(15), s.Height(15)) })
				}
			})
		}
		for i := range min(5, len(spaces)) {
			row(i)
		}
		if len(spaces) > 5 {
			ui.Show(all, func() {
				for i := 5; i < len(spaces); i++ {
					row(i)
				}
			})
			resourceMore(len(spaces), all)
		}
	})
}

func folderChanges(space domain.AgentSpace, readings []domain.AgentReading) (string, string) {
	if space.Partial {
		return "—", "—"
	}
	p := space.Reading
	at := time.UnixMilli(p.AtMS)
	format := func(n int64, ok bool) string {
		if !ok {
			return "—"
		}
		if n < 0 {
			return "−" + fmtBinarySize(-n)
		}
		if n > 0 {
			return "+" + fmtBinarySize(n)
		}
		return "0 B"
	}
	today := domain.DayStart(at, 0).UnixMilli()
	day := format(p.Delta(readings, today))
	if day == "—" {
		for _, sample := range readings {
			if sample.Agent == p.Agent && sample.AtMS >= today && sample.AtMS < p.AtMS {
				day = format(p.Bytes-sample.Bytes, true)
				break
			}
		}
	}
	return day, format(p.Delta(readings, at.AddDate(0, 0, -7).UnixMilli()))
}

func agentTrend(spaces []domain.AgentSpace, readings []domain.AgentReading, expanded *ui.Signal[bool], selected string) {
	if len(readings) < 2 {
		return
	}
	byAgent := make(map[string]map[int64]int64)
	for _, p := range readings {
		if byAgent[p.Agent] == nil {
			byAgent[p.Agent] = map[int64]int64{}
		}
		byAgent[p.Agent][domain.DayStart(time.UnixMilli(p.AtMS), 0).UnixMilli()] = p.Bytes
	}
	var lines []trendLine
	var slots []domain.Bucket
	end := time.UnixMilli(readings[len(readings)-1].AtMS)
	for i := 1 - domain.StorageHistoryDays; i <= 0; i++ {
		start := domain.DayStart(end, i)
		if start.AddDate(0, 0, 1).UnixMilli() <= readings[0].AtMS {
			continue
		}
		slots = append(slots, domain.Bucket{StartMS: start.UnixMilli(), EndMS: domain.DayStart(end, i+1).UnixMilli()})
	}
	if len(slots) < 2 {
		return
	}
	for i, v := range spaces {
		if selected != "" && v.Reading.Agent != selected {
			continue
		}
		days := byAgent[v.Reading.Agent]
		if len(days) == 0 {
			continue
		}
		line := trendLine{name: friendlyAgent(v.Reading.Agent, ""), color: diskColors[i%len(diskColors)]}
		for _, slot := range slots {
			n, ok := days[slot.StartMS]
			line.points = append(line.points, barDatum{Value: float64(n), HasData: ok, Tip: fmtBinarySize(n)})
		}
		lines = append(lines, line)
	}
	if len(lines) > 0 {
		resourceDisclosure(locales.AgentFolderTrend(), 0, expanded)
		ui.Show(expanded, func() {
			trendChart(locales.AgentFolderTrend(), slots, lines, 0, func(n float64) string { return fmtBinarySize(int64(n)) })
		})
	}
}

func agentDirectory(st *appState, path string, reload *ui.Signal[int], busy *ui.Signal[bool]) {
	result := ui.NewSignal[*diskScan](nil)
	var trail []*diskLocation
	ui.Watch(reload.Get, func(_, _ int) {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		busy.Set(true)
		go func() {
			root, p, err := diskinfo.Scan(ctx, path, nil)
			st.post(func() {
				if ctx.Err() == nil {
					busy.Set(false)
					result.Set(&diskScan{path, root, err, p, time.Now()})
				}
			})
		}()
	})
	ui.DynamicOn(result.Get, func(scan *diskScan) {
		if scan == nil {
			return
		}
		if scan.err != nil {
			ui.Text(locales.AgentSpaceFailed()).Style(stMuted)
			return
		}
		if scan.root.Bytes == 0 {
			ui.Text(fmt.Sprintf("%s · %s", path, fmtBinarySize(0))).Style(stMuted)
			return
		}
		st.browseDirectory(scan, fmtBinarySize, &trail)
	})
}
