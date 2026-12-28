package service

import (
	"testing"

	"shihen/internal/domain"
)

func TestAppBatchBoundaries(t *testing.T) {
	var a aggregate
	a.recording.AppMinutes = 1
	f := domain.AppResourceFrame{AtMS: 60000, IntervalMS: 1000, Apps: []domain.AppResource{
		{AppID: "A", Name: "Editor", CPUMS: 50, GPUMS: 80},
		{AppID: "B", Name: "Worker", CPUMS: 100},
	}}
	a.appResources(f)
	first := cloneSnapshot(a.Snapshot)

	f.Apps[0], f.Apps[1] = f.Apps[1], f.Apps[0]
	f.Apps[1].Name = "Editor 2"
	a.appResources(f)
	f.Apps = f.Apps[1:]
	f.Apps[0].Omitted = domain.GPU
	a.appResources(f)
	f.AtMS += 60000
	a.appResources(f)

	rows := a.batch.AppResources
	if len(rows) != 4 || rows[0].Name != "Editor 2" || rows[0].CPUMS != 100 || rows[0].GPUMS != 160 || rows[1].CPUMS != 200 ||
		rows[2].GPUMS != 0 || rows[2].Omitted != domain.GPU || rows[3].MinuteMS != 120000 {
		t.Fatal("mixed buckets", rows)
	}
	if first.LiveApps[0].Name != "Editor" || first.LiveApps[1].Name != "Worker" || f.Apps[0].GPUMS != 80 {
		t.Fatal("mutated a published snapshot or collector frame")
	}

	a.batch = domain.Batch{}
	a.appResources(f)
	if len(a.batch.AppResources) != 1 || a.batch.AppResources[0].Samples != 1 || rows[3].Samples != 1 {
		t.Fatal("merged across flush", a.batch.AppResources)
	}
	a.batch.AppResources = nil
	a.appResources(f)
	if len(a.batch.AppResources) != 1 || a.batch.AppResources[0].Samples != 1 {
		t.Fatal("merged across clear", a.batch.AppResources)
	}
}

func TestAppHistoryResolution(t *testing.T) {
	for _, tc := range []struct{ selected, period int }{{0, 60}, {1, 1}, {15, 15}, {60, 60}} {
		cfg := domain.HistorySettings{AppMinutes: tc.selected}
		if got := cfg.AppPeriod(); got != tc.period {
			t.Fatalf("period %d: got %d minutes", tc.selected, got)
		}
	}
}
