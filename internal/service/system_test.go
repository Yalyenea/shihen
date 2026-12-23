package service

import (
	"testing"

	"shihen/internal/domain"
)

func TestSystemMinuteKeepsPeakAndLiveSampleSeparate(t *testing.T) {
	var a aggregate
	for i, cpu := range []float64{20, 92, 8} {
		a.ingest("sys_metrics", domain.Event{System: &domain.SystemPoint{
			AtMS: int64(i) * 2000, CPUPct: &cpu,
		}})
	}
	if len(a.batch.System) != 1 {
		t.Fatalf("got %d minutes", len(a.batch.System))
	}
	minute := a.batch.System[0].Summary()
	if minute.CPU.Count != 3 || minute.CPU.Sum != 120 || *minute.PeakCPU != 92 {
		t.Fatalf("incorrect minute: %+v", minute)
	}
	if p := a.Recent[2]; p.Samples != nil || *p.CPUPct != 8 {
		t.Fatalf("live point: %+v", p)
	}
}
