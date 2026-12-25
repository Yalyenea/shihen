//go:build (linux && !android) || windows

package collector

import (
	"context"

	"github.com/shirou/gopsutil/v4/cpu"
	"shihen/internal/domain"
)

func newAppSampler(ctx context.Context, cfg domain.HistorySettings) appSampler {
	off := cfg.MonitorOff
	s := &portableAppSampler{ctx: ctx, off: off, refresh: cfg.Refresh}
	if off&domain.GPU == 0 {
		s.gpu = createGPU(ctx)
	}
	return s
}

func cpuTimes() *cpu.TimesStat {
	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return nil
	}
	return &times[0]
}
