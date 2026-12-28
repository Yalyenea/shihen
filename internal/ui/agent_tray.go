package ui

import (
	"cmp"
	"fmt"
	"slices"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const agentMemoryMonitors = domain.AIMonitor | domain.ActivityMonitor | domain.Memory

func agentMemoryTotal(snap *domain.Snapshot) int64 {
	if snap == nil || len(snap.Agents.Live) == 0 {
		return -1
	}
	var total int64
	for _, a := range snap.Agents.Live {
		if len(a.Processes) > 0 && a.Omitted&domain.Memory != 0 {
			return -1
		}
		total += a.Memory
	}
	return total
}

func trayAgentMemory(snap *domain.Snapshot, cfg TrayConfig) TrayRow {
	total := agentMemoryTotal(snap)
	row := TrayRow{Value: "—"}
	if !cfg.HideLabels {
		row.Label = "AGT"
	}
	if total >= 1<<30 {
		row.Value = fmt.Sprintf("%.1fG", float64(total)/(1<<30))
	} else if total >= 0 {
		row.Value = fmt.Sprintf("%.0fM", float64(total)/(1<<20))
	}
	if snap != nil && slices.ContainsFunc(snap.Agents.Alerts, func(e domain.AgentAlert) bool { return !e.Seen && e.Kind == domain.AgentMemory }) {
		row.color = trayWarning
	}
	return row
}

func flyoutAgentMemory(snap *ui.Signal[*domain.Snapshot], shoot *screenshots, jump func(Destination)) {
	expanded := ui.NewSignal(false)
	frame, hold := hoverFrame(snap.Get)
	ui.Dynamic(func() {
		current := frame.Get()
		if current == nil || len(current.Agents.Live) == 0 {
			return
		}
		agents := slices.DeleteFunc(slices.Clone(current.Agents.Live), func(a domain.AgentLive) bool { return len(a.Processes) == 0 })
		slices.SortStableFunc(agents, func(a, b domain.AgentLive) int { return cmp.Compare(b.Memory, a.Memory) })
		shoot.target(ui.Column()).Style(s.Width(s.Fill), s.Gap(1)).OnHover(hold).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Row().Style(stInlineLink, s.Padding(4, 5), s.Align(s.Center), s.Gap(4)).
					Role(ui.RoleButton).Focusable().Label(locales.QuickAgentMemory()).Tooltip(func() string {
					if len(agents) == 0 {
						return ""
					}
					if expanded.Get() {
						return locales.AgentHideMemory()
					}
					return locales.AgentShowMemory()
				}).Disabled(len(agents) == 0).OnClick(func() { expanded.Set(!expanded.Peek()) }).Children(func() {
					ui.Text(locales.QuickAgentMemory()).Style(stNum)
					if len(agents) > 0 {
						ui.Show(expanded, func() { ui.Icon(icoChevronUp).Style(stChevron) }, func() { ui.Icon(icoChevronDown).Style(stChevron) })
					}
				})
				ui.Spacer()
				ui.Row().Style(stInlineLink, s.Padding(4, 6), s.Align(s.Center), s.Gap(5)).Role(ui.RoleButton).Focusable().Label(locales.AgentLive()).Tooltip(locales.AgentLive()).
					OnClick(func() { jump(Destination{Page: PageAI, Agent: "all"}) }).Children(func() {
					ui.Icon(icoJump).Style(stChevron, s.TextColor(colMuted))
					ui.Text(fmtBinarySize(agentMemoryTotal(current))).Style(stNum)
				})
			})
			ui.Show(expanded, func() {
				ui.Column().Style(s.Width(s.Fill), s.MaxHeight(3*flyoutRowHeight), s.Overflow(s.Scroll)).Children(func() {
					for i, a := range agents {
						name := friendlyAgent(a.Agent, "")
						ui.Row().Style(stFlyoutRow, s.Gap(6), s.NoShrink(true)).Role(ui.RoleButton).Focusable().Label(locales.AgentOpenProcess(name)).OnClick(func() { jump(Destination{Page: PageAI, Agent: a.Agent}) }).Children(func() {
							ui.Text(name).Style(stMuted, s.MinWidth(0), s.SingleLine(true))
							ui.Spacer()
							if a.Omitted&domain.Memory == 0 {
								ui.Box().Style(s.Width(60)).Children(func() {
									ui.Box().Style(s.Height(4), s.Width(s.Percent(100*float32(a.Memory)/float32(max(1, agents[0].Memory)))), s.Radius(2), s.Background(diskColors[i%len(diskColors)]))
								})
								ui.Text(fmtBinarySize(a.Memory)).Style(stNumMuted, s.Width(84), s.TextAlign(s.End))
							} else {
								ui.Text("—").Style(stNumMuted)
							}
						})
					}
				})
			})
		})
	})
}
