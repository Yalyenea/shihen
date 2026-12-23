package storage

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/sqlite"
	"shihen/internal/domain"
)

func TestSystemSamplesAcrossFlushesAndDays(t *testing.T) {
	s := openTest(t, ":memory:")
	ctx := t.Context()
	const hour = int64(3600000)
	// A partial first hour, two writes to its last minute, then the next day.
	base := 24*hour - 60000
	var first domain.SystemSummary
	first.Add(domain.SystemPoint{AtMS: base + 1000, CPUPct: new(100.0), GPUPct: new(0.0), MemUsed: new(int64(120)), RxBPS: new(15.0)})
	first.Add(domain.SystemPoint{AtMS: base + 3000, CPUPct: new(0.0), MemUsed: new(int64(30))})
	if err := s.Write(ctx, domain.Batch{System: []domain.SystemPoint{*first.Point()}}); err != nil {
		t.Fatal(err)
	}
	if err := s.Write(ctx, domain.Batch{System: []domain.SystemPoint{
		{AtMS: base + 16000, CPUPct: new(20.0), GPUPct: new(80.0), RxBPS: new(0.0)},
		{AtMS: base + 61000, CPUPct: new(20.0), MemUsed: new(int64(30)), RxBPS: new(9.0)},
	}}); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(ctx, domain.Window{Location: time.UTC, FromMS: base, ToMS: base + 120000})
	if err != nil {
		t.Fatal(err)
	}
	p := h.System
	if p == nil || *p.CPUPct != 35 || *p.PeakCPU != 100 || *p.GPUPct != 40 || *p.MemUsed != 60 || *p.PeakMemory != 120 || *p.RxBPS != 8 || p.TxBPS != nil {
		t.Fatalf("whole window: %+v", p)
	}
	if len(h.Hours) != 2 || len(h.Days) != 2 || *h.Hours[0].System.CPUPct != 40 || *h.Days[0].System.PeakCPU != 100 || *h.Days[1].System.PeakCPU != 20 || *h.Days[0].System.MemUsed != 75 {
		t.Fatalf("hour/day: %+v %+v", h.Hours, h.Days)
	}
}

func TestSystemV5Migration(t *testing.T) {
	ctx := t.Context()
	db, err := sqlite.Open(ctx, ":memory:", sqlite.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for i, schema := range []string{schemaV1, schemaV2, schemaV3, schemaV4, schemaV5} {
		if err := execMigration(ctx, db, schema, i+1); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Execute(ctx, `INSERT INTO sys_metrics(minute_ms,at_ms,cpu_pct,mem_used,rx_bps,thermal) VALUES(0,1,12.5,2048,0,'fair')`)
	if err != nil {
		t.Fatal(err)
	}
	if err := initialize(ctx, db, false); err != nil {
		t.Fatal(err)
	}
	s := &store{db: db}
	h, err := s.Read(ctx, domain.Window{Location: time.UTC, ToMS: 60000})
	if err != nil {
		t.Fatal(err)
	}
	p := h.System
	if p == nil || *p.CPUPct != 12.5 || *p.PeakCPU != 12.5 || *p.MemUsed != 2048 || *p.PeakMemory != 2048 || p.GPUPct != nil || *p.RxBPS != 0 || *p.Thermal != "fair" {
		t.Fatalf("migration: %+v", p)
	}
}

func TestUnequalSystemHours(t *testing.T) {
	s := openTest(t, ":memory:")
	var batch domain.Batch
	for i := range 61 {
		pct := 10.0
		if i == 20 {
			pct = 100
		}
		if i == 60 {
			pct = 70
		}
		batch.System = append(batch.System, domain.SystemPoint{AtMS: int64(i) * 60000, CPUPct: &pct})
	}
	if err := s.Write(t.Context(), batch); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(t.Context(), domain.Window{Location: time.UTC, ToMS: 61 * 60000})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(*h.System.CPUPct-760.0/61) > 1e-9 || *h.System.PeakCPU != 100 || *h.Days[0].System.CPUPct != *h.System.CPUPct {
		t.Fatalf("avg = %.2f peak = %.2f", *h.System.CPUPct, *h.System.PeakCPU)
	}
}
