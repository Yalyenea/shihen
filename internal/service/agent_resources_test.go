package service

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"shihen/internal/domain"
	"shihen/internal/storage"
)

func agentRunner(t *testing.T) *runner {
	t.Helper()
	r := &runner{Engine: New(&testStore{}, nil), byID: map[string]domain.Collector{"ai:codex": testSource{id: "ai:codex"}, "ai:claude": testSource{id: "ai:claude"}}, ai: domain.AISettings{EnabledAgents: []string{"codex", "claude"}}}
	r.configureAgents(t.Context())
	return r
}

func TestAgentTreeOwnershipAndPIDReuse(t *testing.T) {
	r := agentRunner(t)
	root := domain.ProcessResource{PID: 12, Started: 10, Name: "codex", MemBytes: 1 << 30}
	node := domain.ProcessResource{PID: 22, ParentPID: 12, Started: 20, Name: "node", MemBytes: 2 << 30, CPUPct: 32 * float64(runtime.NumCPU())}
	chrome := domain.ProcessResource{PID: 23, ParentPID: 22, Started: 21, Name: "Chromium", MemBytes: 2 << 30}
	nested := domain.ProcessResource{PID: 24, ParentPID: 22, Started: 22, Name: "claude.exe", MemBytes: 512 << 20}
	unrelated := domain.ProcessResource{PID: 25, ParentPID: 1, Started: 3, Name: "node", MemBytes: 6 << 30}
	frame := func(sec int, procs ...domain.ProcessResource) {
		f := domain.AppResourceFrame{AtMS: int64(sec) * 1000, IntervalMS: 2000}
		for i := range procs {
			f.Apps = append(f.Apps, domain.AppResource{Processes: &procs[i]})
		}
		r.agentFrame(f)
	}
	for i := 2; i <= 60; i += 2 {
		frame(i, chrome, nested, unrelated, root, node)
	}
	if len(r.Agents.Alerts) != 0 {
		t.Fatal("premature alert")
	}
	frame(62, root, node, chrome, nested, unrelated)
	agents := r.Agents.Live
	if len(agents) != 2 || agents[0].CPU != 32 || agents[0].Memory != 5<<30 || len(agents[0].Processes) != 3 || agents[1].Memory != 512<<20 || len(r.Agents.Alerts) != 2 {
		t.Fatal(agents, r.Agents.Alerts)
	}
	frame(64, root, node, chrome)
	if len(r.batch.AgentAlerts) != 2 || r.batch.AgentAlerts[0].EndMS != 64000 {
		t.Fatal("duplicate alert", r.batch.AgentAlerts)
	}
	node.ParentPID = 1
	node.CPUPct = 0
	for i := 66; i <= 126; i += 2 {
		frame(i, chrome, node, unrelated)
	}
	if !slices.ContainsFunc(r.Agents.Alerts, func(a domain.AgentAlert) bool { return a.Kind == domain.AgentOrphans && a.Peak == 2 }) {
		t.Fatal("lost reparented children", r.Agents)
	}
	node.Started = 200
	frame(128, node, unrelated)
	if len(r.Agents.Live[0].Processes) != 0 || len(r.Agents.Alerts) != 0 {
		t.Fatal("recycled PID still attributed")
	}
	frame(130, root, node)
	frame(200, root, node)
	if len(r.Agents.Alerts) != 0 {
		t.Fatal("joined samples across gap")
	}
	r.ai.Disabled = true
	r.configureAgents(t.Context())
	if len(r.Agents.Live) != 0 || len(r.Agents.Recent) != 0 || len(r.agent.tracking) != 0 {
		t.Fatal("monitor not stopped")
	}
}

func TestAgentDiskBaselinesAndPause(t *testing.T) {
	r := agentRunner(t)
	now := time.Now()
	p := domain.AgentReading{AtMS: now.UnixMilli(), Agent: "codex", Bytes: 12 << 30}
	r.Agents.Readings = []domain.AgentReading{{Agent: "claude", AtMS: now.Add(-24 * time.Hour).UnixMilli(), Bytes: 3 << 30}, {Agent: "codex", AtMS: now.Add(-22 * time.Hour).UnixMilli(), Bytes: 6 << 30}}
	r.Agents.Spaces = []domain.AgentSpace{{Reading: p}}
	r.checkAgentSpace()
	if len(r.batch.AgentAlerts) != 1 || r.batch.AgentAlerts[0].Kind != domain.AgentDisk {
		t.Fatal("missing baseline reported as growth", r.batch.AgentAlerts)
	}
	r.Agents.Readings = append(r.Agents.Readings, domain.AgentReading{Agent: "codex", AtMS: now.Add(-24 * time.Hour).UnixMilli(), Bytes: 10 << 30})
	r.checkAgentSpace()
	if len(r.batch.AgentAlerts) != 2 || r.batch.AgentAlerts[1].Peak != 2<<30 {
		t.Fatal(r.batch.AgentAlerts)
	}
	r.recording.MonitorOff = domain.Disk
	r.configureAgents(t.Context())
	if len(r.Agents.Alerts) != 0 || len(r.Agents.Spaces) != 0 {
		t.Fatal("disk paused", r.Agents)
	}
}

func TestAgentIndependentRules(t *testing.T) {
	r := agentRunner(t)
	root := domain.ProcessResource{PID: 5, Started: 1, Name: "codex", MemBytes: 5 << 30}
	child := domain.ProcessResource{PID: 6, ParentPID: 5, Started: 2, Name: "node", MemBytes: 128 << 20}
	frame := func(sec int64) {
		r.agentFrame(domain.AppResourceFrame{AtMS: sec * 1000, IntervalMS: 2000, Apps: []domain.AppResource{{Processes: &root}, {Processes: &child}}})
	}
	for at := int64(2); at <= 62; at += 2 {
		frame(at)
	}
	if !r.markAgentAlertsSeen(r.Agents.Alerts) {
		t.Fatal("missing memory event")
	}
	child.ParentPID = 1
	frame(64)
	r.recording.MonitorOff = domain.Disk | domain.CPU
	r.configureAgents(t.Context())
	frame(66)
	if a := r.Agents.Live[0]; a.Memory != 5<<30+128<<20 || !slices.ContainsFunc(a.Processes, func(p domain.AgentProcess) bool { return p.PID == child.PID && !p.Orphan }) {
		t.Fatal("settings lost or misclassified a child while its agent was still running", a)
	}
	if len(r.Agents.Alerts) != 1 || !r.Agents.Alerts[0].Seen || len(r.batch.AgentAlerts) != 1 {
		t.Fatal("memory event rearmed", r.Agents.Alerts)
	}
	limits := r.ai.Limits("codex")
	limits.Memory = 0
	r.ai = r.ai.WithLimits("codex", limits)
	r.configureAgents(t.Context())
	if len(r.Agents.Alerts) != 0 {
		t.Fatal("disabled rule remained active")
	}
}

func TestDetachedProcessFollowsOriginalRoot(t *testing.T) {
	r := agentRunner(t)
	root := domain.ProcessResource{PID: 5, Started: 1, Name: "codex"}
	launcher := domain.ProcessResource{PID: 6, ParentPID: 5, Started: 2, Name: "sh"}
	child := domain.ProcessResource{PID: 7, ParentPID: 6, Started: 3, Name: "node", MemBytes: 128 << 20}
	sample := func(second int64) {
		f := domain.AppResourceFrame{AtMS: second * 1000, IntervalMS: 2000, Apps: []domain.AppResource{{Processes: &child}, {Processes: &root}}}
		if second == 2 {
			f.Apps = append(f.Apps, domain.AppResource{Processes: &launcher})
		}
		r.agentFrame(f)
	}
	sample(2)
	child.ParentPID = 1
	for i := int64(4); i <= 66; i += 2 {
		sample(i)
	}
	if len(r.Agents.Alerts) != 0 || r.Agents.Live[0].Memory != 128<<20 {
		t.Fatal(r.Agents)
	}
	root.Started = 4
	for i := int64(68); i <= 128; i += 2 {
		sample(i)
	}
	if len(r.Agents.Alerts) != 1 || r.Agents.Alerts[0].Kind != domain.AgentOrphans {
		t.Fatal("PID reuse masked detached worker", r.Agents.Alerts)
	}
}

func TestAgentLimitsBetweenFrames(t *testing.T) {
	r := agentRunner(t)
	limits := r.ai.Limits("codex")
	adjust := func(cpu, seconds int) {
		limits.CPU, limits.Seconds = cpu, seconds
		r.ai = r.ai.WithLimits("codex", limits)
		r.configureAgents(t.Context())
	}
	high := func(at int64, pct float64) {
		r.trackAgent("codex", domain.AgentCPU, at*1000, pct, float64(limits.CPU), true, "worker", pct)
		r.activeAgentAlerts()
	}
	for at := int64(2); at <= 60; at += 2 {
		high(at, 31)
	}
	adjust(60, 60)
	high(62, 65)
	if len(r.Agents.Alerts) != 0 {
		t.Fatal("old threshold satisfied new duration")
	}
	adjust(60, 300)
	for at := int64(64); at <= 152; at += 2 {
		high(at, 65)
	}
	adjust(60, 60)
	if len(r.Agents.Alerts) != 1 || r.Agents.Alerts[0].StartMS != 62000 {
		t.Fatal(r.Agents.Alerts)
	}
	high(154, 0)
	if len(r.batch.AgentAlerts) != 1 || len(r.Agents.Alerts) != 0 {
		t.Fatal("lost event on immediate recovery")
	}
}

func TestAgentReadOnlyAppliesToCurrentOccurrence(t *testing.T) {
	r := agentRunner(t)
	const minute = 60_000
	sample := func(start int64) {
		for i := int64(0); i <= minute; i += 2000 {
			r.trackAgent("codex", domain.AgentCPU, start+i, 45, 30, true, "node", 35)
		}
		r.activeAgentAlerts()
	}
	sample(1000)
	first := r.Agents.Alerts
	if !r.markAgentAlertsSeen(first) || first[0].Seen || !r.Agents.Alerts[0].Seen {
		t.Fatal(first, r.Agents.Alerts)
	}
	r.trackAgent("codex", domain.AgentCPU, 63000, 61, 30, true, "node", 50)
	r.activeAgentAlerts()
	if !r.Agents.Alerts[0].Seen || r.Agents.Alerts[0].Peak != 61 || len(r.batch.AgentAlerts) != 1 {
		t.Fatal(r.Agents.Alerts)
	}
	r.trackAgent("codex", domain.AgentCPU, 65000, 8, 30, true, "", 0)
	sample(67000)
	if r.markAgentAlertsSeen(first) || r.Agents.Alerts[0].Seen || len(r.batch.AgentAlerts) != 2 {
		t.Fatal("new occurrence should be unread", r.Agents.Alerts)
	}
}

func TestAgentSeenDiskUntilRecovery(t *testing.T) {
	r := agentRunner(t)
	tick := time.Now()
	scan := func(size int64, partial bool) {
		tick = tick.Add(2 * time.Hour)
		r.Agents.Spaces = []domain.AgentSpace{{Reading: domain.AgentReading{Agent: "codex", AtMS: tick.UnixMilli(), Bytes: size}, Partial: partial}}
		r.checkAgentSpace()
		r.activeAgentAlerts()
	}
	scan(12<<30, false)
	r.markAgentAlertsSeen(r.Agents.Alerts)
	saved := r.Agents.SeenStorage
	if len(saved) != 1 {
		t.Fatal(saved)
	}
	r = agentRunner(t)
	r.Agents.SeenStorage = saved
	scan(13<<30, false)
	if !r.Agents.Alerts[0].Seen {
		t.Fatal("restart")
	}
	scan(0, true)
	scan(11<<30, false)
	if !r.Agents.Alerts[0].Seen {
		t.Fatal("partial scan rearmed alert")
	}
	scan(9<<30, false)
	if len(r.Agents.SeenStorage) != 0 || len(r.Agents.Alerts) != 0 {
		t.Fatal("not reset")
	}
	scan(12<<30, false)
	if r.Agents.Alerts[0].Seen {
		t.Fatal("new crossing suppressed")
	}
}

func TestAgentReadPublishedAndRestored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var saved []string
		for i := range 2 {
			source := testSource{"ai:codex", func(ctx context.Context, _ []domain.Cursor, _ func(domain.Event) error) error {
				<-ctx.Done()
				return nil
			}}
			e := New(&testStore{}, []domain.Collector{source})
			e.SetAI(domain.AISettings{EnabledAgents: []string{"codex"}})
			e.InitialSeenStorage = saved
			e.MeasureAgents = func(_ context.Context, ids []string) []domain.AgentSpace {
				return []domain.AgentSpace{{Reading: domain.AgentReading{AtMS: time.Now().UnixMilli(), Agent: ids[0], Bytes: 12 << 30}}}
			}
			if err := e.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			frame := latest(t, e)
			if len(frame.Agents.Alerts) != 1 || frame.Agents.Alerts[0].Seen != (i == 1) {
				t.Fatal(i, frame.Agents.Alerts)
			}
			if i == 0 {
				e.MarkAgentAlertsSeen(t.Context(), frame.Agents.Alerts)
				read := latest(t, e)
				if !read.Agents.Alerts[0].Seen || frame.Agents.Alerts[0].Seen {
					t.Fatal("wrong published read state")
				}
				saved = read.Agents.SeenStorage
			}
			if err := e.Shutdown(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestStorageEventSurvivesRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "usage.db")
	start := time.Now().Add(-3 * time.Hour).UnixMilli()
	scan := func(offset int64, size int64, seen []string) *runner {
		t.Helper()
		db, err := storage.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		r := agentRunner(t)
		r.store = db
		r.Agents.SeenStorage = seen
		if err := r.loadAgentReadings(ctx); err != nil {
			t.Fatal(err)
		}
		r.agent.cancel = func() {}
		r.receiveAgentSpace([]domain.AgentSpace{{Reading: domain.AgentReading{AtMS: start + offset, Agent: "codex", Bytes: size}}})
		if err := db.Write(ctx, r.batch); err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := scan(0, 12<<30, nil)
	first.markAgentAlertsSeen(first.Agents.Alerts)
	resumed := scan(7200000, 13<<30, first.Agents.SeenStorage)
	if a := resumed.Agents.Alerts; len(a) != 1 || a[0].StartMS != start || !a[0].Seen || !a[0].Resumed || a[0].Peak != 13<<30 {
		t.Fatal("lost the previous disk event", a)
	}
	low := scan(9000000, 3<<30, resumed.Agents.SeenStorage)
	again := scan(10000000, 11<<30, low.Agents.SeenStorage)
	if a := again.Agents.Alerts; len(a) != 1 || a[0].StartMS != start+10000000 || a[0].Seen || a[0].Resumed {
		t.Fatal("new disk event incorrectly resumed", a)
	}
}

func TestRestoreIndependentStorageRules(t *testing.T) {
	db, err := storage.Open(t.Context(), filepath.Join(t.TempDir(), "alerts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	start := time.Now().Add(-27 * time.Hour)
	r := agentRunner(t)
	r.store = db
	scan := func(hours int, size int64) {
		r.agent.cancel = func() {}
		r.receiveAgentSpace([]domain.AgentSpace{{Reading: domain.AgentReading{AtMS: start.Add(time.Duration(hours) * time.Hour).UnixMilli(), Agent: "codex", Bytes: size << 30}}})
	}
	restart := func() {
		t.Helper()
		if err := db.Write(t.Context(), r.batch); err != nil {
			t.Fatal(err)
		}
		next := agentRunner(t)
		next.store = db
		next.Agents.SeenStorage = r.Agents.SeenStorage
		if err := next.loadAgentReadings(t.Context()); err != nil {
			t.Fatal(err)
		}
		r = next
	}
	scan(0, 1)
	scan(3, 1)
	scan(24, 12)
	if len(r.Agents.Alerts) != 2 || !r.markAgentAlertsSeen(r.Agents.Alerts) {
		t.Fatal(r.Agents.Alerts)
	}
	scan(26, 13) // No sample near hour 2 for the growth calculation.
	restart()
	scan(27, 14)
	if len(r.Agents.Alerts) != 2 {
		t.Fatal(r.Agents.Alerts)
	}
	for _, a := range r.Agents.Alerts {
		if !a.Seen || !a.Resumed || a.StartMS != start.Add(24*time.Hour).UnixMilli() {
			t.Fatal("split continuous event", a)
		}
	}
	r.agent.cancel = func() {}
	r.receiveAgentSpace([]domain.AgentSpace{{Reading: domain.AgentReading{Agent: "codex"}, Missing: true}})
	restart()
	scan(28, 15)
	if len(r.Agents.Alerts) != 1 || r.Agents.Alerts[0].Resumed || r.Agents.Alerts[0].Seen {
		t.Fatal("recreated directory treated as previous event", r.Agents.Alerts)
	}
}

func TestAgentScanCancellation(t *testing.T) {
	r := agentRunner(t)
	started, stopped := make(chan struct{}), make(chan struct{})
	r.MeasureAgents = func(ctx context.Context, ids []string) []domain.AgentSpace {
		close(started)
		<-ctx.Done()
		close(stopped)
		return nil
	}
	r.scanAgentSpace(t.Context(), time.Now())
	<-started
	r.ai.Disabled = true
	r.configureAgents(t.Context())
	<-stopped
	if r.agent.results != nil || r.Agents.Scanning {
		t.Fatal("cancelled scan can still publish")
	}
}
