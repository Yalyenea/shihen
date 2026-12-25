//go:build linux && !android

package collector

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

func createGPU(ctx context.Context) func(*domain.SystemPoint, bool) map[int32]float64 {
	var drm drmSampler
	return func(p *domain.SystemPoint, apps bool) map[int32]float64 {
		if ctx.Err() != nil {
			return nil
		}
		linuxGPU(p, "/sys/class/drm")
		if !apps {
			return nil
		}
		drm.refresh = p.Refresh
		return drm.sample(ctx, time.Now())
	}
}

type drmDescriptor struct {
	pid  int32
	path string
}

type drmEngine struct {
	device, client, engine string
}

type drmTime struct {
	pid int32
	ns  uint64
}

type drmSampler struct {
	refresh              domain.RefreshSeconds
	lastScan, lastSample time.Time
	fds                  []drmDescriptor
	prev                 map[drmEngine]drmTime
}

// DRM may expose several descriptors for a single client. Keep only one
// counter per client and engine, even if a descriptor was inherited.
func readDRMEngines(text string, pid int32, dst map[drmEngine]drmTime) {
	var device, client string
	for line := range strings.SplitSeq(text, "\n") {
		key, value, _ := strings.Cut(line, ":")
		switch key {
		case "drm-pdev":
			device = strings.TrimSpace(value)
		case "drm-client-id":
			client = strings.TrimSpace(value)
		}
	}
	if device == "" || client == "" {
		return
	}
	for line := range strings.SplitSeq(text, "\n") {
		if !strings.HasPrefix(line, "drm-engine-") {
			continue
		}
		name, value, _ := strings.Cut(line, ":")
		n, ok := strings.CutSuffix(strings.TrimSpace(value), " ns")
		if !ok {
			continue
		}
		key := drmEngine{device, client, name}
		if _, seen := dst[key]; seen {
			continue
		}
		if ns, err := strconv.ParseUint(n, 10, 64); err == nil {
			dst[key] = drmTime{pid, ns}
		}
	}
}

func (s *drmSampler) sample(ctx context.Context, now time.Time) map[int32]float64 {
	// Discovery walks all descriptors. Between scans read only known DRM clients.
	if now.Sub(s.lastScan) >= 10*time.Second {
		s.lastScan = now
		s.fds = s.fds[:0]
		paths, _ := filepath.Glob("/proc/[0-9]*/fd/*")
		for _, path := range paths {
			if ctx.Err() != nil {
				return nil
			}
			target, err := os.Readlink(path)
			if err != nil || !strings.HasPrefix(target, "/dev/dri/") {
				continue
			}
			dir := filepath.Dir(filepath.Dir(path))
			pid, err := strconv.ParseInt(filepath.Base(dir), 10, 32)
			if err == nil {
				s.fds = append(s.fds, drmDescriptor{int32(pid), filepath.Join(dir, "fdinfo", filepath.Base(path))})
			}
		}
	}
	current := make(map[drmEngine]drmTime)
	for _, fd := range s.fds {
		readDRMEngines(sysText(fd.path), fd.pid, current)
	}
	interval := now.Sub(s.lastSample)
	prev := s.prev
	s.prev, s.lastSample = current, now
	if interval <= 0 || interval > s.refresh.MaxGap() {
		return nil
	}
	busy := make(map[int32]float64)
	for key, t := range current {
		if old, ok := prev[key]; ok && old.pid == t.pid && t.ns >= old.ns {
			busy[t.pid] += 100 * float64(t.ns-old.ns) / float64(interval)
		}
	}
	for pid, pct := range busy {
		busy[pid] = min(pct, 100)
	}
	return busy
}

func linuxGPU(p *domain.SystemPoint, root string) {
	cards, _ := filepath.Glob(filepath.Join(root, "card[0-9]*"))
	for _, card := range cards {
		if _, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(card), "card")); err != nil {
			continue
		}
		dir := filepath.Join(card, "device")
		if sysText(filepath.Join(dir, "power/runtime_status")) == "suspended" {
			continue
		}
		load, err := strconv.ParseUint(sysText(filepath.Join(dir, "gpu_busy_percent")), 10, 8)
		if err == nil && load <= 100 && (p.GPUPct == nil || float64(load) > *p.GPUPct) {
			p.GPUPct = new(float64(load))
		}
		used, err := strconv.ParseInt(sysText(filepath.Join(dir, "mem_info_vram_used")), 10, 64)
		if err == nil && used >= 0 {
			if p.GPUMemUsed == nil {
				p.GPUMemUsed = new(int64)
			}
			*p.GPUMemUsed += used
		}
	}
}
