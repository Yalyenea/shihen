package service

import (
	"testing"

	"shihen/internal/domain"
)

func TestLoadEpisodeAttribution(t *testing.T) {
	var a aggregate
	sample := func(at int64, cpu float64) {
		a.ingest("sys_metrics", domain.Event{System: &domain.SystemPoint{AtMS: at, CPUPct: &cpu}})
	}
	apps := func(at int64, name string) {
		a.ingest("sys_metrics", domain.Event{AppResources: &domain.AppResourceFrame{AtMS: at, IntervalMS: 2000, Apps: []domain.AppResource{
			{Name: "missing", Omitted: domain.CPU, CPUPct: 700},
			{Name: name, CPUPct: 250}, {Name: "other", CPUPct: 10},
		}}})
	}
	sample(1000, 99)
	sample(3000, 15)
	sample(5000, 92)
	sample(25000, 96) // no continuity through sleep
	apps(24000, "stale")
	sample(27000, 99)
	apps(27000, "peak")
	for ms := int64(29000); ms <= 33000; ms += 2000 {
		sample(ms, 95)
		apps(ms, "late")
	}
	if len(a.batch.Anomalies) != 0 {
		t.Fatal("short spike", a.batch.Anomalies)
	}
	sample(35000, 95)
	sample(37000, 94)
	want := domain.LoadEvent{StartMS: 25000, EndMS: 37000, PeakMS: 27000, Kind: domain.LoadCPU, Peak: 99, AppName: "peak", AppValue: 250}
	if len(a.batch.Anomalies) != 1 || a.batch.Anomalies[0] != want {
		t.Fatal(a.batch.Anomalies)
	}
	a.batch = domain.Batch{}
	sample(39000, 100)
	apps(37000, "previous")
	if len(a.batch.Anomalies) != 1 || a.batch.Anomalies[0].AppName != "" || a.batch.Anomalies[0].StartMS != want.StartMS {
		t.Fatal("stale attribution", a.batch.Anomalies)
	}
	apps(39000, "later")
	if a.batch.Anomalies[0].AppName != "later" {
		t.Fatal(a.batch.Anomalies)
	}
}

func TestLoadPrivacyAndClear(t *testing.T) {
	for _, cfg := range []domain.HistorySettings{{SystemOff: true}, {SystemOmit: domain.CPU | domain.Memory}, {MonitorOff: domain.CPU | domain.Memory}, {AppsOff: true}, {AppsOmit: domain.CPU | domain.Memory}, {MonitorOff: domain.ActivityMonitor}} {
		var r runner
		r.recording = cfg
		for _, at := range []int64{1000, 11000} {
			r.ingest("sys_metrics", domain.Event{System: &domain.SystemPoint{AtMS: at, Refresh: 10, CPUPct: new(99.0), MemPressure: new("critical")}})
			r.ingest("sys_metrics", domain.Event{AppResources: &domain.AppResourceFrame{AtMS: at, IntervalMS: 10000, Apps: []domain.AppResource{{Name: "private", MemBytes: 100, CPUPct: 95}}}})
		}
		expected := 2
		if cfg.SystemOff || cfg.SystemOmit != 0 || cfg.MonitorOff&domain.CPU != 0 {
			expected = 0
		}
		if len(r.batch.Anomalies) != expected {
			t.Fatalf("%+v: %+v", cfg, r.batch.Anomalies)
		}
		for _, event := range r.batch.Anomalies {
			if event.AppName != "" || event.AppValue != 0 {
				t.Fatal("persisted disabled app metric", event)
			}
		}
		r.clearMemory("system")
		if len(r.batch.Anomalies) > 0 || r.load != (loadTracker{}) {
			t.Fatal(r.batch.Anomalies, r.load)
		}
	}
}
