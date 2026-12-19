//go:build darwin && !ios

package collector

import (
	"strconv"
	"strings"
	"sync"
)

type gpuPID struct {
	name string
	ns   uint64
}

type gpuSnapshot struct {
	pct     *float64
	memUsed *int64
	pids    map[int32]gpuPID
}

var iogpu struct {
	serviceMatching    func(string) uintptr
	getMatching        func(uint32, uintptr, *uint32) int32
	iteratorNext       func(uint32) uint32
	createCFProperty   func(uint32, uintptr, uintptr, uint32) uintptr
	getChildIterator   func(uint32, string, *uint32) int32
	objectRelease      func(uint32) int32
	cfArrayCount       func(uintptr) int64
	cfArrayAt          func(uintptr, int64) uintptr
	cfArrayTypeID      func() uintptr
	cfDictValue        func(uintptr, uintptr) uintptr
	cfDictTypeID       func() uintptr
	cfNumberValueInt64 func(uintptr, int32, *int64) bool
	cfNumberTypeID     func() uintptr
}

var hasIOGPU = sync.OnceValue(func() bool {
	return bind(coreFoundation(), map[string]any{
		"CFArrayGetCount":        &iogpu.cfArrayCount,
		"CFArrayGetValueAtIndex": &iogpu.cfArrayAt,
		"CFArrayGetTypeID":       &iogpu.cfArrayTypeID,
		"CFDictionaryGetValue":   &iogpu.cfDictValue,
		"CFDictionaryGetTypeID":  &iogpu.cfDictTypeID,
		"CFNumberGetValue":       &iogpu.cfNumberValueInt64,
		"CFNumberGetTypeID":      &iogpu.cfNumberTypeID,
	}) && bind(framework("IOKit"), map[string]any{
		"IOServiceMatching":               &iogpu.serviceMatching,
		"IOServiceGetMatchingServices":    &iogpu.getMatching,
		"IOIteratorNext":                  &iogpu.iteratorNext,
		"IORegistryEntryCreateCFProperty": &iogpu.createCFProperty,
		"IORegistryEntryGetChildIterator": &iogpu.getChildIterator,
		"IOObjectRelease":                 &iogpu.objectRelease,
	})
})

const (
	cfNumberSInt64Type = 4
	ioServicePlane     = "IOService"
)

func cfInt64(v uintptr) (int64, bool) {
	if v == 0 || cf.typeID(v) != iogpu.cfNumberTypeID() {
		return 0, false
	}
	var out int64
	if !iogpu.cfNumberValueInt64(v, cfNumberSInt64Type, &out) {
		return 0, false
	}
	return out, true
}

func cfDictLookup(dict uintptr, key string) uintptr {
	if dict == 0 || cf.typeID(dict) != iogpu.cfDictTypeID() {
		return 0
	}
	k := cfString(key)
	if k == 0 {
		return 0
	}
	defer cf.release(k)
	return iogpu.cfDictValue(dict, k)
}

func ioProperty(entry uint32, key string) uintptr {
	k := cfString(key)
	if k == 0 {
		return 0
	}
	defer cf.release(k)
	return iogpu.createCFProperty(entry, k, 0, 0)
}

// parseCreator parses IOKit IOUserClientCreator strings formatted as "pid 926, Obsidian Helper".
func parseCreator(s string) (int32, string, bool) {
	rest, ok := strings.CutPrefix(s, "pid ")
	if !ok {
		return 0, "", false
	}
	pidStr, name, ok := strings.Cut(rest, ",")
	if !ok {
		return 0, "", false
	}
	pid, err := strconv.ParseInt(strings.TrimSpace(pidStr), 10, 32)
	if err != nil || pid <= 0 {
		return 0, "", false
	}
	return int32(pid), strings.TrimSpace(name), true
}

func sampleGPU(includeApps bool) gpuSnapshot {
	if !hasIOGPU() {
		return gpuSnapshot{}
	}
	matching := iogpu.serviceMatching("IOAccelerator")
	if matching == 0 {
		return gpuSnapshot{}
	}
	var iter uint32
	// IOServiceGetMatchingServices consumes one reference to matching.
	if iogpu.getMatching(0, matching, &iter) != 0 {
		return gpuSnapshot{}
	}
	defer iogpu.objectRelease(iter)

	var (
		hasPct   bool
		maxPct   float64
		hasMem   bool
		totalMem int64
		pids     = make(map[int32]gpuPID)
	)

	for {
		accel := iogpu.iteratorNext(iter)
		if accel == 0 {
			break
		}
		func(entry uint32) {
			defer iogpu.objectRelease(entry)

			if perf := ioProperty(entry, "PerformanceStatistics"); perf != 0 {
				defer cf.release(perf)
				if v, ok := cfInt64(cfDictLookup(perf, "Device Utilization %")); ok && v >= 0 && v <= 100 {
					if !hasPct || float64(v) > maxPct {
						maxPct = float64(v)
						hasPct = true
					}
				}
				if v, ok := cfInt64(cfDictLookup(perf, "In use system memory")); ok && v >= 0 {
					totalMem += v
					hasMem = true
				}
			}

			if !includeApps {
				return
			}
			var creatorBuf [4096]byte
			var childIter uint32
			if iogpu.getChildIterator(entry, ioServicePlane, &childIter) != 0 {
				return
			}
			defer iogpu.objectRelease(childIter)

			for {
				child := iogpu.iteratorNext(childIter)
				if child == 0 {
					break
				}
				func(client uint32) {
					defer iogpu.objectRelease(client)
					creatorVal := ioProperty(client, "IOUserClientCreator")
					if creatorVal == 0 {
						return
					}
					creator := readText(creatorVal, creatorBuf[:])
					cf.release(creatorVal)
					pid, name, ok := parseCreator(creator)
					if !ok {
						return
					}
					usageVal := ioProperty(client, "AppUsage")
					if usageVal == 0 {
						return
					}
					defer cf.release(usageVal)
					if cf.typeID(usageVal) != iogpu.cfArrayTypeID() {
						return
					}
					var sumNS uint64
					for i, n := int64(0), iogpu.cfArrayCount(usageVal); i < n; i++ {
						item := iogpu.cfArrayAt(usageVal, i)
						if ns, ok := cfInt64(cfDictLookup(item, "accumulatedGPUTime")); ok && ns > 0 {
							sumNS += uint64(ns)
						}
					}
					if sumNS == 0 {
						return
					}
					cur := pids[pid]
					cur.ns += sumNS
					if cur.name == "" {
						cur.name = name
					}
					pids[pid] = cur
				}(child)
			}
		}(accel)
	}

	var out gpuSnapshot
	if hasPct {
		out.pct = new(maxPct)
	}
	if hasMem {
		out.memUsed = new(totalMem)
	}
	if len(pids) > 0 {
		out.pids = pids
	}
	return out
}
