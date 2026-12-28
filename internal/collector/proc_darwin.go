//go:build darwin && !ios

package collector

import (
	"bufio"
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"shihen/internal/domain"
)

// rusageInfoV4 mirrors struct rusage_info_v4 in macOS <sys/resource.h>.
type rusageInfoV4 struct {
	UUID                      [16]byte
	UserTime                  uint64
	SystemTime                uint64
	PkgIdleWkups              uint64
	InterruptWkups            uint64
	Pageins                   uint64
	WiredSize                 uint64
	ResidentSize              uint64
	PhysFootprint             uint64
	ProcStartAbstime          uint64
	ProcExitAbstime           uint64
	ChildUserTime             uint64
	ChildSystemTime           uint64
	ChildPkgIdleWkups         uint64
	ChildInterruptWkups       uint64
	ChildPageins              uint64
	ChildElapsedAbstime       uint64
	DiskIOBytesRead           uint64
	DiskIOBytesWritten        uint64
	CPUTimeQosDefault         uint64
	CPUTimeQosMaintenance     uint64
	CPUTimeQosBackground      uint64
	CPUTimeQosUtility         uint64
	CPUTimeQosLegacy          uint64
	CPUTimeQosUserInitiated   uint64
	CPUTimeQosUserInteractive uint64
	BilledSystemTime          uint64
	ServicedSystemTime        uint64
	LogicalWrites             uint64
	LifetimeMaxPhysFootprint  uint64
	Instructions              uint64
	Cycles                    uint64
	BilledEnergy              uint64
	ServicedEnergy            uint64
	IntervalMaxPhysFootprint  uint64
	RunnableTime              uint64
}

type machTimebaseInfo struct {
	Numer uint32
	Denom uint32
}

const (
	rusageInfoV4Flavor = 4
	procPidPathMaxSize = 4096
)

var libproc struct {
	listAllPids  func(*int32, int32) int32
	pidInfo      func(int32, int32, uint64, unsafe.Pointer, int32) int32
	pidRusage    func(int32, int32, unsafe.Pointer) int32
	pidPath      func(int32, *byte, uint32) int32
	procName     func(int32, *byte, uint32) int32
	timebaseInfo func(*machTimebaseInfo) int32
}

var hasLibproc = sync.OnceValue(func() bool {
	return bind(purego.RTLD_DEFAULT, map[string]any{
		"proc_listallpids":   &libproc.listAllPids,
		"proc_pidinfo":       &libproc.pidInfo,
		"proc_pid_rusage":    &libproc.pidRusage,
		"proc_pidpath":       &libproc.pidPath,
		"proc_name":          &libproc.procName,
		"mach_timebase_info": &libproc.timebaseInfo,
	})
})

var machToNS = sync.OnceValue(func() float64 {
	if !hasLibproc() {
		return 1
	}
	var tb machTimebaseInfo
	if libproc.timebaseInfo(&tb) != 0 || tb.Denom == 0 {
		return 1
	}
	return float64(tb.Numer) / float64(tb.Denom)
})

type psEntry struct {
	cpuPct float64
	rss    int64
	comm   string
}

// sampleOtherUserProcs uses Apple's setuid /bin/ps (~18ms) to cover root/system processes
// (such as WindowServer, mds_stores, coreaudiod) where proc_pid_rusage returns EPERM.
func sampleOtherUserProcs(myUID int) map[int32]psEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/ps", "-Aceo", "pid=,uid=,pcpu=,rss=,comm=")
	cmd.Env = append(cmd.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	res := make(map[int32]psEntry, 64)
	scanner := bufio.NewScanner(bytes.NewReader(out))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		pid, uid, pcpu, rssKB, comm, ok := parsePSLine(line)
		if !ok || uid == myUID || pid <= 0 {
			continue
		}
		if pcpu <= 0 && rssKB <= 0 {
			continue
		}
		res[pid] = psEntry{
			cpuPct: pcpu,
			rss:    rssKB * 1024,
			comm:   comm,
		}
	}
	return res
}

func parsePSLine(line string) (pid int32, uid int, pcpu float64, rssKB int64, comm string, ok bool) {
	// Format: "<pid> <uid> <pcpu> <rss> <comm (may contain spaces)>"
	fields := make([]string, 0, 4)
	rest := line
	for range 4 {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			return 0, 0, 0, 0, "", false
		}
		sp := strings.IndexAny(rest, " \t")
		if sp < 0 {
			return 0, 0, 0, 0, "", false
		}
		fields = append(fields, rest[:sp])
		rest = rest[sp:]
	}
	comm = strings.TrimSpace(rest)
	if comm == "" {
		return 0, 0, 0, 0, "", false
	}
	p, err1 := strconv.ParseInt(fields[0], 10, 32)
	u, err2 := strconv.Atoi(fields[1])
	c, err3 := strconv.ParseFloat(fields[2], 64)
	r, err4 := strconv.ParseInt(fields[3], 10, 64)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return 0, 0, 0, 0, "", false
	}
	return int32(p), u, c, r, comm, true
}

type pidState struct {
	identity     string
	startAbstime uint64
	uuid         [16]byte
	processIdentity
	hasRusage bool
	cpuNS     uint64
	diskRead  uint64
	diskWrite uint64
	hasGPU    bool
	gpuNS     uint64
	hasNet    bool
	netRx     uint64
	netTx     uint64
}

const (
	rootProcsCacheTTL   = 6 * time.Second
	bgRootProcsCacheTTL = 30 * time.Second
	nettopDowngradeWait = 15 * time.Second
)

type darwinAppSampler struct {
	ctx               context.Context
	cfg               domain.HistorySettings
	visible           bool
	off               domain.ResourceMask
	nettop            *nettopStream
	nettopStop        context.CancelFunc
	nettopSec         int
	nettopDowngradeAt time.Time
	myUID             int
	prevAt            time.Time
	pids              map[int32]pidState
	sparePids         map[int32]pidState
	appIndex          map[string]int
	owners            map[string]processIdentity
	bundles           map[string]string
	readings          []domain.AppResource
	pidBuf            []int32
	rootProcs         map[int32]psEntry
	rootProcsAt       time.Time
	fetchRootProc     func(int) map[int32]psEntry
}

func desiredNettopSec(cfg domain.HistorySettings, visible bool) int {
	if cfg.MonitorOff&(domain.ActivityMonitor|domain.Network) != 0 {
		return 0
	}
	if visible {
		return cfg.Refresh.Seconds()
	}
	if cfg.AppsOff || cfg.AppsOmit&domain.Network != 0 {
		return 0
	}
	// Cumulative byte counters remain exact across longer steps while cutting
	// background nettop CPU and wakeups by ~4-5x.
	return max(10, cfg.Refresh.Seconds())
}

func (s *darwinAppSampler) applyNettop(seconds int) {
	if s.nettopStop != nil {
		s.nettopStop()
		s.nettopStop = nil
		s.nettop = nil
	}
	s.nettopSec = seconds
	s.nettopDowngradeAt = time.Time{}
	if seconds > 0 && s.ctx != nil && s.ctx.Err() == nil {
		child, cancel := context.WithCancel(s.ctx)
		s.nettopStop = cancel
		s.nettop = startNettop(child, seconds)
	}
}

func (s *darwinAppSampler) syncNettop(now time.Time) {
	want := desiredNettopSec(s.cfg, s.visible)
	if want == s.nettopSec {
		s.nettopDowngradeAt = time.Time{}
		return
	}
	// Upgrade immediately when a UI surface opens; debounce downgrades so quick
	// flyout toggles do not respawn nettop.
	if want > 0 && (s.nettopSec == 0 || want < s.nettopSec) {
		s.applyNettop(want)
		return
	}
	if s.nettopDowngradeAt.IsZero() {
		s.nettopDowngradeAt = now.Add(nettopDowngradeWait)
		return
	}
	if !now.Before(s.nettopDowngradeAt) {
		s.applyNettop(want)
	}
}

func (s *darwinAppSampler) configure(ctx context.Context, cfg domain.HistorySettings, visible bool) {
	first := s.ctx == nil
	s.ctx = ctx
	s.cfg = cfg
	s.off = cfg.MonitorOff
	s.visible = visible
	if first {
		s.applyNettop(desiredNettopSec(cfg, visible))
		return
	}
	s.syncNettop(time.Now())
}

func (s *darwinAppSampler) otherUserProcs(now time.Time, p *domain.SystemPoint) map[int32]psEntry {
	ttl := rootProcsCacheTTL
	if !s.visible {
		highLoad := p != nil && p.CPUPct != nil && *p.CPUPct >= 80
		if (s.cfg.AppsOff || s.cfg.AppsOmit&(domain.CPU|domain.Memory) == domain.CPU|domain.Memory) && !highLoad {
			return nil
		}
		ttl = bgRootProcsCacheTTL
	}
	if !s.rootProcsAt.IsZero() && !now.Before(s.rootProcsAt) && now.Sub(s.rootProcsAt) < ttl {
		return s.rootProcs
	}
	fetch := s.fetchRootProc
	if fetch == nil {
		fetch = sampleOtherUserProcs
	}
	s.rootProcs = fetch(s.myUID)
	s.rootProcsAt = now
	return s.rootProcs
}

func newAppSampler(ctx context.Context, cfg domain.HistorySettings) appSampler {
	off := cfg.MonitorOff
	if off&domain.ActivityMonitor != 0 {
		return &darwinAppSampler{off: off, cfg: cfg, visible: true}
	}
	return &darwinAppSampler{
		cfg:     cfg,
		visible: true,
		off:     off,
		myUID:   os.Getuid(),
		pids:    make(map[int32]pidState, 512),
	}
}

func (s *darwinAppSampler) sample(now time.Time, p *domain.SystemPoint) *domain.AppResourceFrame {
	var gpu gpuSnapshot
	if s.off&domain.GPU == 0 {
		gpu = sampleGPU(s.off&domain.ActivityMonitor == 0)
		p.GPUPct = gpu.pct
		p.GPUMemUsed = gpu.memUsed
	}

	if s.off&domain.ActivityMonitor != 0 || !hasLibproc() {
		return nil
	}

	seconds := now.Sub(s.prevAt).Seconds()
	intervalMS := now.Sub(s.prevAt).Milliseconds()
	wallMS := now.UnixMilli() - s.prevAt.UnixMilli()
	validDelta := !s.prevAt.IsZero() && intervalMS > 0 && intervalMS <= p.Refresh.MaxGap().Milliseconds() && wallMS > 0 && wallMS <= p.Refresh.MaxGap().Milliseconds()

	if s.ctx != nil {
		s.syncNettop(now)
	}
	pids := s.listPIDs()
	var netMap map[int32]netCounter
	if s.nettop != nil {
		netMap = s.nettop.snapshot()
	}
	var rootProcs map[int32]psEntry
	if s.off&(domain.CPU|domain.Memory) != domain.CPU|domain.Memory {
		rootProcs = s.otherUserProcs(now, p)
	}
	scaleNS := machToNS()

	nextPids := s.sparePids
	if nextPids == nil {
		nextPids = make(map[int32]pidState, len(pids))
	}
	clear(nextPids)
	if s.appIndex == nil {
		s.appIndex = make(map[string]int, len(pids))
	}
	if s.owners == nil {
		s.owners = make(map[string]processIdentity)
		s.bundles = make(map[string]string)
	}
	clear(s.owners)
	clear(s.bundles)
	clear(s.readings)
	s.readings = s.readings[:0]
	if cap(s.readings) < len(pids) {
		s.readings = make([]domain.AppResource, 0, len(pids)+64)
	}

	var ru rusageInfoV4
	// Cached ps, GPU and network snapshots can still contain exited processes.
	for _, pid := range pids {
		if pid <= 0 {
			continue
		}
		okRu := libproc.pidRusage(pid, rusageInfoV4Flavor, unsafe.Pointer(&ru)) == 0
		rp, okRoot := rootProcs[pid]
		g, okGPU := gpu.pids[pid]
		n, okNet := netMap[pid]
		if !okRu && !okRoot && !okGPU && !okNet {
			continue
		}

		prev, hadPrev := s.pids[pid]
		name := rp.comm
		if name == "" {
			name = g.name
		}
		if name == "" {
			name = n.name
		}
		// exec preserves PID and process start time, but replaces the image UUID.
		sameProc := hadPrev && prev.hasRusage == okRu && ((okRu && prev.startAbstime == ru.ProcStartAbstime && prev.uuid == ru.UUID) || (!okRu && name != "" && prev.identity == name))

		info := prev.processIdentity
		if !sameProc || info.appID == "" {
			info = resolveAppIdentity(pid, name, s.bundles)
		}
		if info.appID == "" {
			continue
		}
		if info.bundle != "" {
			if prior, ok := s.owners[info.bundle]; ok && prior.appID != info.appID {
				s.owners[info.bundle] = processIdentity{}
			} else {
				s.owners[info.bundle] = info
			}
		}
		st := pidState{identity: name, processIdentity: info}
		app := domain.AppResource{Name: info.processName, Omitted: s.off & domain.AppMetrics}
		if validDelta {
			app.ObservedMS = intervalMS
		}
		if !okRu {
			app.Omitted |= domain.Disk
		}
		if !okRoot && !okRu {
			app.Omitted |= domain.CPU | domain.Memory
		}

		if okRu {
			cpuNS := uint64(float64(ru.UserTime+ru.SystemTime) * scaleNS)
			st.uuid = ru.UUID
			st.startAbstime = ru.ProcStartAbstime
			st.hasRusage = true
			st.cpuNS = cpuNS
			st.diskRead = ru.DiskIOBytesRead
			st.diskWrite = ru.DiskIOBytesWritten

			if s.off&domain.Memory == 0 {
				app.MemBytes += int64(ru.PhysFootprint)
			}
			if s.off&domain.Disk == 0 {
				app.DiskReadTotal += int64(ru.DiskIOBytesRead)
				app.DiskWriteTotal += int64(ru.DiskIOBytesWritten)
			}

			if validDelta && sameProc && prev.hasRusage {
				if s.off&domain.CPU == 0 && cpuNS >= prev.cpuNS {
					dNS := cpuNS - prev.cpuNS
					app.CPUPct += 100 * float64(dNS) / (seconds * 1e9)
					app.CPUMS += int64(dNS / 1e6)
				}
				if s.off&domain.Disk == 0 && ru.DiskIOBytesRead >= prev.diskRead {
					d := int64(ru.DiskIOBytesRead - prev.diskRead)
					app.DiskReadBytes += d
					app.DiskReadBPS += float64(d) / seconds
				}
				if s.off&domain.Disk == 0 && ru.DiskIOBytesWritten >= prev.diskWrite {
					d := int64(ru.DiskIOBytesWritten - prev.diskWrite)
					app.DiskWriteBytes += d
					app.DiskWriteBPS += float64(d) / seconds
				}
			}
		} else if okRoot {
			// System/root daemon metrics from setuid /bin/ps.
			if s.off&domain.Memory == 0 {
				app.MemBytes += rp.rss
				app.IncludesRSS = true
			}
			if s.off&domain.CPU == 0 && rp.cpuPct > 0 {
				app.CPUPct += rp.cpuPct
				if validDelta {
					app.CPUMS += int64(math.Round(rp.cpuPct / 100.0 * float64(intervalMS)))
				}
			}
		}

		if okGPU {
			st.hasGPU = true
			st.gpuNS = g.ns
			if validDelta && sameProc && prev.hasGPU && g.ns >= prev.gpuNS {
				dNS := g.ns - prev.gpuNS
				app.GPUPct += 100 * float64(dNS) / (seconds * 1e9)
				app.GPUMS += int64(dNS / 1e6)
			}
		}

		if okNet {
			st.hasNet = true
			st.netRx = n.rx
			st.netTx = n.tx
			app.NetRxTotal += int64(n.rx)
			app.NetTxTotal += int64(n.tx)
			if validDelta && sameProc && prev.hasNet {
				if n.rx >= prev.netRx {
					d := int64(n.rx - prev.netRx)
					app.NetRxBytes += d
					app.NetRxBPS += float64(d) / seconds
				}
				if n.tx >= prev.netTx {
					d := int64(n.tx - prev.netTx)
					app.NetTxBytes += d
					app.NetTxBPS += float64(d) / seconds
				}
			}
		}

		nextPids[pid] = st
		// Compact the PID list in place for the second pass. A helper's
		// parent or container owner may appear later in this snapshot.
		pids[len(s.readings)] = pid
		s.readings = append(s.readings, app)
	}

	s.pids, s.sparePids = nextPids, s.pids
	s.prevAt = now

	if len(s.readings) == 0 {
		return nil
	}
	groups := newProcessGroups(s.appIndex, len(s.readings))
	for i, proc := range s.readings {
		pid := pids[i]
		state := s.pids[pid]
		// launchd can adopt children without changing their own identity.
		if parent, ok := s.pids[state.parent]; state.parent > 1 && (!ok || parent.startAbstime > state.startAbstime) {
			if bsd := shortProcessInfo(pid); bsd.parent > 0 && bsd.parent != state.parent {
				state.parent = bsd.parent
				s.pids[pid] = state
			}
		}
		host := processOwner(state, s.pids, s.owners)
		groups.add(host.appID, host.appName, pid, state.parent, proc).Started = state.startAbstime
	}
	if !validDelta {
		intervalMS = 0
	}
	return &domain.AppResourceFrame{
		AtMS:       now.UnixMilli(),
		IntervalMS: intervalMS,
		Apps:       groups.apps,
	}
}

func (s *darwinAppSampler) listPIDs() []int32 {
	// proc_listallpids takes a byte capacity but returns a PID count.
	// A full buffer may be truncated, so grow it and repeat the enumeration.
	if len(s.pidBuf) == 0 {
		s.pidBuf = make([]int32, 1024)
	}
	for {
		n := int(libproc.listAllPids(&s.pidBuf[0], int32(len(s.pidBuf)*4)))
		if n <= 0 {
			return nil
		}
		if n < len(s.pidBuf) {
			return s.pidBuf[:n]
		}
		s.pidBuf = make([]int32, 2*n)
	}
}

// appIdentityFromPath groups nested helper bundles (e.g. Chrome/Electron Helpers)
// under their outermost .app bundle so metrics roll up cleanly by application.
func appIdentityFromPath(path, fallback string) (string, string) {
	if idx := strings.Index(path, ".app/"); idx > 0 {
		bundlePath := path[:idx+4]
		name := strings.TrimSuffix(filepath.Base(bundlePath), ".app")
		if name != "" {
			return "app:" + bundlePath, name
		}
	}
	base := filepath.Base(path)
	if base != "" && base != "." && base != "/" {
		return domain.ExecutableID(path), base
	}
	name := strings.TrimSpace(fallback)
	if filepath.IsAbs(name) {
		return domain.ExecutableID(name), filepath.Base(name)
	}
	if name == "" {
		return "", ""
	}
	return "proc:" + name, name
}
