// Package remote collects short-lived, machine-wide resource readings.
// Remote samples never enter the local activity or history pipelines.
package remote

import (
	"crypto/rand"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"shihen/internal/domain"
)

// Keep an explicit wire allowlist. In particular, never serialize a Snapshot.
type sample struct {
	Info                            DeviceInfo `json:",omitzero"`
	Boot, OS                        string
	CPUCores                        int
	CPUPct, GPUPct, Load1           *float64
	GPUMemUsed                      *int64
	MemUsed, MemTotal               *int64
	DiskUsed, DiskTotal             *int64
	ReadBPS, WriteBPS, RxBPS, TxBPS *float64
}

var bootID = sync.OnceValue(func() string {
	var b []byte
	switch runtime.GOOS {
	case "linux":
		b, _ = os.ReadFile("/proc/sys/kernel/random/boot_id")
	case "darwin":
		b, _ = exec.Command("/usr/sbin/sysctl", "-n", "kern.bootsessionuuid").Output()
	}
	if len(b) == 0 {
		// Systems without a boot UUID can still recognize a loop back to this app.
		return rand.Text()
	}
	return strings.ToLower(strings.TrimSpace(string(b)))
})

func localSample(p domain.SystemPoint, off domain.ResourceMask) sample {
	v := sample{Boot: bootID(), OS: runtime.GOOS}
	if off&domain.CPU == 0 {
		v.CPUCores, v.CPUPct, v.Load1 = p.CPUCores, p.CPUPct, p.Load1
	}
	if off&domain.Memory == 0 {
		v.MemUsed, v.MemTotal = p.MemUsed, p.MemTotal
	}
	if off&domain.GPU == 0 {
		v.GPUPct, v.GPUMemUsed = p.GPUPct, p.GPUMemUsed
	}
	if off&domain.Disk == 0 {
		v.ReadBPS, v.WriteBPS, v.DiskUsed, v.DiskTotal = p.ReadBPS, p.WriteBPS, p.DiskUsed, p.DiskTotal
	}
	if off&domain.Network == 0 {
		v.RxBPS, v.TxBPS = p.RxBPS, p.TxBPS
	}
	return v
}

func (v sample) valid() bool {
	if !v.Info.valid() || len(v.Boot) > 64 || v.OS != "linux" && v.OS != "darwin" && v.OS != "windows" && v.OS != "android" || v.CPUCores < 0 || v.CPUCores > 1<<20 {
		return false
	}
	for _, n := range []*float64{v.CPUPct, v.GPUPct, v.Load1, v.ReadBPS, v.WriteBPS, v.RxBPS, v.TxBPS} {
		if n != nil && (*n < 0 || *n > 1e18 || math.IsNaN(*n)) {
			return false
		}
	}
	for _, n := range []*int64{v.GPUMemUsed, v.MemUsed, v.MemTotal, v.DiskUsed, v.DiskTotal} {
		if n != nil && (*n < 0 || *n > 1<<57) {
			return false
		}
	}
	capacity := func(used, total *int64) bool {
		return used == nil && total == nil || used != nil && total != nil && *total > 0 && *used <= *total
	}
	return capacity(v.MemUsed, v.MemTotal) && capacity(v.DiskUsed, v.DiskTotal) &&
		(v.CPUPct == nil || *v.CPUPct <= 100 && v.CPUCores > 0) && (v.GPUPct == nil || *v.GPUPct <= 100) &&
		(v.CPUPct != nil || v.MemUsed != nil || v.DiskUsed != nil || v.ReadBPS != nil || v.RxBPS != nil || v.GPUPct != nil)
}

func (v sample) point(now time.Time, refresh domain.RefreshSeconds) domain.SystemPoint {
	return domain.SystemPoint{AtMS: now.UnixMilli(), Refresh: refresh, CPUCores: v.CPUCores, CPUPct: v.CPUPct, GPUPct: v.GPUPct, Load1: v.Load1,
		GPUMemUsed: v.GPUMemUsed, MemUsed: v.MemUsed, MemTotal: v.MemTotal, DiskUsed: v.DiskUsed, DiskTotal: v.DiskTotal,
		ReadBPS: v.ReadBPS, WriteBPS: v.WriteBPS, RxBPS: v.RxBPS, TxBPS: v.TxBPS}
}

func add[T int64 | float64](dst **T, src *T) {
	if src == nil {
		return
	}
	if *dst == nil {
		*dst = new(T)
	}
	**dst += *src
}

// Count capacity only for machines that supplied a matching measurement.
// GPUs have no comparable core count, so show the mean across reporting hosts.
func combine(rows []Row) domain.SystemPoint {
	var out domain.SystemPoint
	var cpu, gpu float64
	var gpus int
	for _, row := range rows {
		p := row.Latest()
		if p == nil {
			continue
		}
		if p.CPUPct != nil && p.CPUCores > 0 {
			cpu += *p.CPUPct * float64(p.CPUCores)
			out.CPUCores += p.CPUCores
		}
		if p.GPUPct != nil {
			gpu += *p.GPUPct
			gpus++
		}
		if p.MemUsed != nil && p.MemTotal != nil {
			add(&out.MemUsed, p.MemUsed)
			add(&out.MemTotal, p.MemTotal)
		}
		if p.DiskUsed != nil && p.DiskTotal != nil {
			add(&out.DiskUsed, p.DiskUsed)
			add(&out.DiskTotal, p.DiskTotal)
		}
		add(&out.GPUMemUsed, p.GPUMemUsed)
		add(&out.ReadBPS, p.ReadBPS)
		add(&out.WriteBPS, p.WriteBPS)
		add(&out.RxBPS, p.RxBPS)
		add(&out.TxBPS, p.TxBPS)
	}
	if out.CPUCores > 0 {
		out.CPUPct = new(cpu / float64(out.CPUCores))
	}
	if gpus > 0 {
		out.GPUPct = new(gpu / float64(gpus))
	}
	return out
}
