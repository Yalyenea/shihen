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
