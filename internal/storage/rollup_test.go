package storage

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestSystemRollupTiers(t *testing.T) {
	ctx := t.Context()
	loc, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	// Both occurrences of 01:00 on the 25-hour day must remain distinct.
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, loc)
	window := domain.Window{Location: loc, FromMS: start.UnixMilli(), ToMS: start.AddDate(0, 0, 1).UnixMilli()}
	path := filepath.Join(t.TempDir(), "tiers.db")
	s := openTest(t, path)
	var batch domain.Batch
	for i, minute := range []int{60, 62, 69, 120} {
		at := start.Add(time.Duration(minute) * time.Minute).UnixMilli()
		p := domain.SystemPoint{AtMS: at + 100, CPUPct: new(float64(10 + i)), MemUsed: new(int64(200 - i))}
		if i == 0 {
			p.Charging = new(true)
			p.Thermal = new("fair")
			p.GPUPct = new(80.0)
		}
		batch.System = append(batch.System, p)
		r := domain.AppResourceMinute{MinuteMS: at, AppID: "editor", Name: "Editor", ObservedMS: 1000, Samples: 2, CPUMS: 125, MemBytesSum: 300, MemBytesMax: 200, NetTxBytes: 100, DiskReadBytes: int64(i)}
		if i == 1 {
			r.Omitted = domain.CPU | domain.Memory
		}
		batch.AppResources = append(batch.AppResources, r)
	}
	if err := s.Write(ctx, batch); err != nil {
		t.Fatal(err)
	}
	before, err := s.Read(ctx, window)
	if err != nil || len(before.Hours) != 25 || len(before.SysApps) != 1 {
		t.Fatal(err, before.SysApps)
	}
	for _, test := range []struct {
		age          int
		system, apps int64
		work         bool
	}{
		{6, 4, 4, false}, {7, 3, 3, true}, {29, 3, 3, false}, {30, 2, 2, true}, {60, 2, 2, false},
	} {
		now := start.AddDate(0, 0, test.age)
		more, err := s.RollupSystem(ctx, now)
		if err != nil || more != test.work {
			t.Fatalf("age %d: more=%t err=%v", test.age, more, err)
		}
		stats, err := s.Stats(ctx)
		if err != nil || stats.SystemRows != test.system || stats.AppSysRows != test.apps {
			t.Fatalf("age %d: %+v %v", test.age, stats, err)
		}
		h, err := s.Read(ctx, window)
		if err != nil || !reflect.DeepEqual(h, before) {
			t.Fatalf("changed full-day history at age %d: %v, %+v", test.age, err, h.SysApps)
		}
		if test.age == 7 {
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
			s = openTest(t, path)
		}
	}
	part := window
	part.FromMS += 61 * 60000
	h, err := s.Read(ctx, part)
	if err != nil || !h.PartialSystem || len(h.SysApps) != 0 || h.System == nil || *h.System.CPUPct != 13 || h.System.Charging != nil {
		t.Fatalf("partial: %v %+v", err, h.System)
	}
	part = window
	part.ToMS -= 60000
	h, err = s.Read(ctx, part)
	if err != nil || !h.PartialSystem || len(h.SysApps) != 0 {
		t.Fatal("counted whole-day app totals in a partial window", err)
	}
	if err := s.Prune(ctx, window.ToMS); err != nil {
		t.Fatal(err)
	}
	h, err = s.Read(ctx, window)
	if err != nil || h.System != nil || len(h.SysApps) != 0 {
		t.Fatal("rollups escaped retention", err)
	}
}

func TestRollupFailureIsAtomic(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	if err := s.Write(ctx, domain.Batch{
		System:       []domain.SystemPoint{{AtMS: 1}, {AtMS: 60001}},
		AppResources: []domain.AppResourceMinute{{AppID: "a", Samples: 1}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Execute(ctx, "CREATE TRIGGER reject BEFORE INSERT ON app_sys_metrics BEGIN SELECT RAISE(ABORT,'reject'); END"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RollupSystem(ctx, now); err == nil {
		t.Fatal("expected rejected insert")
	}
	if st, err := s.Stats(ctx); err != nil || st.SystemRows != 2 || st.AppSysRows != 1 {
		t.Fatal(st, err)
	}
	if _, err := s.db.Execute(ctx, "DROP TRIGGER reject"); err != nil {
		t.Fatal(err)
	}
	if more, err := s.RollupSystem(ctx, now); err != nil || !more {
		t.Fatal(more, err)
	}
	if st, err := s.Stats(ctx); err != nil || st.SystemRows != 1 || st.AppSysRows != 1 {
		t.Fatal(st, err)
	}
}

func TestSpaceWithOverflowAndFreePages(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, filepath.Join(t.TempDir(), "space.db"))
	check := func() domain.StorageSpace {
		t.Helper()
		st, err := s.Stats(ctx)
		if err != nil {
			t.Fatal(err)
		}
		v := st.Space
		if v.Apps+v.Keys+v.System+v.AppSystem+v.AIUsage+v.Quotas+v.Accounts+v.Other+v.Free != st.SizeBytes-st.JournalBytes {
			t.Fatalf("space mismatch: %+v", st)
		}
		return v
	}
	initial := check()
	// Cross a pointer-map boundary and exercise both kinds of overflow pointer.
	if _, err := s.db.Execute(ctx, "INSERT INTO ai_cursor VALUES('a','b',hex(zeroblob(2097152)),1,1)"); err != nil {
		t.Fatal(err)
	}
	full := check()
	if full.AIUsage-initial.AIUsage < 4<<20-4096 || full.Keys != initial.Keys {
		t.Fatal(initial, full)
	}
	if _, err := s.db.Execute(ctx, "DELETE FROM ai_cursor"); err != nil {
		t.Fatal(err)
	}
	free := check()
	if free.AIUsage != initial.AIUsage || free.Free != full.AIUsage-initial.AIUsage {
		t.Fatal(free, full)
	}
	for range 4 {
		more, err := s.RollupSystem(ctx, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
	}
	if v := check(); v.Free >= free.Free || v.AIUsage != initial.AIUsage {
		t.Fatal(v)
	}
}

func TestRollupSkippedMidnight(t *testing.T) {
	// Santiago advances directly from 23:59 to 01:00 on this date.
	loc, err := time.LoadLocation("America/Santiago")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 9, 6, 1, 0, 0, 0, loc)
	end := time.Date(2026, 9, 7, 0, 0, 0, 0, loc)
	ctx := t.Context()
	s := openTest(t, ":memory:")
	var b domain.Batch
	for _, at := range []time.Time{start.Add(-time.Minute), start, end.Add(-time.Minute), end} {
		b.AppResources = append(b.AppResources, domain.AppResourceMinute{MinuteMS: at.UnixMilli(), AppID: "a", Samples: 1, CPUMS: 10, ObservedMS: 100})
	}
	if err := s.Write(ctx, b); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		more, err := s.RollupSystem(ctx, end.AddDate(0, 0, 45))
		if err != nil {
			t.Fatal(err)
		}
		if !more {
			break
		}
	}
	h, err := s.Read(ctx, domain.Window{Location: loc, FromMS: start.UnixMilli(), ToMS: end.UnixMilli()})
	if err != nil || h.PartialSystem || len(h.SysApps) != 1 || h.SysApps[0].CPUMS != 20 {
		t.Fatal(err, h.PartialSystem, h.SysApps)
	}
	if got := domain.RetentionCutoff(end, 2); got != start.UnixMilli() {
		t.Fatalf("cutoff %v, want %v", time.UnixMilli(got).In(loc), start)
	}
}
