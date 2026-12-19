package collector

import (
	"net"
	"path/filepath"
	"sync"
	"unsafe"

	"github.com/shirou/gopsutil/v4/disk"
	gnet "github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/windows"
	"shihen/internal/domain"
)

// PERFORMANCE_INFORMATION reports physical memory and the system cache in pages.
type performanceInfo struct {
	size                    uint32
	_                       [3]uintptr
	total, available, cache uintptr
	_                       [3]uintptr
	pageSize                uintptr
	_                       [3]uint32
}

var (
	getPerformanceInfo      = windows.NewLazySystemDLL("psapi.dll").NewProc("GetPerformanceInfo")
	queryMemoryNotification = windows.NewLazySystemDLL("kernel32.dll").NewProc("QueryMemoryResourceNotification")
	lowMemoryNotification   = sync.OnceValue(func() uintptr {
		// One process-lifetime handle for LowMemoryResourceNotification.
		h, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("CreateMemoryResourceNotification").Call(0)
		return h
	})
)

func memoryStats(p *domain.SystemPoint) {
	var info performanceInfo
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getPerformanceInfo.Call(uintptr(unsafe.Pointer(&info)), uintptr(info.size))
	if ok == 0 || info.pageSize == 0 || info.total == 0 || info.available > info.total {
		return
	}
	p.MemTotal = new(int64(info.total * info.pageSize))
	p.MemUsed = new(int64((info.total - info.available) * info.pageSize))
	p.MemCached = new(int64(info.cache * info.pageSize))

	if h := lowMemoryNotification(); h != 0 {
		var low int32
		if ok, _, _ := queryMemoryNotification.Call(h, uintptr(unsafe.Pointer(&low))); ok != 0 {
			state := "normal"
			if low != 0 {
				state = "warning"
			}
			p.MemPressure = &state
		}
	}
}

func diskSpace(p *domain.SystemPoint) {
	dir, err := windows.GetWindowsDirectory()
	if err != nil {
		return
	}
	if usage, err := disk.Usage(filepath.VolumeName(dir) + "\\"); err == nil && usage.Total > 0 && usage.Used <= usage.Total {
		p.DiskTotal, p.DiskUsed = new(int64(usage.Total)), new(int64(usage.Used))
	}
}

// gopsutil on Windows already selects fixed drives.
func wholeDisk(string) bool { return true }

func network() counters {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	stats, err := gnet.IOCounters(true)
	if err != nil {
		return nil
	}
	out := make(counters)
	for _, iface := range interfaces {
		if iface.Flags&(net.FlagLoopback|net.FlagUp) != net.FlagUp {
			continue
		}
		for _, s := range stats {
			if s.Name == iface.Name {
				out[s.Name] = [2]uint64{s.BytesRecv, s.BytesSent}
				break
			}
		}
	}
	return out
}

var getSystemPowerStatus = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

type systemPowerStatus struct {
	ac, flags, percent, saver byte
	remaining, full           uint32
}

func power(p *domain.SystemPoint, off domain.ResourceMask) {
	if off&domain.Thermal == 0 {
		p.Thermal = thermalState()
	}
	if off&domain.Power != 0 {
		return
	}
	var s systemPowerStatus
	if ok, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return
	}
	s.apply(p)
}

type thermalQuery struct {
	mu      sync.Mutex
	query   perfQuery
	reasons uintptr
}

var winThermal = sync.OnceValue(func() *thermalQuery {
	q := openPerfQuery()
	if q == 0 {
		return nil
	}
	reasons := q.add(`\Thermal Zone Information(*)\Throttle Reasons`)
	if reasons == 0 {
		pdhClose.Call(uintptr(q))
		return nil
	}
	return &thermalQuery{query: q, reasons: reasons}
})

func thermalState() *string {
	// This process-wide query holds a single counter. Sample only when enabled.
	t := winThermal()
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var state *string
	if t.query.collect() {
		perfValues(t.reasons, func(_ string, v float64) {
			if int(v)&1 != 0 {
				state = new("serious")
			} else if state == nil {
				state = new("nominal")
			}
		})
	}
	return state
}

func (s systemPowerStatus) apply(p *domain.SystemPoint) {
	if s.ac <= 1 {
		p.OnAC = new(s.ac == 1)
	}
	p.LowPower = new(s.saver == 1)
	if s.flags == 255 || s.flags&128 != 0 {
		return
	}
	p.Charging = new(s.flags&8 != 0)
	if s.percent <= 100 {
		p.BatteryPct = new(float64(s.percent))
	}
	if s.ac == 0 && s.remaining != ^uint32(0) && s.remaining >= 60 {
		p.BatteryMin = new(int(s.remaining / 60))
	}
}
