package storage

import (
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestLoadHistoryBoundaries(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	cpu := domain.LoadEvent{Kind: domain.LoadCPU, StartMS: 1000, PeakMS: 8000, EndMS: 15000, Peak: 92, AppName: "Editor", AppValue: 385.5}
	gpu := domain.LoadEvent{Kind: domain.LoadGPU, StartMS: 1000, PeakMS: 4000, EndMS: 13000, Peak: 95}
	save := func(events ...domain.LoadEvent) {
		t.Helper()
		if err := s.Write(ctx, domain.Batch{Anomalies: events}); err != nil {
			t.Fatal(err)
		}
	}
	get := func(lo, hi int64) []domain.LoadEvent {
		t.Helper()
		h, err := s.Read(ctx, domain.Window{FromMS: lo, ToMS: hi, Location: time.UTC})
		if err != nil {
			t.Fatal(err)
		}
		return h.Anomalies
	}
	save(cpu, gpu)
	cpu.EndMS, cpu.PeakMS, cpu.Peak = 24000, 20000, 99
	save(cpu)
	if rows := get(0, 30000); len(rows) != 2 || rows[0] != cpu || rows[1] != gpu {
		t.Fatal(rows)
	}
	if rows := get(4000, 20000); len(rows) != 1 || rows[0] != gpu {
		t.Fatal(rows)
	}
	if n, err := s.CountBefore(ctx, 20000); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if err := s.Prune(ctx, 20000); err != nil {
		t.Fatal(err)
	}
	if rows := get(0, 30000); len(rows) != 1 || rows[0] != cpu {
		t.Fatal(rows)
	}
	if err := s.Clear(ctx, "system"); err != nil {
		t.Fatal(err)
	}
	if rows := get(0, 30000); len(rows) != 0 {
		t.Fatal(rows)
	}
}
