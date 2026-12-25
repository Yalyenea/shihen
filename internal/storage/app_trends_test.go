package storage

import (
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestAppTrends(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	const hour = int64(3600000)
	w := domain.Window{FromMS: 0, ToMS: 3 * hour, Location: time.UTC}
	a := "alpha"
	b := "beta"
	first := domain.AppResourceMinute{MinuteMS: 0, AppID: a, Name: "Alpha", ObservedMS: 2000, Samples: 2, CPUMS: 500, GPUMS: 1000, MemBytesSum: 240, MemBytesMax: 150, DiskReadBytes: 2, DiskWriteBytes: 5, NetRxBytes: 30, NetTxBytes: 10}
	second := domain.AppResourceMinute{MinuteMS: 900000, AppID: a, Name: "Alpha", ObservedMS: 1000, Samples: 1, CPUMS: 1000, MemBytesSum: 60, MemBytesMax: 60, DiskReadBytes: 4, Omitted: domain.Network | domain.GPU}
	other := domain.AppResourceMinute{AppID: b, Name: "Beta", MinuteMS: hour, ObservedMS: 2000, Samples: 1, CPUMS: 0, Omitted: domain.Memory}
	if err := s.Write(ctx, domain.Batch{
		AppResources: []domain.AppResourceMinute{first, second, other},
		Sessions: []domain.Session{
			{SessionID: "1", AppID: &a, AppName: &a, Kind: "active", StartMS: hour / 2, EndMS: hour + 1000},
			{SessionID: "2", AppID: &b, AppName: &b, Kind: "unfiltered", StartMS: hour + 1000, EndMS: hour + 2000},
		},
	}); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(ctx, w)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[domain.ResourceMask]float64{
		domain.CPU: 50, domain.GPU: 50, domain.Memory: 100, domain.Disk: 11, domain.Network: 40, domain.ActivityMonitor: float64(hour / 2),
	} {
		trends, err := s.ReadAppTrends(ctx, &h, kind, []string{a, b})
		if err != nil || trends.Daily || len(trends.Values) != 2 {
			t.Fatal(kind, trends, err)
		}
		x, y := trends.Values[a], trends.Values[b]
		if len(x) != 3 || len(y) != 3 || x[0] == nil || *x[0] != want || x[2] != nil || y[2] != nil {
			t.Fatal(kind, x, y)
		}
		if kind == domain.ActivityMonitor {
			if x[1] == nil || *x[1] != 1000 || y[1] == nil || *y[1] != 1000 || y[0] == nil || *y[0] != 0 {
				t.Fatal(x, y)
			}
		} else if x[1] != nil || y[0] != nil {
			t.Fatalf("missing data reported for %v", kind)
		}
		if kind == domain.CPU && (y[1] == nil || *y[1] != 0) {
			t.Fatal("measured zero CPU lost")
		}
		if kind == domain.Memory && y[1] != nil {
			t.Fatal("unobserved memory counted")
		}
	}
	if _, err := s.RollupSystem(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	for _, end := range []int64{3 * hour, 24 * hour, 48 * hour} {
		w.ToMS = end
		h, err = s.Read(ctx, w)
		if err != nil {
			t.Fatal(err)
		}
		trends, err := s.ReadAppTrends(ctx, &h, domain.CPU, []string{a})
		if err != nil || !trends.Daily || len(trends.Values) != 1 {
			t.Fatal(trends, err)
		}
		if val := trends.Values[a][0]; (end == 3*hour && val != nil) || (end >= 24*hour && (val == nil || *val != 50)) {
			t.Fatalf("invalid daily aggregate for %d: %v", end, val)
		}
	}
}

func TestResourceIdentityAcrossUpgrade(t *testing.T) {
	for _, legacy := range []string{"proc:Editor", "proc:editor.exe"} {
		t.Run(legacy, func(t *testing.T) {
			ctx := t.Context()
			s := openTest(t, ":memory:")
			const hour = int64(3600000)
			old := domain.AppResourceMinute{AppID: legacy, Name: "Editor", ObservedMS: 1000, Samples: 1, CPUMS: 250}
			current := old
			current.AppID, current.MinuteMS, current.CPUMS = "exe:first", hour, 750
			if err := s.Write(ctx, domain.Batch{AppResources: []domain.AppResourceMinute{old, current}}); err != nil {
				t.Fatal(err)
			}
			w := domain.Window{ToMS: 2 * hour, Location: time.UTC}
			h, err := s.Read(ctx, w)
			if err != nil || len(h.SysApps) != 1 || h.SysApps[0].AppID != current.AppID || h.SysApps[0].CPUPct != 50 {
				t.Fatal(h.SysApps, err)
			}
			tr, err := s.ReadAppTrends(ctx, &h, domain.CPU, []string{current.AppID})
			v := tr.Values[current.AppID]
			if err != nil || len(v) != 2 || v[0] == nil || v[1] == nil || *v[0] != 25 || *v[1] != 75 {
				t.Fatal(v, err)
			}
			w.ToMS = hour
			h, err = s.Read(ctx, w)
			if err != nil || len(h.SysApps) != 1 || h.SysApps[0].AppID != current.AppID {
				t.Fatal(h.SysApps, err)
			}
			overlap := old
			overlap.MinuteMS = hour
			if err := s.Write(ctx, domain.Batch{AppResources: []domain.AppResourceMinute{overlap}}); err != nil {
				t.Fatal(err)
			}
			h, err = s.Read(ctx, w)
			if err != nil || len(h.SysApps) != 1 || h.SysApps[0].AppID != legacy {
				t.Fatal("concurrent names merged", h.SysApps, err)
			}
			if _, err := s.db.Execute(ctx, "DELETE FROM app_sys_metrics WHERE minute_ms=? AND app_key=(SELECT id FROM resource_apps WHERE app_id=?)", overlap.MinuteMS, legacy); err != nil {
				t.Fatal(err)
			}
			other := current
			other.AppID = "exe:second"
			if err := s.Write(ctx, domain.Batch{AppResources: []domain.AppResourceMinute{other}}); err != nil {
				t.Fatal(err)
			}
			w.ToMS = 2 * hour
			h, err = s.Read(ctx, w)
			if err != nil || len(h.SysApps) != 3 {
				t.Fatal("ambiguous legacy rows merged", h.SysApps, err)
			}
			tr, err = s.ReadAppTrends(ctx, &h, domain.CPU, []string{current.AppID, legacy})
			if err != nil || tr.Values[current.AppID][0] != nil || tr.Values[legacy][0] == nil {
				t.Fatal(tr, err)
			}
		})
	}
}

func TestForegroundResourceLink(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	const id = "org.example.Editor"
	old := domain.Session{SessionID: "old", Kind: "active", AppID: new(id), AppName: new(id), StartMS: 1, EndMS: 100}
	next := old
	next.StartMS, next.EndMS, next.SessionID, next.ResourceID = 100, 200, "new", new("exe:link")
	if err := s.Write(ctx, domain.Batch{Sessions: []domain.Session{old, next}}); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(ctx, domain.Window{ToMS: 300, Location: time.UTC})
	if err != nil || len(h.Apps) != 1 || h.Apps[0].ResourceID != "exe:link" || h.Apps[0].ActiveMS != 199 {
		t.Fatal(h.Apps, err)
	}
	h, err = s.Read(ctx, domain.Window{ToMS: 100, Location: time.UTC})
	if err != nil || len(h.Apps) != 1 || h.Apps[0].ResourceID != "exe:link" {
		t.Fatal(h.Apps, err)
	}
	next.SessionID, next.StartMS, next.EndMS, next.ResourceID = "other", 200, 300, new("exe:other")
	if err := s.Write(ctx, domain.Batch{Sessions: []domain.Session{next}}); err != nil {
		t.Fatal(err)
	}
	h, err = s.Read(ctx, domain.Window{ToMS: 300, Location: time.UTC})
	if err != nil || len(h.Apps) != 1 || h.Apps[0].ResourceID != "" || !h.Apps[0].ResourceAmbiguous {
		t.Fatal(h.Apps, err)
	}
}

func TestResourceIdentityOverlappingRollup(t *testing.T) {
	ctx := t.Context()
	s := openTest(t, ":memory:")
	const hour = int64(3600000)
	old := domain.AppResourceMinute{AppID: "proc:Editor", Name: "Editor", Samples: 1, ObservedMS: 1000, CPUMS: 200}
	now := old
	now.AppID, now.MinuteMS = "exe:new", hour
	if err := s.Write(ctx, domain.Batch{AppResources: []domain.AppResourceMinute{old, now}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Execute(ctx, "UPDATE app_sys_metrics SET rollup_end_ms=? WHERE minute_ms=0", 24*hour); err != nil {
		t.Fatal(err)
	}
	h, err := s.Read(ctx, domain.Window{ToMS: 24 * hour, Location: time.UTC})
	if err != nil || len(h.SysApps) != 2 {
		t.Fatalf("overlapping intervals merged: %v %v", h.SysApps, err)
	}
}
