package service

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"shihen/internal/domain"
)

type testStore struct {
	domain.AppTrendReader
	domain.QuotaTrendReader
	writes    []domain.Batch
	prunes    []int64
	rollups   atomic.Int32
	aiRollups atomic.Int32
	clears    []string
	exports   []string
	closed    int
	fail      error
}

func (s *testStore) ReadAgentSpace(context.Context, int64) ([]domain.AgentReading, error) {
	return nil, nil
}
func (s *testStore) LastStorageAlerts(context.Context, int64) ([]domain.AgentAlert, error) {
	return nil, nil
}
func (s *testStore) LoadCursors(_ context.Context, source string) ([]domain.Cursor, error) {
	return []domain.Cursor{{Source: source, Position: 7}}, nil
}
func (s *testStore) CountBefore(context.Context, int64) (int64, error) { return 0, nil }
func (s *testStore) Prune(_ context.Context, beforeMS int64) error {
	s.prunes = append(s.prunes, beforeMS)
	return nil
}
func (s *testStore) RollupAI(context.Context, time.Time) error {
	s.aiRollups.Add(1)
	return nil
}
func (s *testStore) CompactQuotas(context.Context, time.Time) (bool, error) { return false, nil }
func (s *testStore) RollupSystem(context.Context, time.Time) (bool, error) {
	return s.rollups.Add(1) == 1, nil
}
func (s *testStore) RecordStorageDay(context.Context, time.Time) error { return nil }
func (s *testStore) Stats(_ context.Context) (domain.DBStats, error) {
	return domain.DBStats{Path: "/tmp/test.db", SizeBytes: 4096, AppRows: int64(len(s.writes))}, nil
}
func (s *testStore) Clear(_ context.Context, scope string) error {
	s.clears = append(s.clears, scope)
	return nil
}
func (s *testStore) Export(_ context.Context, _ domain.Window, format, path string) error {
	s.exports = append(s.exports, format+":"+path)
	return nil
}
func (s *testStore) Close() error { s.closed++; return nil }
func (s *testStore) ReadActivity(context.Context, time.Time) ([]domain.ActivityDay, error) {
	return nil, nil
}
func (s *testStore) ReadAITokens(_ context.Context, w domain.Window) (domain.TokenUsage, error) {
	return domain.TokenUsage{Range: w.Range}, nil
}
func (s *testStore) ReadTray(_ context.Context, w domain.Window, q domain.TrayQuery) (domain.History, error) {
	return domain.History{Window: w}, nil
}
func (s *testStore) Read(_ context.Context, w domain.Window) (domain.History, error) {
	return domain.History{Window: w, AI: []domain.AITotal{{Requests: new(int64(len(s.writes)))}}}, nil
}
func (s *testStore) ReadDashboard(ctx context.Context, w domain.Window) (domain.History, error) {
	return s.Read(ctx, w)
}
func (s *testStore) Write(ctx context.Context, b domain.Batch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.writes = append(s.writes, b)
	return s.fail
}

type testSource struct {
	id  string
	run func(context.Context, []domain.Cursor, func(domain.Event) error) error
}

func (c testSource) ID() string { return c.id }
func (c testSource) Run(ctx context.Context, cs []domain.Cursor, emit func(domain.Event) error) error {
	return c.run(ctx, cs, emit)
}

func latest(t *testing.T, e *Engine) *domain.Snapshot {
	t.Helper()
	synctest.Wait()
	select {
	case s := <-e.Updates():
		if s != nil {
			return s
		}
	default:
	}
	t.Fatal("expected a snapshot")
	return nil
}

func TestDashboard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		source := testSource{"app_usage", func(ctx context.Context, cs []domain.Cursor, emit func(domain.Event) error) error {
			if len(cs) != 1 || cs[0].Position != 7 || cs[0].Source != "app_usage" {
				t.Error("cursor not restored")
			}
			emit(domain.Event{Status: &domain.Status{Capability: "foreground", State: domain.Active}})
			emit(domain.Event{Foreground: &domain.Foreground{ObservedAt: time.Now(), AppID: "A", IdleMS: new(int64(0))}})
			emit(domain.Event{System: &domain.SystemPoint{AtMS: time.Now().UnixMilli(), Load1: new(2.0)}})
			<-ctx.Done()
			return nil
		}}
		e := New(db, []domain.Collector{source})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		first := latest(t, e)
		if cap(e.Updates()) != 1 || first.History == nil || first.Selected != domain.Today || first.LastCommitMS != 0 {
			t.Fatalf("initial: %+v", first)
		}
		time.Sleep(time.Second)
		s := latest(t, e)
		if s.LastCommitMS == 0 || *s.History.AI[0].Requests != 1 || s.Current.AppID != "A" || s.Status[0].Source != "app_usage" {
			t.Fatalf("first commit: %+v", s)
		}
		previousHistory := s.History
		*s.Recent[0].Load1 = 9
		s.Current.AppID = "altered"
		s.Status[0].Source = "altered"
		time.Sleep(time.Second)
		next := latest(t, e)
		if next.History != previousHistory || next.Current.AppID != "A" || *next.Recent[0].Load1 != 2 || *next.History.AI[0].Requests != 1 || next.Status[0].Source != "app_usage" {
			t.Fatal("snapshots alias engine memory")
		}
		time.Sleep(time.Second)
		synctest.Wait()
		e.Select(domain.Days7)
		e.Select(domain.Days30)
		if f := latest(t, e); f.Selected != domain.Days30 || f.History.Window.Range != domain.Days30 {
			t.Fatalf("wrong range: %+v", f)
		}
		for range 2 {
			if err := e.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if db.closed != 1 || len(db.writes) != 2 || len(db.writes[1].Sessions) != 1 {
			t.Fatalf("shutdown: %+v", db)
		}
		sess := db.writes[1].Sessions[0]
		if len(db.writes[0].Sessions) != 1 || db.writes[0].Sessions[0].SessionID != sess.SessionID || db.writes[0].Sessions[0].EndMS-sess.StartMS != 1000 {
			t.Fatal("first live session did not persist across flushes")
		}
		if sess.EndMS-sess.StartMS != 3000 || sess.Kind != "active" {
			t.Fatalf("open session: %+v", sess)
		}
		if _, ok := <-e.Updates(); ok {
			t.Fatal("stream still open")
		}
	})
}

func TestMonitorChoicesOnStartup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		keys := testSource{"key_stats", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			_ = emit(domain.Event{Status: &domain.Status{Capability: "keyboard", State: domain.Active}})
			<-ctx.Done()
			return nil
		}}
		db := new(testStore)
		e := New(db, []domain.Collector{keys})
		e.SetKeyboard(true)
		e.SetHistory(domain.HistorySettings{MonitorOff: domain.ActivityMonitor})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !latest(t, e).KeyboardEnabled {
			t.Fatal("saved keyboard setting missing from initial snapshot")
		}
		time.Sleep(time.Second)
		if f := latest(t, e); len(f.Status) != 1 || f.Status[0].State != domain.Active {
			t.Fatal("keyboard did not start independently of app monitoring")
		}
		if err := e.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestKeyboardToggleAndDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		starts := 0
		running := false
		keys := testSource{"key_stats", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			if running {
				t.Error("overlapping keyboard collectors")
			}
			starts++
			running = true
			defer func() { running = false }()
			emit(domain.Event{Status: &domain.Status{Capability: "keyboard", State: domain.NeedsPermission}})
			<-ctx.Done()
			return emit(domain.Event{Keys: &domain.KeyMinute{ObservedMS: 100, Counts: domain.KeyCounts{Shortcut: 1}, Chords: [6]int64{1}}})
		}}
		e := New(db, []domain.Collector{keys})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		if latest(t, e).KeyboardEnabled || starts != 0 {
			t.Fatal("keyboard enabled by default")
		}
		e.SetKeyboard(true)
		synctest.Wait()
		time.Sleep(time.Second)
		if f := latest(t, e); !f.KeyboardEnabled || f.Status[0].State != domain.NeedsPermission {
			t.Fatalf("missing badge: %+v", f)
		}
		e.SetKeyboard(false)
		if latest(t, e).KeyboardEnabled || running {
			t.Fatal("keyboard still running")
		}
		e.SetKeyboard(true)
		synctest.Wait()
		if err := e.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if starts != 2 || running || len(db.writes) != 1 || len(db.writes[0].Keys) != 1 {
			t.Fatalf("starts=%d writes=%+v", starts, db.writes)
		}
		if k := db.writes[0].Keys[0]; k.Chords[0] != 2 || k.ObservedMS != 200 || k.Counts.Total() != 2 {
			t.Fatalf("lost final counters: %+v", k)
		}
	})
}

func TestQuotaOnlyImportIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		src := testSource{"ai:test", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			for _, page := range []*domain.AIPage{
				{Quotas: make([]domain.Quota, 256)},
				{Cursors: make([]domain.Cursor, 256)},
			} {
				if err := emit(domain.Event{AI: page}); err != nil {
					return err
				}
			}
			<-ctx.Done()
			return nil
		}}
		e := New(db, []domain.Collector{src})
		e.SetAI(domain.AISettings{}.WithAgent("test", true))
		e.SetRetentionDays(0)
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(t.Context())
		synctest.Wait()
		if len(db.writes) != 2 || len(db.writes[0].AI.Quotas) != 256 || len(db.writes[1].AI.Cursors) != 256 {
			t.Fatal("import accumulated until the timed flush", len(db.writes))
		}
	})
}

func TestAIFlushSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		ai := testSource{"ai:test", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			page := domain.AIPage{Usage: make([]domain.Usage, 256), Cursors: []domain.Cursor{{Position: 8}}, Quotas: []domain.Quota{{Scope: "weekly", AtMS: time.Now().UnixMilli()}}}
			for i := range page.Usage {
				page.Usage[i].AtMS = time.Now().UnixMilli()
			}
			emit(domain.Event{AI: &page})
			emit(domain.Event{AI: &domain.AIPage{Usage: page.Usage[:1]}})
			<-ctx.Done()
			return nil
		}}
		e := New(db, []domain.Collector{ai})
		e.SetAI(domain.AISettings{}.WithAgent("test", true))
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		s := latest(t, e)
		if *s.History.AI[0].Requests != 1 {
			t.Fatal("missing early refresh")
		}
		time.Sleep(14 * time.Second)
		if latest(t, e).LastCommitMS != s.LastCommitMS {
			t.Fatal("wrote before deadline")
		}
		time.Sleep(time.Second)
		if *latest(t, e).History.AI[0].Requests != 2 {
			t.Fatal("no periodic commit")
		}
		if err := e.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(db.writes) != 2 || len(db.writes[1].AI.Usage) != 1 {
			t.Fatal("unexpected flush size")
		}
		p := db.writes[0].AI
		if len(p.Usage) != 256 || p.Usage[0].Source != "ai:test" || p.Cursors[0].Source != "ai:test" || p.Quotas[0].Source != "ai:test" {
			t.Fatal("incomplete page")
		}
	})
}

func TestContinuityAndRecent(t *testing.T) {
	var a aggregate
	start := time.Now()
	sample := func(sec int, id string, idle *int64) {
		a.foreground(domain.Foreground{ObservedAt: start.Add(time.Duration(sec) * time.Second), AppID: id, IdleMS: idle})
	}
	active := new(int64(0))
	sample(0, "A", active)
	sample(1, "A", active)
	sample(2, "B", active)
	sample(3, "B", new(int64(300000)))
	sample(4, "B", active)
	sample(5, "B", active)
	sample(15, "C", nil)
	sample(16, "", nil)
	ss := a.batch.Sessions
	if len(ss) != 5 || ss[0].EndMS-ss[0].StartMS != 2000 || !ss[1].Switched || ss[2].Kind != "idle" || ss[2].AppID != nil || ss[3].Switched || ss[3].EndMS-ss[3].StartMS != 1000 || ss[4].Kind != "unfiltered" || ss[4].Switched || a.Current != nil {
		t.Fatalf("segments: %+v", ss)
	}
	for i := range 130 {
		a.ingest("sys_metrics", domain.Event{System: &domain.SystemPoint{AtMS: int64(i) * 1000}})
	}
	if len(a.Recent) != 120 || a.Recent[0].AtMS != 10000 || len(a.batch.System) != 3 {
		t.Fatal("bad recent buffer or downsampling")
	}
	a.recording.AppMinutes = 1
	a.ingest("sys_metrics", domain.Event{AppResources: &domain.AppResourceFrame{
		AtMS: 62000, IntervalMS: 2000,
		Apps: []domain.AppResource{
			{AppID: "app:A", Name: "A", CPUMS: 200, GPUMS: 50, MemBytes: 100 << 20, DiskReadBytes: 512, NetRxBytes: 1024},
			{AppID: "proc:tiny", Name: "tiny", MemBytes: 1 << 20},
		},
	}})
	a.ingest("sys_metrics", domain.Event{AppResources: &domain.AppResourceFrame{
		AtMS: 64000, IntervalMS: 2000,
		Apps: []domain.AppResource{
			{AppID: "app:A", Name: "A", CPUMS: 300, GPUMS: 70, MemBytes: 140 << 20, DiskWriteBytes: 256, NetTxBytes: 2048},
		},
	}})
	if len(a.LiveApps) != 1 || len(a.batch.AppResources) != 1 {
		t.Fatalf("app resource aggregation: live=%+v batch=%+v", a.LiveApps, a.batch.AppResources)
	}
	r := a.batch.AppResources[0]
	if r.MinuteMS != 60000 || r.Samples != 2 || r.ObservedMS != 4000 || r.CPUMS != 500 || r.GPUMS != 120 || r.MemBytesMax != 140<<20 || r.DiskReadBytes != 512 || r.DiskWriteBytes != 256 || r.NetRxBytes != 1024 || r.NetTxBytes != 2048 {
		t.Fatalf("unexpected merged minute: %+v", r)
	}
}

func TestWriteFailureVisible(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := &testStore{fail: errors.New("disk full")}
		src := testSource{"sys_metrics", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			return emit(domain.Event{System: &domain.SystemPoint{AtMS: time.Now().UnixMilli()}})
		}}
		e := New(db, []domain.Collector{src})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		f := latest(t, e)
		if f.Status[0].State != domain.Error || f.LastCommitMS != 0 {
			t.Fatalf("failed commit: %+v", f)
		}
		if err := e.Shutdown(t.Context()); !errors.Is(err, db.fail) || len(db.writes) != 2 || db.closed != 1 {
			t.Fatalf("shutdown: %v %+v", err, db)
		}
	})
}

type blockedStore struct{ testStore }

func (s *blockedStore) Write(ctx context.Context, _ domain.Batch) error {
	<-ctx.Done()
	return ctx.Err()
}

func TestShutdownDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(blockedStore)
		src := testSource{"sys_metrics", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			<-ctx.Done()
			return emit(domain.Event{System: &domain.SystemPoint{AtMS: time.Now().UnixMilli()}})
		}}
		e := New(db, []domain.Collector{src})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := e.Shutdown(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("shutdown: %v", err)
		}
		synctest.Wait()
		if db.closed != 1 {
			t.Fatalf("closed %d times", db.closed)
		}
	})
}

func TestRetentionIdleOpsAndCollectorRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		var runs atomic.Int32
		flaky := testSource{"sys_metrics", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			n := runs.Add(1)
			if n == 1 {
				return errors.New("boom")
			}
			_ = emit(domain.Event{Status: &domain.Status{Capability: "system", State: domain.Active}})
			<-ctx.Done()
			return nil
		}}
		e := New(db, []domain.Collector{flaky})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		initSnap := latest(t, e)
		if initSnap.IdleMinutes != 5 || initSnap.RetentionDays != 365 || len(db.prunes) != 1 {
			t.Fatalf("defaults: idle=%d ret=%d prunes=%d", initSnap.IdleMinutes, initSnap.RetentionDays, len(db.prunes))
		}

		// Clamp idle and reduce retention triggers immediate prune.
		e.SetIdleMinutes(120)
		e.SetRetentionDays(30)
		snap := latest(t, e)
		if snap.IdleMinutes != 60 || snap.RetentionDays != 30 || len(db.prunes) != 2 {
			t.Fatalf("updated prefs: idle=%d ret=%d prunes=%d", snap.IdleMinutes, snap.RetentionDays, len(db.prunes))
		}

		// RetentionDays=0 keeps forever (no prune).
		e.SetRetentionDays(0)
		snap = latest(t, e)
		if snap.RetentionDays != 0 || len(db.prunes) != 2 {
			t.Fatalf("keep forever: ret=%d prunes=%d", snap.RetentionDays, len(db.prunes))
		}

		// Stats, Export, Clear route cleanly through engine.
		st, err := e.Stats(t.Context())
		if err != nil || st.SizeBytes != 4096 {
			t.Fatalf("stats: %+v %v", st, err)
		}
		if err := e.Export(t.Context(), domain.Window{}, "json", "/tmp/x.json"); err != nil || len(db.exports) != 1 {
			t.Fatalf("export: %v %v", err, db.exports)
		}
		if err := e.Clear(t.Context(), "all"); err != nil || len(db.clears) != 1 || db.clears[0] != "all" {
			t.Fatalf("clear: %v %v", err, db.clears)
		}

		// Failed collector restarts after 5s backoff and clears error status on recovery.
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if runs.Load() != 2 {
			t.Fatalf("expected collector restart after 5s backoff, runs=%d", runs.Load())
		}
		if err := e.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
	})
}

func TestAICollectionSwitches(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		var runs, active [2]int
		makeAgent := func(i int, id string) testSource {
			return testSource{id, func(ctx context.Context, resume []domain.Cursor, emit func(domain.Event) error) error {
				if active[i] != 0 {
					t.Error("overlapping collectors", id)
				}
				if runs[i] > 0 && resume[len(resume)-1].Position != 9 {
					t.Error("lost pending cursor", id)
				}
				runs[i]++
				active[i]++
				defer func() { active[i]-- }()
				emit(domain.Event{AI: &domain.AIPage{Cursors: []domain.Cursor{{Position: 9}}, Usage: []domain.Usage{{EventID: "usage", AtMS: time.Now().UnixMilli()}}}})
				emit(domain.Event{Status: &domain.Status{State: domain.Active, Capability: "usage"}})
				<-ctx.Done()
				return ctx.Err()
			}}
		}
		e := New(db, []domain.Collector{makeAgent(0, "ai:agy"), makeAgent(1, "ai:qoder")})
		var cfg domain.AISettings
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if runs != [2]int{} {
			t.Fatal("started without opt-in", runs)
		}
		set := func(want [2]int) {
			t.Helper()
			e.SetAI(cfg)
			synctest.Wait()
			if active != want {
				t.Fatal("active", active, "want", want)
			}
		}
		cfg.Disabled = true
		cfg = cfg.WithAgent("qoder", true)
		set([2]int{})
		cfg.Disabled = false
		set([2]int{0, 1})
		cfg = cfg.WithAgent("agy", true)
		set([2]int{1, 1})
		cfg = cfg.WithAgent("qoder", false)
		set([2]int{1, 0})
		cfg.Disabled = true
		set([2]int{})
		if s := latest(t, e); len(s.Status) != 0 {
			t.Fatal(s.Status)
		}
		cfg.Disabled = false
		set([2]int{1, 0})
		if err := e.Shutdown(t.Context()); err != nil {
			t.Fatal(err)
		}
		if runs != [2]int{2, 1} || len(db.clears) > 0 || len(db.writes) != 1 || len(db.writes[0].AI.Usage) != 3 {
			t.Fatal(runs, db)
		}
	})
}

func TestRecordingKeepsLiveData(t *testing.T) {
	var a aggregate
	now := time.Date(2026, 12, 19, 9, 1, 0, 0, time.Local)
	point := domain.SystemPoint{AtMS: now.UnixMilli(), CPUPct: new(23.0), Load1: new(1.0), MemUsed: new(int64(345)), RxBPS: new(45.0)}
	frame := domain.AppResourceFrame{AtMS: point.AtMS, IntervalMS: 1000, Apps: []domain.AppResource{{AppID: "app", Name: "Editor", CPUMS: 100, GPUMS: 50, MemBytes: 128 << 20, DiskReadBytes: 52, NetRxBytes: 130}}}
	emit := func() {
		a.ingest("app_usage", domain.Event{Foreground: &domain.Foreground{ObservedAt: now, AppID: "app"}})
		a.ingest("sys_metrics", domain.Event{System: &point})
		a.ingest("sys_metrics", domain.Event{AppResources: &frame})
	}
	a.recording = domain.HistorySettings{MonitorOff: domain.ActivityMonitor}
	emit()
	if a.Current != nil || len(a.LiveApps) != 0 || len(a.batch.AppResources) != 0 || len(a.Recent) != 1 {
		t.Fatal("disabled app monitoring leaked app data or suppressed system metrics")
	}
	a = aggregate{}
	a.recording = domain.HistorySettings{SystemOff: true, AppsOff: true, ActivityOff: true}
	emit()
	now = now.Add(time.Second)
	emit()
	if a.pending() || a.Current == nil || len(a.Recent) != 2 || len(a.LiveApps) != 1 {
		t.Fatal("live/history isolation", a.batch)
	}
	a.recording = domain.HistorySettings{SystemOmit: domain.CPU | domain.Network, AppsOmit: domain.Memory | domain.Disk | domain.GPU, KeyCodesOff: true, ShortcutsOff: true}
	emit()
	frame.AtMS += 60000
	emit()
	if len(a.batch.AppResources) != 1 || len(a.batch.System) != 1 {
		t.Fatal(a.batch)
	}
	p, r := a.batch.System[0], a.batch.AppResources[0]
	if p.CPUPct != nil || p.Load1 != nil || p.RxBPS != nil || p.MemUsed == nil || a.Recent[2].CPUPct == nil {
		t.Fatal(p)
	}
	if r.MemBytesSum != 0 || r.MemBytesMax != 0 || r.GPUMS != 0 || r.DiskReadBytes != 0 || r.NetRxBytes != 260 || r.CPUMS != 200 || a.LiveApps[0].MemBytes == 0 {
		t.Fatal(r)
	}
	a.ingest("key_stats", domain.Event{Keys: &domain.KeyMinute{ObservedMS: 1, Counts: domain.KeyCounts{Alpha: 2}, KeyCodes: map[int]int64{1: 2}, Combos: map[string]int64{"⌘C": 1}, Chords: [6]int64{1}}})
	k := a.batch.Keys[0]
	if k.Counts.Alpha != 2 || len(k.KeyCodes)+len(k.Combos) != 0 || k.Chords[0] != 0 {
		t.Fatal(k)
	}
}

func TestWriteRetryResumesWithoutRestart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := &testStore{fail: errors.New("busy")}
		src := testSource{"sys_metrics", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			return emit(domain.Event{System: &domain.SystemPoint{AtMS: time.Now().UnixMilli(), CPUPct: new(60.0)}})
		}}
		e := New(db, []domain.Collector{src})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		if latest(t, e).LastCommitMS != 0 || len(db.writes) != 1 {
			t.Fatal("failed commit marked successful")
		}
		db.fail = nil
		time.Sleep(restartBackoffs[0] - time.Second)
		if stats, err := e.Stats(t.Context()); err != nil || stats.AppRows != 1 {
			t.Fatal("retried early", err, stats)
		}
		time.Sleep(time.Second)
		f := latest(t, e)
		if f.LastCommitMS == 0 || len(db.writes) != 2 || len(db.writes[1].System) != 1 || *db.writes[1].System[0].CPUPct != 60 {
			t.Fatal("failed batch was lost")
		}
		for _, s := range f.Status {
			if s.State == domain.Error {
				t.Fatal("stale failure", s)
			}
		}
		if err := e.Shutdown(t.Context()); err != nil || len(db.writes) != 2 {
			t.Fatal(err, "repeated commit")
		}
	})
}

type calendarStore struct {
	testStore
	reads int
}

func (s *calendarStore) ReadActivity(context.Context, time.Time) ([]domain.ActivityDay, error) {
	s.reads++
	if len(s.clears) > 0 {
		return nil, errors.New("read failed")
	}
	return []domain.ActivityDay{{Keystrokes: 1}}, nil
}
func (s *calendarStore) Clear(ctx context.Context, scope string) error {
	s.testStore.Clear(ctx, scope)
	return domain.ErrClearCompact
}

func TestTrayDefersDashboardReads(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(calendarStore)
		e := New(db, nil)
		e.SetView(false, false, domain.TrayQuery{})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(context.Background())
		if s := latest(t, e); len(s.History.AI) != 0 || db.reads != 0 {
			t.Fatal("background loaded dashboard")
		}
		e.SetView(false, true, domain.TrayQuery{Activity: true})
		if s := latest(t, e); len(s.History.AI) != 0 || db.reads != 0 {
			t.Fatal("flyout loaded dashboard")
		}
		e.SetView(true, false, domain.TrayQuery{})
		if s := latest(t, e); len(s.History.AI) != 1 || db.reads != 1 || len(s.ActivityDays) != 1 {
			t.Fatal("dashboard not restored")
		}
		e.SetView(false, false, domain.TrayQuery{})
		if s := latest(t, e); len(s.History.AI) != 0 || len(s.ActivityDays) != 0 {
			t.Fatal("dashboard retained")
		}
	})
}

func TestActivityRefreshAndClearDuringRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(calendarStore)
		db.fail = errors.New("busy")
		var starts int
		keys := testSource{"key_stats", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			starts++
			if starts == 1 {
				emit(domain.Event{Keys: &domain.KeyMinute{MinuteMS: time.Now().Truncate(time.Minute).UnixMilli(), ObservedMS: 100, Counts: domain.KeyCounts{Alpha: 2}}})
				<-ctx.Done()
				return emit(domain.Event{Keys: &domain.KeyMinute{MinuteMS: time.Now().Truncate(time.Minute).UnixMilli(), ObservedMS: 50, Counts: domain.KeyCounts{Alpha: 4}}})
			}
			<-ctx.Done()
			return nil
		}}
		e := New(db, []domain.Collector{keys})
		e.SetKeyboard(true)
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		first := latest(t, e)
		if db.reads != 1 || len(first.ActivityDays) != 1 || len(db.writes) != 1 {
			t.Fatal("initial", db)
		}
		e.Select(domain.Days30)
		synctest.Wait()
		if db.reads != 1 {
			t.Fatal("range switch refreshed calendar")
		}
		if err := e.Clear(t.Context(), "keys"); !errors.Is(err, domain.ErrClearCompact) {
			t.Fatal(err)
		}
		synctest.Wait()
		if starts != 2 || latest(t, e).ActivityDays != nil || first.ActivityDays[0].Keystrokes != 1 {
			t.Fatal("stale after delete", starts)
		}
		if err := e.Shutdown(t.Context()); err != nil || len(db.writes) != 1 {
			t.Fatal("old delta reinserted", err, db.writes)
		}
	})
}

func TestKeyboardUnexpectedExitBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		e := New(new(testStore), []domain.Collector{testSource{"key_stats", func(ctx context.Context, _ []domain.Cursor, _ func(domain.Event) error) error {
			if calls.Add(1) > 1 {
				<-ctx.Done()
			}
			return nil
		}}})
		e.SetKeyboard(true)
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		e.Select(domain.Days7)
		synctest.Wait()
		if calls.Load() != 1 {
			t.Fatal("bypassed backoff")
		}
		time.Sleep(restartBackoffs[0] + time.Second)
		if err := e.Shutdown(t.Context()); err != nil || calls.Load() != 2 {
			t.Fatal(err, calls.Load())
		}
	})
}

func TestRollupScheduleWithoutRetention(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		e := New(db, nil)
		e.SetRetentionDays(0)
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(t.Context())
		time.Sleep(time.Second)
		if latest(t, e).RollingUp || db.rollups.Load() != 0 {
			t.Fatal("unexpected rollup")
		}
		e.SetHistory(domain.HistorySettings{AutoRollup: true})
		synctest.Wait()
		time.Sleep(time.Second)
		if !latest(t, e).RollingUp || db.rollups.Load() != 1 {
			t.Fatal("missing rollup")
		}
		time.Sleep(3 * time.Second)
		if latest(t, e).RollingUp || db.rollups.Load() != 2 || len(db.prunes) > 0 {
			t.Fatal(db.rollups.Load(), db.prunes)
		}
	})
}

func TestAIUsageRollupSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(testStore)
		e := New(db, nil)
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(t.Context())
		time.Sleep(2 * time.Second)
		if db.aiRollups.Load() != 1 || db.rollups.Load() != 0 {
			t.Fatal("independent AI rollup did not run")
		}
		time.Sleep(30 * time.Minute)
		if db.aiRollups.Load() != 2 {
			t.Fatal("missing half-hour rollup", db.aiRollups.Load())
		}
	})
}

type tokenStore struct {
	testStore
	window atomic.Pointer[domain.Window]
}

func (db *tokenStore) ReadAITokens(_ context.Context, w domain.Window) (domain.TokenUsage, error) {
	db.window.Store(&w)
	return domain.TokenUsage{Range: w.Range, Total: int64(len(db.writes))}, nil
}

func TestQuickViewTokenRange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := new(tokenStore)
		src := testSource{"ai:codex", func(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
			for range 2 {
				if err := emit(domain.Event{AI: &domain.AIPage{Usage: []domain.Usage{{AtMS: time.Now().UnixMilli()}}}}); err != nil {
					return err
				}
				time.Sleep(5 * time.Second)
			}
			<-ctx.Done()
			return nil
		}}
		e := New(db, []domain.Collector{src})
		e.SetAI(domain.AISettings{EnabledAgents: []string{"codex"}, UsageRefreshSeconds: 5})
		e.SetView(false, true, domain.TrayQuery{TokenRange: domain.Today})
		if err := e.Start(t.Context()); err != nil {
			t.Fatal(err)
		}
		defer e.Shutdown(context.Background())
		synctest.Wait()
		time.Sleep(7 * time.Second)
		if s := latest(t, e); s.QuickUsage == nil || s.QuickUsage.Range != domain.Today || s.QuickUsage.Total != 2 || len(s.History.AI) > 0 {
			t.Fatal(s.QuickUsage, db.writes)
		}
		now := time.Now()
		time.Sleep(domain.DayStart(now, 1).Sub(now) + time.Second)
		synctest.Wait()
		if w := db.window.Load(); w.FromMS != domain.DayStart(now, 1).UnixMilli() {
			t.Fatal(w)
		}
		e.SelectCustom(1, 2)
		e.SetView(true, true, domain.TrayQuery{TokenRange: domain.Days30})
		main := latest(t, e)
		if main.History.Window.ToMS != 2 || main.QuickUsage == nil || main.QuickUsage.Range != domain.Days30 || db.window.Load().ToMS <= 2 {
			t.Fatal(main.QuickUsage, main.History.Window)
		}
		e.SetView(true, true, domain.TrayQuery{TokenRange: domain.Days7})
		if s := latest(t, e); s.History != main.History || s.QuickUsage.Range != domain.Days7 {
			t.Fatal("quick view reloaded the dashboard", s.QuickUsage)
		}
		e.SetView(false, true, domain.TrayQuery{TokenRange: domain.Last24Hours})
		latest(t, e)
		w := db.window.Load()
		time.Sleep(16 * time.Second)
		latest(t, e)
		if next := db.window.Load(); next.FromMS <= w.FromMS || next.ToMS-next.FromMS != (24*time.Hour).Milliseconds() {
			t.Fatal(w, next)
		}
		e.SetView(false, false, domain.TrayQuery{TokenRange: domain.Last24Hours})
		if s := latest(t, e); s.QuickUsage != nil {
			t.Fatal("closed panel retained usage", s.QuickUsage)
		}
		w = db.window.Load()
		time.Sleep(16 * time.Second)
		synctest.Wait()
		if db.window.Load() != w {
			t.Fatal("collapsed menu bar queried usage")
		}
	})
}
