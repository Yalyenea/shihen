//go:build linux && !android

package collector

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/unix"
	"shihen/internal/domain"
)

func newAppSampler(context.Context, domain.ResourceMask) appSampler { return nil }

func cpuTimes() *cpu.TimesStat {
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return nil
	}
	return &times[0]
}

func memoryStats(p *domain.SystemPoint) {
	if m, err := mem.VirtualMemory(); err == nil && m.Total >= m.Available {
		p.MemTotal, p.MemUsed = new(int64(m.Total)), new(int64(m.Total-m.Available))
		if m.Cached > 0 {
			p.MemCached = new(int64(m.Cached))
		}
	}
}

func diskSpace(p *domain.SystemPoint) {
	var fs unix.Statfs_t
	if err := unix.Statfs("/", &fs); err == nil && fs.Blocks > 0 && fs.Bavail <= fs.Blocks && fs.Bsize > 0 {
		total := int64(fs.Blocks) * int64(fs.Bsize)
		avail := int64(fs.Bavail) * int64(fs.Bsize)
		p.DiskTotal = new(total)
		p.DiskUsed = new(total - avail)
	}
}

func wholeDisk(id string) bool {
	_, err := os.Stat(filepath.Join("/sys/block", id, "device"))
	return err == nil
}

func network() counters {
	n := make(counters)
	stats, err := net.IOCounters(true)
	if err != nil {
		return nil
	}
	for _, s := range stats {
		if _, err := os.Stat(filepath.Join("/sys/class/net", s.Name, "device")); err == nil {
			n[s.Name] = [2]uint64{s.BytesRecv, s.BytesSent}
		}
	}
	return n
}

func power(p *domain.SystemPoint, off domain.ResourceMask) {
	if off&domain.Power == 0 {
		linuxPower(p, "/sys/class/power_supply")
	}
}
func linuxPower(p *domain.SystemPoint, root string) {
	supplies, _ := os.ReadDir(root)
	var now, total float64
	var count, measured int
	var unit string
	for _, s := range supplies {
		read := func(k string) string {
			b, _ := os.ReadFile(filepath.Join(root, s.Name(), k))
			return strings.TrimSpace(string(b))
		}
		if read("scope") == "Device" || read("present") == "0" {
			continue
		}
		switch read("type") {
		case "Mains", "USB", "USB_C", "USB_PD", "Wireless":
			if v := read("online"); v == "0" || v == "1" {
				p.OnAC = new(v == "1" || p.OnAC != nil && *p.OnAC)
			}
		case "Battery":
			count++
			switch read("status") {
			case "Charging":
				p.Charging = new(true)
			case "Discharging", "Not charging", "Full":
				if p.Charging == nil {
					p.Charging = new(false)
				}
			}
			for _, u := range []string{"energy", "charge", "capacity"} {
				var a, b float64
				var err, errorFull error
				if u == "capacity" {
					a, err = strconv.ParseFloat(read(u), 64)
					b = 100
				} else {
					a, err = strconv.ParseFloat(read(u+"_now"), 64)
					b, errorFull = strconv.ParseFloat(read(u+"_full"), 64)
				}
				if err != nil || errorFull != nil || percent(a, b) == nil {
					continue
				}
				if count > 1 && (unit != u || u == "capacity") {
					unit = "mixed"
					break
				}
				measured++
				unit = u
				now += a
				total += b
				break
			}
		}
	}
	if count == measured {
		p.BatteryPct = percent(now, total)
	}
}
