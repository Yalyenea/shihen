//go:build linux && !android

package collector

import (
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/mem"
	"github.com/shirou/gopsutil/v4/net"
	"golang.org/x/sys/unix"
	"shihen/internal/domain"
)

func memoryStats(p *domain.SystemPoint) {
	p.MemStallPct = memoryPSI(sysText("/proc/pressure/memory"))
	if m, err := mem.VirtualMemory(); err == nil && m.Total >= m.Available {
		p.MemTotal, p.MemUsed = new(int64(m.Total)), new(int64(m.Total-m.Available))
		if m.Cached > 0 {
			p.MemCached = new(int64(m.Cached))
		}
	}
}

func memoryPSI(data string) *float64 {
	for line := range strings.SplitSeq(data, "\n") {
		if fields, ok := strings.CutPrefix(line, "some "); ok {
			for field := range strings.FieldsSeq(fields) {
				if value, ok := strings.CutPrefix(field, "avg10="); ok {
					if pct, err := strconv.ParseFloat(value, 64); err == nil && pct >= 0 && pct <= 100 {
						return &pct
					}
				}
			}
		}
	}
	return nil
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
		if profile := sysText("/sys/firmware/acpi/platform_profile"); profile != "" {
			p.LowPower = new(profile == "low-power")
		} else if epp := sysText("/sys/devices/system/cpu/cpufreq/policy0/energy_performance_preference"); epp != "" {
			p.LowPower = new(epp == "power")
		}
	}
	if off&domain.Thermal == 0 {
		p.Thermal = linuxThermal("/sys/class/thermal")
	}
}

func sysText(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

// Compare each sensor only to its own firmware trip points, in millidegrees.
func linuxThermal(root string) *string {
	zones, _ := filepath.Glob(filepath.Join(root, "thermal_zone*"))
	worst := -1
	for _, dir := range zones {
		temp, err := strconv.Atoi(sysText(filepath.Join(dir, "temp")))
		if err != nil || temp <= 0 || sysText(filepath.Join(dir, "mode")) == "disabled" {
			continue
		}
		trips, _ := filepath.Glob(filepath.Join(dir, "trip_point_*_temp"))
		for _, path := range trips {
			threshold, err := strconv.Atoi(sysText(path))
			if err != nil || threshold <= 0 {
				continue
			}
			var level int
			switch sysText(strings.TrimSuffix(path, "temp") + "type") {
			case "active", "passive":
				level = 1
			case "hot":
				level = 2
			case "critical":
				level = 3
			default:
				continue
			}
			worst = max(worst, 0)
			if temp >= threshold {
				worst = max(worst, level)
			}
		}
	}
	if worst < 0 {
		return nil
	}
	return new([...]string{"nominal", "fair", "serious", "critical"}[worst])
}

func linuxPower(p *domain.SystemPoint, root string) {
	supplies, _ := os.ReadDir(root)
	var now, total float64
	var count, measured int
	var unit string
	for _, s := range supplies {
		read := func(k string) string {
			return sysText(filepath.Join(root, s.Name(), k))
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
			state := read("status")
			switch state {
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
				if count == 1 {
					p.BatteryMin = linuxBatteryMinutes(read, state, unit, a, b)
				}
				break
			}
		}
	}
	if count == measured {
		p.BatteryPct = percent(now, total)
	}
	if count > 1 {
		p.BatteryMin = nil
	}
}

func linuxBatteryMinutes(read func(string) string, state, unit string, now, full float64) *int {
	prefix, left := "time_to_empty_", now
	switch state {
	case "Charging":
		prefix, left = "time_to_full_", full-now
	case "Discharging":
	default:
		return nil
	}
	for _, k := range []string{"avg", "now"} {
		if sec, err := strconv.ParseInt(read(prefix+k), 10, 64); err == nil && sec >= 60 && sec < 10000*60 {
			return new(int(sec / 60))
		}
	}
	// Match µWh with µW, or µAh with µA. A percentage alone has no time scale.
	var key string
	switch unit {
	case "energy":
		key = "power_now"
	case "charge":
		key = "current_now"
	default:
		return nil
	}
	rate, err := strconv.ParseFloat(read(key), 64)
	if err == nil && rate > 0 {
		if minutes := math.Round(60 * left / rate); minutes >= 1 && minutes < 10000 {
			return new(int(minutes))
		}
	}
	return nil
}
