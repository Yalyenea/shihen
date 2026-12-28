package ui

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func agentMetric(e domain.AgentAlert) (label, value string) {
	switch e.Kind {
	case domain.AgentCPU:
		return "CPU", percentTrend(e.Peak)
	case domain.AgentMemory:
		return locales.Memory(), fmtBinarySize(int64(e.Peak))
	case domain.AgentDisk:
		return locales.AgentStorage(), fmtBinarySize(int64(e.Peak))
	case domain.AgentGrowth:
		return locales.AgentDiskChange(), "+" + fmtBinarySize(int64(e.Peak))
	default:
		return locales.AgentOrphans(), strconv.Itoa(int(e.Peak))
	}
}

func agentProcessValue(e domain.AgentAlert) string {
	if e.Process == "" || e.Kind == domain.AgentOrphans && e.ProcessValue <= 0 {
		return ""
	}
	part := fmtBinarySize(int64(e.ProcessValue))
	if e.Kind == domain.AgentCPU {
		part = percentTrend(e.ProcessValue)
	}
	return part
}

func agentCulprit(e domain.AgentAlert) string {
	if e.Process == "" {
		return ""
	}
	if e.Kind == domain.AgentOrphans && e.ProcessValue <= 0 {
		return e.Process
	}
	return e.Process + " · " + agentProcessValue(e)
}

func AgentNotification(e domain.AgentAlert) (string, string) {
	label, value := agentMetric(e)
	body := label + "  " + value
	if e.EndMS > e.StartMS {
		body += " · " + fmtDurationMS(e.EndMS-e.StartMS)
	}
	if process := agentCulprit(e); process != "" {
		body += "\n" + process
	}
	return locales.AgentAlertLabel(friendlyAgent(e.Agent, "")), body
}

func agentWarning(snap *domain.Snapshot) string {
	if snap == nil {
		return ""
	}
	var lines []string
	for _, e := range snap.Agents.Alerts {
		if e.Seen {
			continue
		}
		label, value := agentMetric(e)
		lines = append(lines, friendlyAgent(e.Agent, "")+" · "+label+"  "+value)
	}
	return strings.Join(lines, "\n")
}

func agentLog(st *appState) {
	active, hidden := ui.Current().WindowActive(), ui.Current().WindowHidden()
	expanded, moreHistory, ended := ui.NewSignal(false), ui.NewSignal(false), ui.NewSignal(false)
	width := settingsWidth(st)
	compact := func() bool { return width() < 760 }
	live := ui.NewMemoFunc(func() []domain.AgentAlert { return agentData(st).Alerts }, slices.Equal[[]domain.AgentAlert])
	pending := ui.NewMemoFunc(func() []domain.AgentAlert { return agentData(st).Pending }, slices.Equal[[]domain.AgentAlert])
	sameEvents := func(a, b []domain.AgentAlert) bool { return slices.EqualFunc(a, b, domain.AgentAlert.SameEvent) }
	// The range picker filters history only. The unread indicator always points
	// to live events, including while an older period is selected.
	if acknowledge := st.host.MarkAgentAlertsSeen; acknowledge != nil {
		ui.WatchFunc(func() []domain.AgentAlert {
			if !active.Get() || hidden.Get() {
				return nil
			}
			list := live.Get()
			if !expanded.Get() {
				list = list[:min(len(list), defaultTableLimit)]
			}
			var unread []domain.AgentAlert
			for _, e := range list {
				if !e.Seen {
					unread = append(unread, e)
				}
			}
			return unread
		}, func(list, previous []domain.AgentAlert) {
			var fresh []domain.AgentAlert
			for _, e := range list {
				if !slices.ContainsFunc(previous, e.SameEvent) {
					fresh = append(fresh, e)
				}
			}
			if len(fresh) > 0 {
				acknowledge(fresh)
			}
		}, sameEvents)
	}
	ongoing := ui.NewMemoFunc(live.Get, sameEvents)
	history := ui.NewMemoFunc(func() []domain.AgentAlert {
		frame := st.historyFrame.Get()
		if frame == nil || frame.History == nil {
			return nil
		}
		h := frame.History
		var events []domain.AgentAlert
		for _, e := range pending.Get() {
			if e.EndMS >= h.Window.FromMS && (e.StartMS < h.Window.ToMS || h.Window.Range != domain.Custom) && !slices.ContainsFunc(ongoing.Get(), e.SameEvent) {
				events = append(events, e)
			}
		}
		recent := events
		for _, e := range h.AgentAlerts {
			if !slices.ContainsFunc(ongoing.Get(), e.SameEvent) && !slices.ContainsFunc(recent, e.SameEvent) {
				events = append(events, e)
			}
		}
		slices.SortFunc(events, func(a, b domain.AgentAlert) int {
			return cmp.Or(cmp.Compare(b.EndMS, a.EndMS), cmp.Compare(b.StartMS, a.StartMS), cmp.Compare(a.Agent, b.Agent), cmp.Compare(a.Kind, b.Kind))
		})
		return events
	}, slices.Equal[[]domain.AgentAlert])
	st.section().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
		ui.Dynamic(func() {
			if events := live.Get(); len(events) > 0 {
				agentEventTable(events, true, compact, expanded)
			}
		})
		ui.Dynamic(func() {
			events := history.Get()
			if len(events) == 0 {
				if len(ongoing.Get()) == 0 {
					ui.Text(locales.AgentNoEvents()).Style(stMuted, s.Padding(18, 0))
				}
				return
			}
			if len(ongoing.Get()) > 0 {
				resourceDisclosure(locales.AgentRecentlyEnded(), len(events), ended).Style(s.Margin(8, 0, 0, 0))
				ui.Show(ended, func() { ui.Dynamic(func() { agentEventTable(events, false, compact, moreHistory) }) })
			} else {
				agentEventTable(events, false, compact, moreHistory)
			}
		})
	})
}

func agentEventTable(events []domain.AgentAlert, ongoing bool, compact func() bool, more *ui.Signal[bool]) {
	limit := 5
	if ongoing {
		limit = defaultTableLimit
	}
	withProcess := slices.ContainsFunc(events, func(e domain.AgentAlert) bool { return e.Process != "" })
	showProcess := func() bool { return withProcess && !compact() }
	cols := s.Dynamic(func() s.Attr {
		gap := float32(16)
		tracks := []s.Track{s.Fixed(106), s.Fr(1), s.Fixed(108), s.Fixed(108)}
		if showProcess() {
			tracks = append(tracks, s.Fr(1))
		}
		if compact() {
			tracks = []s.Track{s.Fixed(76), s.Fr(1), s.Fixed(86), s.Fixed(82)}
			gap = 8
		}
		return s.Of(s.Width(s.Fill), s.Gap(gap), s.Columns(s.Tracks(tracks...)), s.Align(s.Center))
	})
	ui.Box().Style(cols, s.MinHeight(30)).Children(func() {
		ui.Text(locales.AgentStarted()).Style(stMicroLabel)
		ui.Text("Agent").Style(stMicroLabel)
		agentHeading(locales.AgentHistoryPeak())
		agentHeading(locales.AnomalyDuration())
		ui.Show(showProcess, func() { ui.Text(locales.AgentProcessHot()).Style(stMicroLabel, s.Padding(0, 0, 0, 14)) })
	})
	for i, e := range events {
		if i >= limit && !more.Get() {
			break
		}
		metric, value := agentMetric(e)
		at := time.UnixMilli(e.StartMS)
		process := agentCulprit(e)
		ui.Box().Style(cols, s.MinHeight(46), s.Align(s.Start), s.Padding(7, 0)).Tooltip(at.Format(time.DateTime) + " – " + time.UnixMilli(e.EndMS).Format(time.DateTime)).Children(func() {
			ui.Column().Style(s.Gap(3)).Children(func() {
				ui.Text(at.Format("15:04:05")).Style(stNum)
				ui.Text(at.Format("2006/01/02")).Style(stSubtle)
			})
			ui.Column().Style(s.Gap(3), s.MinWidth(0)).Children(func() {
				ui.Text(friendlyAgent(e.Agent, "")).Style(stBody, s.FontWeight(s.Semibold), s.SingleLine(true))
				ui.Text(metric).Style(stMuted, s.SingleLine(true)).Tooltip(metric)
				if process != "" {
					ui.Show(compact, func() { ui.Text(process).Style(stSubtle, s.SingleLine(true)).TruncateMiddle().Tooltip(process) })
				}
			})
			agentNumber(value, ongoing)
			ui.Column().Style(s.Gap(3), s.Width(s.Fill)).Children(func() {
				if ongoing {
					ui.Text(locales.AgentAlertNow()).Style(stNum, s.TextColor(colAmber), s.TextAlign(s.End))
				}
				if e.EndMS > e.StartMS {
					ui.Text(fmtDurationMS(e.EndMS-e.StartMS)).Style(stNumMuted, s.TextAlign(s.End))
				} else if !ongoing {
					agentNumber("—", false)
				}
			})
			ui.Show(showProcess, func() {
				ui.Column().Style(s.Gap(3), s.MinWidth(0), s.Padding(0, 0, 0, 14)).Children(func() {
					if process == "" {
						ui.Text("—").Style(stMuted)
						return
					}
					ui.Text(e.Process).Style(stBody, s.SingleLine(true)).TruncateMiddle().Tooltip(process)
					if part := agentProcessValue(e); part != "" {
						ui.Text(part).Style(stNumMuted)
					}
				})
			})
		})
	}
	if len(events) > limit {
		resourceMore(len(events), more)
	}
}

func agentSettings(st *appState, ids []string) {
	selected := ids[0]
	if slices.Contains(ids, st.agentOpen.Peek()) {
		selected = st.agentOpen.Peek()
	}
	id := ui.NewSignal(selected)
	storageOpen := ui.NewSignal(false)
	st.section().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
		ui.DynamicOn(id.Get, func(key string) {
			limits := ui.NewSignal(st.aiSettings.Limits(key))
			save := func(next domain.AgentLimits) {
				limits.Set(next)
				if st.host.SetAI != nil {
					st.updateAI(st.aiSettings.WithLimits(key, next))
				}
			}
			number := func(label, hint, unit string, field func(*domain.AgentLimits) *int, values ...int) {
				display := func(v int) string {
					if v == 0 {
						return locales.AgentLimitOff()
					}
					if unit == "s" {
						return locales.IntervalSeconds(strconv.Itoa(v))
					}
					return fmt.Sprint(v) + unit
				}
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.MinHeight(38), s.Gap(10)).Children(func() {
					text := ui.Text(label).Style(stBody, s.Grow(1))
					if hint != "" {
						text.Tooltip(hint)
					}
					ui.Row().Style(stMenuTrigger, s.Padding(7, 12)).Label(label).Menu(func(menu *ui.Menu) {
						cfg := limits.Peek()
						for _, v := range values {
							menu.Item(display(v)).Checked(*field(&cfg) == v).OnClick(func() { next := limits.Peek(); *field(&next) = v; save(next) })
						}
					}).Children(func() {
						ui.Text(func() string { cfg := limits.Get(); return display(*field(&cfg)) }).Style(stNum, s.TextColor(colAccent))
						ui.Icon(icoChevronDown).Style(stChevron, s.TextColor(colMuted))
					})
				})
			}
			toggle := func(label, hint string, field func(*domain.AgentLimits) *bool) {
				cfg := limits.Peek()
				checked := ui.NewSignal(*field(&cfg))
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.MinHeight(38), s.Gap(10)).Children(func() {
					ui.Text(label).Style(stBody, s.Grow(1)).Tooltip(hint)
					ui.Switch(checked, "").Label(label).OnChange(func() { next := limits.Peek(); *field(&next) = checked.Peek(); save(next) })
				})
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.MinHeight(42), s.Margin(0, 0, 10, 0)).Children(func() {
				ui.Row().Style(stMenuTrigger, s.Margin(0, 0, 0, -8)).Label(locales.AgentSelectTool()).Menu(func(m *ui.Menu) {
					for _, agent := range ids {
						m.Item(friendlyAgent(agent, "")).Checked(agent == key).OnClick(func() { id.Set(agent) })
					}
				}).Children(func() {
					ui.Text(friendlyAgent(key, "")).Style(stSecTitle, s.FontSize(18))
					ui.Icon(icoChevronDown).Style(stChevron, s.TextColor(colMuted))
				})
				ui.Spacer()
				ui.Text(locales.AgentSystemNotify()).Style(stBody).Tooltip(locales.AgentNotifyHint())
				system := ui.NewSignal(limits.Peek().Notify)
				ui.Switch(system, "").Label(locales.AgentSystemNotify()).OnChange(func() { next := limits.Peek(); next.Notify = system.Peek(); save(next) })
			})
			ui.Text(locales.AgentRuntimeRules()).Style(stMicroLabel)
			number(locales.AgentMachineCPU(), locales.AgentCPUHint(), "%", func(v *domain.AgentLimits) *int { return &v.CPU }, 0, 5, 10, 20, 30, 40, 50, 60, 75, 90)
			number(locales.AgentMemory(), "", " GiB", func(v *domain.AgentLimits) *int { return &v.Memory }, 0, 1, 2, 4, 6, 8, 12, 16, 24, 32, 48, 64)
			number(locales.AgentSeconds(), locales.AgentDurationHint(), "s", func(v *domain.AgentLimits) *int { return &v.Seconds }, 10, 30, 60, 120, 300, 600)
			toggle(locales.AgentOrphans(), locales.AgentOrphanHint(), func(v *domain.AgentLimits) *bool { return &v.Orphans })
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Margin(10, 0, 0, 0)).Children(func() {
				resourceDisclosure(locales.AgentExtraRules(), 0, storageOpen)
				ui.Spacer()
				ui.Show(func() bool { return !storageOpen.Get() }, func() {
					ui.Text(func() string {
						v := limits.Get()
						var parts []string
						if v.Disk > 0 {
							parts = append(parts, fmt.Sprintf("%d GiB", v.Disk))
						}
						if v.Growth > 0 {
							parts = append(parts, fmt.Sprintf("+%d GiB / 24h", v.Growth))
						}
						if len(parts) == 0 {
							return locales.AgentLimitOff()
						}
						return strings.Join(parts, "  ·  ")
					}).Style(stNumMuted, s.Cursor(s.CursorPointer)).OnClick(func() { storageOpen.Set(true) })
				})
			})
			ui.Show(storageOpen, func() {
				number(locales.AgentStorage(), "", " GiB", func(v *domain.AgentLimits) *int { return &v.Disk }, 0, 1, 2, 5, 10, 15, 20, 30, 50, 100)
				number(locales.AgentDiskChange(), "", " GiB", func(v *domain.AgentLimits) *int { return &v.Growth }, 0, 1, 2, 4, 8, 10, 20)
			})
		})
	})
}
