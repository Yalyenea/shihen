package service

import (
	"math"
	"runtime"

	"shihen/internal/domain"
)

type processOwner struct {
	agent       string
	started     uint64
	rootPID     int32
	rootStarted uint64
	orphan      bool
}

func (r *runner) agentFrame(f domain.AppResourceFrame) {
	m := &r.agent
	if len(m.enabled) == 0 || r.recording.MonitorOff&domain.ActivityMonitor != 0 {
		return
	}
	clear(m.processes)
	clear(m.resolved)
	if m.processes == nil {
		m.processes = make(map[int32]*domain.ProcessResource)
		m.resolved = make(map[int32]processOwner)
	}
	for _, app := range f.Apps {
		for p := app.Processes; p != nil; p = p.Next {
			m.processes[p.PID] = p
		}
	}
	var resolve func(*domain.ProcessResource) processOwner
	resolve = func(p *domain.ProcessResource) processOwner {
		if a, ok := m.resolved[p.PID]; ok {
			return a
		}
		m.resolved[p.PID] = processOwner{} // break malformed parent cycles
		a := processOwner{agent: domain.AgentExecutable(p.Name)}
		if a.agent != "" {
			a.rootPID, a.rootStarted = p.PID, p.Started
		} else {
			if parent := m.processes[p.ParentPID]; parent != nil && p.ParentPID > 1 && parent.Started > 0 && parent.Started <= p.Started {
				a = resolve(parent)
			}
			if old := m.previous[p.PID]; a.agent == "" && old.agent != "" && old.rootPID != p.PID && old.started != 0 && old.started == p.Started {
				a = old
				// A short-lived launcher can exit before the owning agent.
				root := m.processes[old.rootPID]
				a.orphan = root == nil || root.Started != old.rootStarted || domain.AgentExecutable(root.Name) != old.agent
			}
		}
		a.started = p.Started
		m.resolved[p.PID] = a
		return a
	}
	groups := make(map[string]*domain.AgentLive)
	for _, p := range m.processes {
		owner := resolve(p)
		if owner.agent == "" || !r.ai.Selected(owner.agent) {
			continue
		}
		a := groups[owner.agent]
		if a == nil {
			a = &domain.AgentLive{Agent: owner.agent, Omitted: domain.AppMetrics}
			groups[owner.agent] = a
		}
		proc := domain.AgentProcess{PID: p.PID, ParentPID: p.ParentPID, Name: p.Name, Orphan: owner.orphan, Omitted: p.Omitted | r.recording.MonitorOff}
		if f.IntervalMS <= 0 || p.CPUPct < 0 || math.IsNaN(p.CPUPct) || math.IsInf(p.CPUPct, 0) {
			proc.Omitted |= domain.CPU
		}
		if proc.Omitted&domain.CPU == 0 {
			proc.CPU = min(100, p.CPUPct/float64(runtime.NumCPU()))
		}
		if proc.Omitted&domain.Memory == 0 {
			proc.Memory = p.MemBytes
			proc.IncludesRSS = p.IncludesRSS
			a.IncludesRSS = a.IncludesRSS || p.IncludesRSS
		}
		a.CPU = min(100, a.CPU+proc.CPU)
		a.Memory += proc.Memory
		a.Omitted &= proc.Omitted
		a.Processes = append(a.Processes, proc)
	}
	clear(m.processes)
	m.previous, m.resolved = m.resolved, m.previous
	if m.resolved == nil {
		m.resolved = make(map[int32]processOwner)
	}
	var live []domain.AgentLive
	for _, id := range m.enabled {
		a := groups[id]
		if a == nil {
			a = &domain.AgentLive{Agent: id, Omitted: domain.AppMetrics}
		}
		live = append(live, *a)
		r.trackRuntime(f.AtMS, a)
	}
	point := domain.SystemPoint{AtMS: f.AtMS, Refresh: r.recording.Refresh}
	if f.IntervalMS > 0 && r.recording.MonitorOff&domain.CPU == 0 {
		point.CPUPct = new(float64)
	}
	if r.recording.MonitorOff&domain.Memory == 0 {
		point.MemUsed = new(int64)
	}
	for _, a := range live {
		if len(a.Processes) > 0 {
			if a.Omitted&domain.CPU != 0 {
				point.CPUPct = nil
			}
			if a.Omitted&domain.Memory != 0 {
				point.MemUsed = nil
			}
		}
		if point.CPUPct != nil {
			*point.CPUPct = min(100, *point.CPUPct+a.CPU)
		}
		if point.MemUsed != nil {
			*point.MemUsed += a.Memory
		}
	}
	history := r.Agents.Recent
	for len(history) > 0 && history[0].AtMS <= f.AtMS-domain.RecentSpan.Milliseconds() {
		history = history[1:]
	}
	r.Agents.Recent = append(history, point)
	r.Agents.Live = live
	m.lastFrame = f.AtMS
	m.lastRefresh = r.recording.Refresh
	r.activeAgentAlerts()
}
