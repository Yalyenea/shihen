package collector

import (
	"context"
	"math"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"shihen/internal/domain"
)

var (
	pdh        = windows.NewLazySystemDLL("pdh.dll")
	pdhOpen    = pdh.NewProc("PdhOpenQueryW")
	pdhClose   = pdh.NewProc("PdhCloseQuery")
	pdhAdd     = pdh.NewProc("PdhAddEnglishCounterW")
	pdhCollect = pdh.NewProc("PdhCollectQueryData")
	pdhArray   = pdh.NewProc("PdhGetFormattedCounterArrayW")
)

type perfQuery uintptr

func openPerfQuery() perfQuery {
	var q perfQuery
	if result, _, _ := pdhOpen.Call(0, 0, uintptr(unsafe.Pointer(&q))); result != 0 {
		return 0
	}
	return q
}

func (q perfQuery) add(path string) uintptr {
	var counter uintptr
	name, _ := windows.UTF16PtrFromString(path)
	if result, _, _ := pdhAdd.Call(uintptr(q), uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&counter))); result != 0 {
		return 0
	}
	return counter
}

func (q perfQuery) collect() bool {
	result, _, _ := pdhCollect.Call(uintptr(q))
	return result == 0
}

// PDH_FMT_COUNTERVALUE_ITEM_W with its union set to doubleValue. The name
// points into the same PDH buffer and is valid only while visiting this array.
type perfItem struct {
	name   *uint16
	status uint32
	value  float64
}

func perfValues(counter uintptr, visit func(string, float64)) {
	if counter == 0 {
		return
	}
	const (
		moreData      = 0x800007d2
		doubleNoScale = 0x200 | 0x1000
	)
	var size, count uint32
	get := func(p unsafe.Pointer) uint32 {
		result, _, _ := pdhArray.Call(counter, doubleNoScale, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(p))
		return uint32(result)
	}
	if get(nil) != moreData || size == 0 || size > 32<<20 {
		return
	}
	buf := make([]uint64, (size+7)/8)
	ptr := unsafe.Pointer(&buf[0])
	if get(ptr) != 0 || uintptr(count)*unsafe.Sizeof(perfItem{}) > uintptr(len(buf))*8 {
		return
	}
	for _, v := range unsafe.Slice((*perfItem)(ptr), count) {
		// PDH_CSTATUS_VALID_DATA and PDH_CSTATUS_NEW_DATA are the only valid states.
		if v.status <= 1 && v.name != nil && v.value >= 0 && !math.IsInf(v.value, 0) {
			name := windows.UTF16PtrToString(v.name)
			if name != "_Total" {
				visit(name, v.value)
			}
		}
	}
}

func createGPU(ctx context.Context) func(*domain.SystemPoint, bool) map[int32]float64 {
	q := openPerfQuery()
	if q == 0 {
		return nil
	}
	busy := q.add(`\GPU Engine(*)\Utilization Percentage`)
	dedicated := q.add(`\GPU Adapter Memory(*)\Dedicated Usage`)
	shared := q.add(`\GPU Adapter Memory(*)\Shared Usage`)
	var mu sync.Mutex
	context.AfterFunc(ctx, func() {
		mu.Lock()
		defer mu.Unlock()
		pdhClose.Call(uintptr(q))
	})
	return func(p *domain.SystemPoint, apps bool) map[int32]float64 {
		mu.Lock()
		defer mu.Unlock()
		if ctx.Err() != nil || !q.collect() {
			return nil
		}
		var perPID map[int32]float64
		if apps {
			perPID = make(map[int32]float64)
		}
		// An engine instance is pid_N_luid_..._phys_N_eng_N_engtype_...
		// Sum each engine across processes, then use the busiest engine.
		engines := make(map[string]float64)
		perfValues(busy, func(name string, pct float64) {
			engine, ok := strings.CutPrefix(name, "pid_")
			id, engine, found := strings.Cut(engine, "_")
			if !ok || !found || !strings.HasPrefix(engine, "luid_") {
				return
			}
			engines[engine] += pct
			if apps {
				if pid, err := strconv.ParseInt(id, 10, 32); err == nil && pid > 0 {
					perPID[int32(pid)] = max(perPID[int32(pid)], min(pct, 100))
				}
			}
		})
		for _, pct := range engines {
			if p.GPUPct == nil || pct > *p.GPUPct {
				p.GPUPct = new(min(pct, 100))
			}
		}
		addMemory := func(_ string, used float64) {
			if p.GPUMemUsed == nil {
				p.GPUMemUsed = new(int64)
			}
			*p.GPUMemUsed += int64(used)
		}
		perfValues(dedicated, addMemory)
		perfValues(shared, addMemory)
		return perPID
	}
}
