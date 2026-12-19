//go:build (linux && !android) || windows

package collector

import (
	"context"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestPortableGPU(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	read := createGPU(ctx)
	if read == nil {
		t.Skip("GPU counters unavailable")
	}
	var first, point domain.SystemPoint
	read(&first, true)
	time.Sleep(300 * time.Millisecond)
	apps := read(&point, true)
	if point.GPUPct != nil {
		if *point.GPUPct < 0 || *point.GPUPct > 100 {
			t.Fatalf("invalid GPU utilization %f", *point.GPUPct)
		}
		t.Logf("GPU %.2f%%, %d clients", *point.GPUPct, len(apps))
	}
	if point.GPUMemUsed != nil {
		t.Logf("GPU memory %d bytes", *point.GPUMemUsed)
	}
	power(&point, domain.Power)
	if point.Thermal != nil {
		t.Logf("thermal %s", *point.Thermal)
	}
	if apps := read(&domain.SystemPoint{}, false); apps != nil {
		t.Fatal("per-app GPU sampling is disabled")
	}
	stop()
	var after domain.SystemPoint
	if read(&after, true) != nil || after.GPUPct != nil || after.GPUMemUsed != nil {
		t.Fatal("reading GPU after cancellation")
	}
}
