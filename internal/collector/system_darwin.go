//go:build darwin && !ios

package collector

import (
	"encoding/binary"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/shirou/gopsutil/v4/cpu"
	"golang.org/x/sys/unix"
	"shihen/internal/domain"
)

// vmStatistics64Rev1 mirrors struct vm_statistics64 (rev1, 38 natural_t) in <mach/vm_statistics.h>.
type vmStatistics64Rev1 struct {
	FreeCount               uint32
	ActiveCount             uint32
	InactiveCount           uint32
	WireCount               uint32
	ZeroFillCount           uint64
	Reactivations           uint64
	Pageins                 uint64
	Pageouts                uint64
	Faults                  uint64
	CowFaults               uint64
	Lookups                 uint64
	Hits                    uint64
	Purges                  uint64
	PurgeableCount          uint32
	SpeculativeCount        uint32
	Decompressions          uint64
	Compressions            uint64
	Swapins                 uint64
	Swapouts                uint64
	CompressorPageCount     uint32
	ThrottledCount          uint32
	ExternalPageCount       uint32
	InternalPageCount       uint32
	TotalUncompressedInComp uint64
}

const (
	hostCPULoadInfo   = 3
	hostVMInfo64      = 4
	hostVMInfo64Count = uint32(unsafe.Sizeof(vmStatistics64Rev1{}) / 4)
)

var machHost struct {
	host     uint32
	hostStat func(uint32, int32, unsafe.Pointer, *uint32) int32
}

var hasMachHost = sync.OnceValue(func() bool {
	var hostSelf func() uint32
	if !bind(purego.RTLD_DEFAULT, map[string]any{
		"mach_host_self":    &hostSelf,
		"host_statistics64": &machHost.hostStat,
	}) {
		return false
	}
	// Each mach_host_self call adds a send right. Keep one for the process.
	machHost.host = hostSelf()
	return machHost.host != 0
})

func cpuTimes() *cpu.TimesStat {
	if !hasMachHost() {
		return nil
	}
	// HOST_CPU_LOAD_INFO returns user, system, idle and nice ticks, in that order.
	var ticks [4]uint32
	count := uint32(len(ticks))
	if machHost.hostStat(machHost.host, hostCPULoadInfo, unsafe.Pointer(&ticks), &count) != 0 || count != uint32(len(ticks)) {
		return nil
	}
	return &cpu.TimesStat{
		User:   float64(ticks[0]) / cpu.ClocksPerSec,
		System: float64(ticks[1]) / cpu.ClocksPerSec,
		Idle:   float64(ticks[2]) / cpu.ClocksPerSec,
		Nice:   float64(ticks[3]) / cpu.ClocksPerSec,
	}
}

var totalRAMBytes = sync.OnceValue(func() int64 {
	v, err := unix.SysctlUint64("hw.memsize")
	if err != nil || v == 0 {
		return 0
	}
	return int64(v)
})

// memoryStats separates file cache from used memory.
// Used = App (internal - purgeable) + Wired + Compressed; Cached = external + purgeable.
func memoryStats(p *domain.SystemPoint) {
	total := totalRAMBytes()
	if total <= 0 || !hasMachHost() {
		return
	}
	var st vmStatistics64Rev1
	count := hostVMInfo64Count
	if machHost.hostStat(machHost.host, hostVMInfo64, unsafe.Pointer(&st), &count) != 0 {
		return
	}
	pageSize := int64(os.Getpagesize())
	if pageSize <= 0 {
		pageSize = 16384
	}
	var appPages int64
	if st.InternalPageCount > st.PurgeableCount {
		appPages = int64(st.InternalPageCount - st.PurgeableCount)
	}
	appBytes := appPages * pageSize
	wiredBytes := int64(st.WireCount) * pageSize
	compBytes := int64(st.CompressorPageCount) * pageSize
	cachedBytes := int64(st.ExternalPageCount+st.PurgeableCount) * pageSize
	used := min(appBytes+wiredBytes+compBytes, total)

	p.MemTotal = new(total)
	p.MemUsed = new(used)
	p.MemApp = new(appBytes)
	p.MemWired = new(wiredBytes)
	p.MemCompressed = new(compBytes)
	p.MemCached = new(cachedBytes)
	if level, err := unix.SysctlUint32("kern.memorystatus_vm_pressure_level"); err == nil {
		// macOS NOTE_MEMORYSTATUS_PRESSURE_* flags.
		switch level {
		case 1:
			p.MemPressure = new("normal")
		case 2:
			p.MemPressure = new("warning")
		case 4:
			p.MemPressure = new("critical")
		}
	}
}

func diskSpace(p *domain.SystemPoint) {
	// On APFS macOS, /System/Volumes/Data shares the container pool and reports true user-available blocks via Bavail.
	var fs unix.Statfs_t
	err := unix.Statfs("/System/Volumes/Data", &fs)
	if err != nil {
		err = unix.Statfs("/", &fs)
	}
	if err == nil && fs.Blocks > 0 && fs.Bavail <= fs.Blocks && fs.Bsize > 0 {
		total := int64(fs.Blocks) * int64(fs.Bsize)
		avail := int64(fs.Bavail) * int64(fs.Bsize)
		p.DiskTotal = new(total)
		p.DiskUsed = new(total - avail)
	}
}

// gopsutil on Darwin already selects whole IOMedia objects.
func wholeDisk(id string) bool { return strings.HasPrefix(id, "disk") }

var sysctl func(*int32, uint32, *byte, *uintptr, uintptr, uintptr) int32
var hasSysctl = sync.OnceValue(func() bool { return bind(purego.RTLD_DEFAULT, map[string]any{"sysctl": &sysctl}) })

func network() counters {
	if !hasSysctl() {
		return nil
	}
	mib := [6]int32{unix.CTL_NET, unix.AF_ROUTE, 0, 0, unix.NET_RT_IFLIST2, 0}
	var size uintptr
	if sysctl(&mib[0], 6, nil, &size, 0, 0) != 0 || size == 0 || size > 16<<20 {
		return nil
	}
	b := make([]byte, size)
	if sysctl(&mib[0], 6, &b[0], &size, 0, 0) != 0 || size > uintptr(len(b)) {
		return nil
	}
	return interfaces(b[:size])
}

func interfaces(b []byte) counters {
	out := counters{}
	const header = int(unsafe.Sizeof(unix.IfMsghdr2{}))
	for len(b) >= 4 {
		n := int(binary.NativeEndian.Uint16(b))
		if n < 4 || n > len(b) {
			return nil
		}
		msg := b[:n]
		b = b[n:]
		if msg[3] != unix.RTM_IFINFO2 || n < header+8 {
			continue
		}
		var h unix.IfMsghdr2
		copy(unsafe.Slice((*byte)(unsafe.Pointer(&h)), header), msg)
		// The link-layer sockaddr follows the header. Only BSD enN hardware ports.
		link := msg[header:]
		end := 8 + int(link[5])
		if end > len(link) || h.Data.Type != unix.IFT_ETHER || h.Flags&unix.IFF_UP == 0 {
			continue
		}
		name := string(link[8:end])
		if !strings.HasPrefix(name, "en") {
			continue
		}
		if _, err := strconv.ParseUint(name[2:], 10, 32); err == nil {
			out[name] = [2]uint64{h.Data.Ibytes, h.Data.Obytes}
		}
	}
	return out
}

var iops struct {
	info         func() uintptr
	list, source func(uintptr) uintptr
	desc, value  func(uintptr, uintptr) uintptr
	count        func(uintptr) int64
	at           func(uintptr, int64) uintptr
	number       func(uintptr, int32, *float64) bool
	boolean      func(uintptr) bool
}
var hasPower = sync.OnceValue(func() bool {
	return bind(coreFoundation(), map[string]any{
		"CFArrayGetCount": &iops.count, "CFArrayGetValueAtIndex": &iops.at,
		"CFDictionaryGetValue": &iops.value, "CFNumberGetValue": &iops.number, "CFBooleanGetValue": &iops.boolean,
	}) && bind(framework("IOKit"), map[string]any{
		"IOPSCopyPowerSourcesInfo": &iops.info, "IOPSCopyPowerSourcesList": &iops.list,
		"IOPSGetProvidingPowerSourceType": &iops.source, "IOPSGetPowerSourceDescription": &iops.desc,
	})
})

var procInfo struct {
	infoCls     objc.Class
	selInfo     objc.SEL
	selThermal  objc.SEL
	selLowPower objc.SEL
}

var hasProcessInfo = sync.OnceValue(func() bool {
	if poolClass() == 0 {
		return false
	}
	procInfo.infoCls = objc.GetClass("NSProcessInfo")
	procInfo.selInfo = objc.RegisterName("processInfo")
	procInfo.selThermal = objc.RegisterName("thermalState")
	procInfo.selLowPower = objc.RegisterName("isLowPowerModeEnabled")
	return procInfo.infoCls != 0
})

func thermalStateName(state int64) string {
	switch state {
	case 0:
		return "nominal"
	case 1:
		return "fair"
	case 2:
		return "serious"
	case 3:
		return "critical"
	default:
		return ""
	}
}

func processState(p *domain.SystemPoint, off domain.ResourceMask) {
	if !hasProcessInfo() {
		return
	}
	withAutoreleasePool(func() {
		info := objc.ID(procInfo.infoCls).Send(procInfo.selInfo)
		if info == 0 {
			return
		}
		if off&domain.Thermal == 0 {
			if name := thermalStateName(objc.Send[int64](info, procInfo.selThermal)); name != "" {
				p.Thermal = new(name)
			}
		}
		if off&domain.Power == 0 {
			p.LowPower = new(objc.Send[bool](info, procInfo.selLowPower))
		}
	})
}

func batteryMinutes(v float64) *int {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v >= 10000 {
		return nil
	}
	mins := int(math.Round(v))
	if mins <= 0 || mins >= 10000 {
		return nil
	}
	return new(mins)
}

func power(p *domain.SystemPoint, off domain.ResourceMask) {
	processState(p, off)
	if off&domain.Power != 0 || !hasPower() {
		return
	}
	info := iops.info()
	if info == 0 {
		return
	}
	defer cf.release(info)
	switch text(iops.source(info)) {
	case "AC Power":
		p.OnAC = new(true)
	case "Battery Power", "UPS Power":
		p.OnAC = new(false)
	}
	list := iops.list(info)
	if list == 0 {
		return
	}
	defer cf.release(list)
	for i, n := int64(0), iops.count(list); i < n; i++ {
		desc := iops.desc(info, iops.at(list, i))
		if desc == 0 {
			continue
		}
		lookup := func(name string) uintptr {
			key := cfString(name)
			if key == 0 {
				return 0
			}
			defer cf.release(key)
			return iops.value(desc, key)
		}
		if text(lookup("Type")) != "InternalBattery" {
			continue
		}
		if charging := lookup("Is Charging"); charging != 0 {
			p.Charging = new(iops.boolean(charging))
		}
		a, b := lookup("Current Capacity"), lookup("Max Capacity")
		var value, total float64
		if a != 0 && b != 0 && iops.number(a, 6, &value) && iops.number(b, 6, &total) {
			p.BatteryPct = percent(value, total)
		}
		var timeKey string
		switch {
		case p.Charging != nil && *p.Charging:
			timeKey = "Time to Full Charge"
		case p.OnAC == nil || !*p.OnAC:
			timeKey = "Time to Empty"
		}
		if timeKey != "" {
			if raw := lookup(timeKey); raw != 0 {
				var mins float64
				if iops.number(raw, 6, &mins) {
					p.BatteryMin = batteryMinutes(mins)
				}
			}
		}
		return
	}
}
