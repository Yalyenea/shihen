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

const (
	agentLive    = "live"
	agentStorage = "storage"
	agentRecords = "records"
	agentRules   = "rules"
)

func viewAgentResources(st *appState) {
	st.pageToolbar(ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4), s.Wrap(true))).Children(func() {
		for _, tab := range []choice[string]{{agentLive, locales.AgentLive()}, {agentStorage, locales.AgentStorage()}, {agentRecords, locales.AgentRecords()}} {
			ui.Row().Style(stRangeTab, s.Gap(5), s.Align(s.Center), s.When(func() bool { return st.agentMode.Get() == tab.value }, stRangeTabActive)).
				Role(ui.RoleButton).Focusable().Label(tab.label).OnClick(func() { st.agentMode.Set(tab.value) }).Children(func() {
				ui.Text(tab.label)
				if tab.value == agentRecords {
					ui.Show(func() bool {
						return slices.ContainsFunc(agentData(st).Alerts, func(e domain.AgentAlert) bool { return !e.Seen })
					}, func() { diskDot(colAmber) })
				}
			})
		}
		ui.Spacer()
		ui.Row().Style(stRangeTab, s.Gap(6), s.Align(s.Center), s.When(func() bool { return st.agentMode.Get() == agentRules }, stRangeTabActive)).
			Role(ui.RoleButton).Focusable().Label(locales.AgentRules()).Tooltip(locales.AgentRules()).OnClick(func() { st.agentMode.Set(agentRules) }).Children(func() {
			ui.Icon(icoSettings).Style(s.Width(15), s.Height(15))
			width := settingsWidth(st)
			ui.Show(func() bool { return width() > 600 }, func() { ui.Text(locales.AgentRules()) })
		})
	})
	ui.Dynamic(func() {
		mode := st.agentMode.Get()
		ids := st.aiSettings.EnabledAgents
		if len(ids) == 0 && mode != agentRecords {
			ui.Text(locales.AiChooseAgents()).Style(stInlineLink, s.TextColor(colAccent)).Role(ui.RoleButton).Focusable().OnClick(func() { st.openSettings(settingsTools) })
			return
		}
		ui.Column().Style(pageLayout()).Children(func() {
			switch mode {
			case agentStorage:
				agentFolders(st)
			case agentRecords:
				agentLog(st)
			case agentRules:
				agentSettings(st, ids)
			default:
				agentOverview(st, ids)
			}
		})
	})
}

func agentData(st *appState) domain.AgentResources {
	if f := st.snap.Get(); f != nil {
		return f.Agents
	}
	return domain.AgentResources{}
}

func agentSize(bytes int64) string {
	switch {
	case bytes < 0:
		return "—"
	case bytes >= 1<<30:
		return fmt.Sprintf("%.2f GiB", float64(bytes)/(1<<30))
	case bytes >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(bytes)/(1<<20))
	case bytes >= 1<<10:
		return fmt.Sprintf("%.0f KiB", float64(bytes)/(1<<10))
	default:
		return fmt.Sprintf("%d B", bytes)
	}
}

func agentOverview(st *appState, ids []string) {
	off := st.disabled()
	available := (domain.CPU | domain.Memory) &^ off
	if off&domain.ActivityMonitor != 0 || available == 0 {
		ui.Text(locales.NoMonitors()).Style(stInlineLink).Role(ui.RoleButton).Focusable().OnClick(func() { st.openSettings(settingsMonitor) })
		return
	}
	initial := domain.Memory
	if available == domain.CPU {
		initial = domain.CPU
	}
	metric := ui.NewSignal(initial)
	resourcePlots(st, st.snap, metric, true, off)
	width := settingsWidth(st)
	compact := ui.NewMemo(func() bool { return width() < 690 })
	disk := func() bool { return !compact.Get() && off&domain.Disk == 0 }
	cols := s.Dynamic(func() s.Attr {
		count, cpu, mem, gap := float32(86), float32(88), float32(108), float32(12)
		if compact.Get() {
			count, cpu, mem, gap = 66, 61, 90, 6
		}
		tracks := []s.Track{s.Fr(1), s.Fixed(count)}
		if available&domain.CPU != 0 {
			tracks = append(tracks, s.Fixed(cpu))
		}
		if available&domain.Memory != 0 {
			tracks = append(tracks, s.Fixed(mem))
		}
		if disk() {
			tracks = append(tracks, s.Fixed(109))
		}
		return s.Of(s.Width(s.Fill), s.Columns(s.Tracks(tracks...)), s.Align(s.Center), s.Gap(gap))
	})
	idle := ui.NewSignal(false)
	rows := ui.NewMemoFunc(func() []agentResourceRowData { return agentRows(ids, agentData(st), metric.Get()) }, nil)
	firstIdle := func() int {
		list := rows.Get()
		for i := range list {
			if list[i].idle {
				return i
			}
		}
		return len(list)
	}
	group := func(read func() []agentResourceRowData) {
		ui.ForStore(read, func(a agentResourceRowData) string { return a.Agent }, func(row *ui.Store[agentResourceRowData]) {
			agentResourceRow(st, row, cols, compact.Get, disk, available, metric)
		})
	}
	st.section().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Box().Style(cols).Children(func() {
			ui.Text("Agent").Style(stMicroLabel, s.Padding(0, 0, 0, resourceIndent))
			agentHeading(locales.Processes())
			resourceSortHeaders(metric, available)
			ui.Show(disk, func() { agentHeading(locales.AgentStorage()) })
		})
		group(func() []agentResourceRowData { return rows.Get()[:firstIdle()] })
		ui.DynamicOn(func() int { return len(rows.Get()) - firstIdle() }, func(n int) {
			if n > 0 {
				resourceDisclosure(locales.AgentDormant(), n, idle)
			}
		})
		ui.Show(idle, func() { group(func() []agentResourceRowData { return rows.Get()[firstIdle():] }) })
	})
}

type agentResourceRowData struct {
	domain.AgentLive
	space          string
	idle, observed bool
	high           map[string]bool
}

func agentRows(ids []string, d domain.AgentResources, metric domain.ResourceMask) []agentResourceRowData {
	rows := make([]agentResourceRowData, 0, len(ids))
	for _, id := range ids {
		r := agentResourceRowData{AgentLive: domain.AgentLive{Agent: id, Omitted: domain.AppMetrics}, space: "—", high: make(map[string]bool)}
		for _, v := range d.Live {
			if v.Agent == id {
				r.AgentLive = v
				r.observed = true
				break
			}
		}
		for _, v := range d.Spaces {
			if v.Reading.Agent == id && v.Reading.AtMS > 0 {
				r.space = agentSize(v.Reading.Bytes)
				if v.Partial {
					r.space += "+"
				}
				break
			}
		}
		for _, e := range d.Alerts {
			if e.Agent == id && !e.Seen {
				r.high[e.Kind] = true
			}
		}
		r.idle = r.observed && len(r.Processes) == 0 && len(r.high) == 0
		rows = append(rows, r)
	}
	slices.SortStableFunc(rows, func(a, b agentResourceRowData) int {
		if a.idle != b.idle {
			if a.idle {
				return 1
			}
			return -1
		}
		if metric == domain.CPU {
			return cmp.Compare(b.CPU, a.CPU)
		}
		return cmp.Compare(b.Memory, a.Memory)
	})
	return rows
}

func agentResourceRow(st *appState, item *ui.Store[agentResourceRowData], cols s.Attr, compact, disk func() bool, available domain.ResourceMask, metric *ui.Signal[domain.ResourceMask]) {
	id := item.Peek().Agent
	name := friendlyAgent(id, "")
	running := func() bool { return len(item.Get().Processes) > 0 }
	open := func() bool { return running() && st.agentOpen.Get() == id }
	hover := ui.NewSignal(false)
	ui.DynamicOn(running, func(canExpand bool) {
		r := ui.Box().Style(cols, s.MinHeight(38))
		if canExpand {
			r.Style(s.Cursor(s.CursorPointer)).Role(ui.RoleButton).Focusable().Label(func() string {
				if open() {
					return locales.ProcCollapse(name)
				}
				return locales.AgentOpenProcess(name)
			}).OnHover(hover.Set).OnClick(func() {
				if st.agentOpen.Peek() == id {
					st.agentOpen.Set("")
				} else {
					st.agentOpen.Set(id)
				}
			})
		}
		r.Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.MinWidth(0)).Children(func() {
				if canExpand {
					ui.Show(open, func() { disclosureIcon(true) }, func() { disclosureIcon(false) })
				} else {
					ui.Box().Style(s.Width(12))
				}
				ui.Text(name).Style(stBody, s.FontWeight(s.Semibold), s.MinWidth(0), s.SingleLine(true),
					s.When(func() bool { return item.Get().idle }, s.TextColor(colMuted)),
					s.When(func() bool { return open() || hover.Get() }, s.TextColor(colAccent))).TruncateMiddle()
				ui.Show(func() bool { return len(item.Get().high) > 0 }, func() { diskDot(colAmber) })
			})
			ui.Dynamic(func() {
				row := item.Get()
				count := "—"
				if row.observed {
					count = strconv.Itoa(len(row.Processes))
				}
				agentNumber(count, row.high[domain.AgentOrphans])
				agentValues(row.CPU, row.Memory, row.Omitted, available, row.high[domain.AgentCPU], row.high[domain.AgentMemory], row.IncludesRSS)
				ui.Show(disk, func() { agentNumber(row.space, row.high[domain.AgentDisk] || row.high[domain.AgentGrowth]) })
			})
		})
	})
	ui.Show(open, func() {
		tree := ui.NewSignal(false)
		const limit = 5
		ui.Show(func() bool { return len(item.Get().Processes) > limit }, func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(12), s.Padding(0, 0, 0, resourceIndent)).Children(func() {
				resourceDisclosure(locales.AgentProcessTree(), 0, tree)
				ui.Show(func() bool { return !tree.Get() }, func() {
					ui.Text(func() string {
						if metric.Get() == domain.CPU {
							return locales.AgentPeakCPU()
						}
						return locales.AgentPeakMemory()
					}).Style(stSubtle)
				})
			})
		})
		type entry struct {
			p     domain.AgentProcess
			depth int
		}
		entries := func() []entry {
			procs := item.Get().Processes
			var entries []entry
			if len(procs) <= limit || tree.Get() {
				agentTree(procs, func(p domain.AgentProcess, level int) { entries = append(entries, entry{p, level}) })
			} else {
				top := slices.Clone(procs)
				by := metric.Get()
				slices.SortFunc(top, func(a, b domain.AgentProcess) int {
					if by == domain.CPU {
						return cmp.Or(cmp.Compare(b.CPU, a.CPU), cmp.Compare(a.PID, b.PID))
					}
					return cmp.Or(cmp.Compare(b.Memory, a.Memory), cmp.Compare(a.PID, b.PID))
				})
				for _, p := range top[:limit] {
					entries = append(entries, entry{p, 0})
				}
			}
			return entries
		}
		ui.ForStore(entries, func(e entry) int32 { return e.p.PID }, func(row *ui.Store[entry]) {
			ui.Box().Style(cols, s.MinHeight(30)).Children(func() {
				ui.Row().Style(s.Dynamic(func() s.Attr { return s.Padding(0, 0, 0, resourceIndent+float32(min(row.Get().depth, 4))*12) }), s.Gap(6), s.Align(s.Center), s.MinWidth(0)).
					Tooltip(func() string { return row.Get().p.Name }).Children(func() {
					ui.Show(func() bool { return row.Get().p.Orphan }, func() {
						ui.Box().Style(s.Width(6), s.Height(6), s.Radius(3), s.Background(colAmber)).Tooltip(locales.AgentRootTerminated())
					})
					ui.Text(func() string { return row.Get().p.Name }).Style(stMuted, s.MinWidth(0), s.SingleLine(true)).TruncateMiddle()
				})
				ui.Text("PID "+strconv.Itoa(int(row.Peek().p.PID))).Style(stNumMuted, s.TextColor(colSubtle), s.TextAlign(s.End), s.SingleLine(true), s.When(compact, s.FontSize(10)))
				ui.Dynamic(func() {
					p := row.Get().p
					agentValues(p.CPU, p.Memory, p.Omitted, available, false, false, p.IncludesRSS)
				})
				ui.Show(disk, func() { ui.Box() })
			})
		})
	})
}

func agentTree(processes []domain.AgentProcess, visit func(domain.AgentProcess, int)) {
	children := map[int32][]domain.AgentProcess{}
	byPID := map[int32]bool{}
	list := slices.Clone(processes)
	slices.SortFunc(list, func(a, b domain.AgentProcess) int { return cmp.Compare(a.PID, b.PID) })
	for _, p := range list {
		byPID[p.PID] = true
		children[p.ParentPID] = append(children[p.ParentPID], p)
	}
	var walk func(domain.AgentProcess, int)
	walk = func(p domain.AgentProcess, depth int) {
		if !byPID[p.PID] {
			return
		}
		delete(byPID, p.PID)
		visit(p, depth)
		for _, child := range children[p.PID] {
			walk(child, depth+1)
		}
	}
	for _, p := range list {
		if !byPID[p.ParentPID] {
			walk(p, 0)
		}
	}
	for _, p := range list {
		walk(p, 0)
	}
}

func agentHeading(text string) ui.Element {
	return ui.Text(text).Style(stMicroLabel, s.TextAlign(s.End), s.SingleLine(true))
}

func agentNumber(text string, high bool) ui.Element {
	el := ui.Text(text).Style(stNum, s.TextAlign(s.End), s.SingleLine(true), s.When(narrowWindow(), s.FontSize(12)))
	if high {
		el.Style(s.TextColor(colAmber))
	} else if text == "—" {
		el.Style(s.TextColor(colSubtle))
	}
	return el
}

func agentValues(cpu float64, mem int64, off, available domain.ResourceMask, cpuHigh, memHigh, rss bool) {
	pct, ram := "—", "—"
	if off&domain.CPU == 0 {
		pct = percentTrend(cpu)
	}
	if off&domain.Memory == 0 {
		ram = agentSize(mem)
	}
	if available&domain.CPU != 0 {
		agentNumber(pct, cpuHigh)
	}
	if available&domain.Memory != 0 {
		value := agentNumber(ram, memHigh)
		if rss && ram != "—" {
			value.Tooltip(locales.AgentRssHint())
		}
	}
}
