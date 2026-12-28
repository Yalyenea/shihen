package collector

import (
	"path/filepath"
	"regexp"
	"strings"

	"shihen/internal/domain"
)

var claudeVersion = regexp.MustCompile(`/claude/versions/[0-9]+\.[0-9]+\.[0-9]+$`)

func processExecutableName(path, comm string) string {
	name := filepath.Base(path)
	// Native Claude installations resolve the executable symlink to a version.
	if strings.Contains(name, ".") && claudeVersion.MatchString(filepath.ToSlash(path)) {
		return "claude"
	}
	// An interpreter is not evidence of an agent without a specific process name.
	if comm != "" && name != comm && domain.AgentExecutable(comm) != "" && domain.AgentExecutable(name) == "" {
		return comm
	}
	return name
}

type processGroups struct {
	index   map[string]int
	apps    []domain.AppResource
	members []domain.ProcessResource
}

func newProcessGroups(index map[string]int, size int) processGroups {
	g := processGroups{index: index, apps: make([]domain.AppResource, 0, len(index)+16), members: make([]domain.ProcessResource, 0, size)}
	clear(index)
	return g
}

func (g *processGroups) add(id, name string, pid, ppid int32, proc domain.AppResource) *domain.ProcessResource {
	i, exists := g.index[id]
	if !exists {
		i = len(g.apps)
		g.index[id] = i
		g.apps = append(g.apps, domain.AppResource{AppID: id, Name: name, ObservedMS: proc.ObservedMS, Omitted: proc.Omitted})
	}
	app := &g.apps[i]
	app.Omitted &= proc.Omitted
	app.Procs++
	app.CPUPct += proc.CPUPct
	app.CPUMS += proc.CPUMS
	app.GPUPct += proc.GPUPct
	app.GPUMS += proc.GPUMS
	app.MemBytes += proc.MemBytes
	app.MemPeakBytes = app.MemBytes
	app.IncludesRSS = app.IncludesRSS || proc.IncludesRSS
	app.DiskReadBPS += proc.DiskReadBPS
	app.DiskWriteBPS += proc.DiskWriteBPS
	app.DiskReadBytes += proc.DiskReadBytes
	app.DiskWriteBytes += proc.DiskWriteBytes
	app.DiskReadTotal += proc.DiskReadTotal
	app.DiskWriteTotal += proc.DiskWriteTotal
	app.NetRxBPS += proc.NetRxBPS
	app.NetTxBPS += proc.NetTxBPS
	app.NetRxBytes += proc.NetRxBytes
	app.NetTxBytes += proc.NetTxBytes
	app.NetRxTotal += proc.NetRxTotal
	app.NetTxTotal += proc.NetTxTotal
	g.members = append(g.members, domain.ProcessResource{
		PID: pid, ParentPID: ppid, Name: proc.Name, Omitted: proc.Omitted,
		CPUPct: proc.CPUPct, GPUPct: proc.GPUPct, MemBytes: proc.MemBytes, IncludesRSS: proc.IncludesRSS,
		DiskReadBPS: proc.DiskReadBPS, DiskWriteBPS: proc.DiskWriteBPS,
		DiskReadTotal: proc.DiskReadTotal, DiskWriteTotal: proc.DiskWriteTotal,
		NetRxBPS: proc.NetRxBPS, NetTxBPS: proc.NetTxBPS, NetRxTotal: proc.NetRxTotal, NetTxTotal: proc.NetTxTotal,
		Next: app.Processes,
	})
	app.Processes = &g.members[len(g.members)-1]
	return app.Processes
}
