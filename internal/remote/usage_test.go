package remote

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestUsageScope(t *testing.T) {
	snap := &domain.Snapshot{LiveApps: []domain.AppResource{{Name: "/private/example/Browser", AppID: "secret", CPUPct: float64(runtime.NumCPU()) * 25, MemBytes: 300}}, Agents: domain.AgentResources{Live: []domain.AgentLive{{Agent: "codex", Processes: []domain.AgentProcess{{Name: "private", PID: 1234}}, Memory: 777, CPU: 16}}}}
	u := UsageFromSnapshot(snap, domain.Memory)
	if !u.valid() || len(u.Apps) != 1 || len(u.Agents) != 1 || *u.Apps[0].CPU != 25 || u.Apps[0].Memory != nil || u.Agents[0].Memory != nil {
		t.Fatal(u)
	}
	encoded, _ := json.Marshal(u)
	for _, item := range []string{"private", "secret", "PID", "Memory", "777", "1234"} {
		if strings.Contains(string(encoded), item) {
			t.Fatal(string(encoded))
		}
	}
	if u := UsageFromSnapshot(snap, domain.AIMonitor|domain.CPU); len(u.Agents) != 0 || u.Apps[0].CPU != nil {
		t.Fatal(u)
	}
	if u := UsageFromSnapshot(snap, domain.ActivityMonitor); len(u.Apps)+len(u.Agents) > 0 {
		t.Fatal(u)
	}
	if (Usage{Apps: []UsageRow{{Name: "spoof\nname", CPU: new(90.0)}}}).valid() {
		t.Fatal("control character accepted")
	}
	for _, name := range []string{"/", "\\", "  ", "\xff"} {
		snap.LiveApps = append(snap.LiveApps, domain.AppResource{Name: name, MemBytes: 400})
	}
	if u := UsageFromSnapshot(snap, 0); !u.valid() || len(u.Apps) != 1 || u.Apps[0].Name != "Browser" {
		t.Fatal("a malformed process hid the other readings", u.Apps)
	}
}

func TestUsageByDisplayName(t *testing.T) {
	unit := float64(runtime.NumCPU())
	s := &domain.Snapshot{LiveApps: []domain.AppResource{
		{Name: "/one/python3", AppID: "a", CPUPct: 25 * unit, MemBytes: 500 << 20},
		{Name: "/two/python3", AppID: "b", CPUPct: 10 * unit, MemBytes: 300 << 20},
		{Name: "other", CPUPct: 30 * unit, MemBytes: 700 << 20},
	}}
	u := UsageFromSnapshot(s, 0)
	for _, metric := range []domain.ResourceMask{domain.CPU, domain.Memory} {
		ranked := u.Ranked(metric, false)
		if len(ranked) != 2 || ranked[0].Name != "python3" || *ranked[0].CPU != 35 || *ranked[0].Memory != 800<<20 {
			t.Fatal("ranked before grouping", ranked)
		}
	}
	s.LiveApps[0].Omitted = domain.CPU
	ranked := UsageFromSnapshot(s, domain.Memory).Ranked(domain.CPU, false)
	if len(ranked) != 2 || *ranked[1].CPU != 10 || ranked[1].Memory != nil {
		t.Fatal("missing metrics", ranked)
	}
}

func TestStreamFailureDismissesLoadNotice(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithCancel(t.Context())
	note, closeNotice := context.WithCancel(ctx)
	defer cancel()
	defer closeNotice()
	d := Device{ID: "desk", Address: "test.invalid", Alert: true}
	c := &connection{ctx: ctx, cancel: cancel, cpu: streak{sent: true, dismiss: closeNotice}, memory: streak{sent: true}}
	m := &Monitor{ctx: ctx, active: map[string]*connection{d.ID: c}}
	m.run(ctx, d, c, 2)
	if c.err != ErrSSH || note.Err() == nil || c.cpu.sent || c.memory.sent {
		t.Fatal("stale alert after disconnect", c.err, note.Err())
	}
}

func TestPausedShareIsTemporary(t *testing.T) {
	m := &Monitor{ctx: t.Context(), server: &http.Server{}, sharingUsage: true}
	calls := 0
	m.SetUsageReader(func(context.Context) (Usage, error) { calls++; return Usage{}, nil })
	m.Pause(true)
	if _, err := m.sharedUsage(t.Context()); err != ErrOffline || calls != 0 {
		t.Fatal(err, calls)
	}
	m.Pause(false)
	if _, err := m.sharedUsage(t.Context()); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
}

func TestUsageRequiresNewGrantAndExplicitRequest(t *testing.T) {
	for _, allowed := range []bool{false, true} {
		id, err := newIdentity("127.0.0.1")
		if err != nil {
			t.Fatal(err)
		}
		id.IncludeUsage = allowed
		cert, err := x509.ParseCertificate(id.Cert)
		if err != nil {
			t.Fatal(err)
		}
		inv := invitation{cert: cert, token: id.Token}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		var calls atomic.Int32
		s := serve(l, id, func() (domain.SystemPoint, domain.ResourceMask) {
			return domain.SystemPoint{CPUCores: 8, CPUPct: new(12.0), AtMS: time.Now().UnixMilli()}, 0
		}, nil, func(context.Context) (Usage, error) {
			calls.Add(1)
			return Usage{Apps: []UsageRow{{Name: "Browser", CPU: new(42.0)}}}, nil
		})
		client := inv.client()
		request := func(path, token string, want int) string {
			req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://"+l.Addr().String()+path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			res, err := client.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			b, _ := io.ReadAll(res.Body)
			if res.StatusCode != want {
				t.Fatalf("status %s for %s", res.Status, path)
			}
			return string(b)
		}
		if b := request("/v1/system", id.Token, 200); strings.Contains(b, "Browser") {
			t.Fatal("unexpected process data")
		}
		request("/v1/usage", "invalid", 403)
		if calls.Load() != 0 {
			t.Fatal("unexpected reader")
		}
		if allowed {
			if b := request("/v1/usage", id.Token, 200); !strings.Contains(b, "Browser") || calls.Load() != 1 {
				t.Fatal(b)
			}
		} else {
			request("/v1/usage", id.Token, 403)
			if calls.Load() != 0 {
				t.Fatal("old grant was expanded")
			}
		}
		client.CloseIdleConnections()
		s.Close()
	}
}

func TestUsageProcessDeltas(t *testing.T) {
	prev := map[int64]procUsage{11: {name: "codex", seconds: 10, start: 2}, 12: {name: "node", seconds: 1, start: 4}, 13: {name: "other", seconds: 0, start: 1}}
	cur := map[int64]procUsage{}
	for _, line := range []string{"11 1 100 11 2 codex", "12 11 300 4 4 node", "13 1 700 8 9 other"} {
		pid, p, ok := parseUsageLine(line)
		if !ok {
			t.Fatal(line)
		}
		cur[pid] = p
	}
	u := processUsage(prev, cur, 2, 4)
	if !u.valid() || len(u.Agents) != 1 || *u.Agents[0].CPU != 50 || *u.Agents[0].Memory != 400 || u.Ranked(domain.CPU, false)[0].Name != "node" || u.Ranked(domain.Memory, false)[0].Name != "other" {
		t.Fatal(u)
	}
}

func TestHighLoadInspectsOnceBeforeNotification(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("local POSIX test fixture")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "requests")
	t.Setenv("SHIHEN_TEST_REQUESTS", calls)
	script := "#!/bin/sh\n/bin/cat >/dev/null\necho request >> \"$SHIHEN_TEST_REQUESTS\"\nprintf '42 1 1048576 1 5 codex\\n. 10\\n42 1 1048576 2 5 codex\\n. 11\\n'\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	d := Device{ID: "desk", Name: "Desk", Address: "test", Alert: true}
	c := &connection{ctx: t.Context(), points: []domain.SystemPoint{{CPUCores: 8}}}
	notices := make(chan LoadNotice, 8)
	m := &Monitor{cfg: config{Devices: []Device{d}}, active: map[string]*connection{d.ID: c}, onLoad: func(_ context.Context, n LoadNotice) { notices <- n }}
	now := time.Now()
	sample := func(seconds int, pct float64) {
		p := domain.SystemPoint{CPUPct: new(pct), MemTotal: new(int64(100)), MemUsed: new(int64(pct)), Refresh: 5}
		m.mu.Lock()
		m.checkLoadLocked(c, d, p, now.Add(time.Duration(seconds)*time.Second))
		m.mu.Unlock()
	}
	for i := 0; i < 60; i += 5 {
		sample(i, 95)
	}
	if _, err := os.Stat(calls); !os.IsNotExist(err) {
		t.Fatal("early inspection", err)
	}
	for i := 60; i < 90; i += 5 {
		sample(i, 95)
	}
	m.wg.Wait()
	if len(notices) != 2 {
		t.Fatal(len(notices))
	}
	for range 2 {
		n := <-notices
		if n.Device.ID != "desk" || len(n.Usage.Apps) != 1 || n.Usage.Apps[0].Name != "codex" || len(n.Usage.Agents) != 1 || *n.Usage.Agents[0].CPU != 12.5 {
			t.Fatal(n)
		}
	}
	if b, err := os.ReadFile(calls); err != nil || string(b) != "request\n" {
		t.Fatal("duplicate probes", string(b), err)
	}
	sample(90, 40)
	for i := 95; i <= 155; i += 5 {
		sample(i, 91)
	}
	m.wg.Wait()
	if len(notices) != 2 {
		t.Fatal("not rearmed")
	}
}

func TestSharedBootAlertsOnce(t *testing.T) {
	devices := []Device{{ID: "no-alert"}, {ID: "desk", Alert: true, Direct: true}, {ID: "alias", Alert: true, Direct: true}}
	notices := make(chan LoadNotice, 3)
	m := &Monitor{cfg: config{Devices: devices}, active: map[string]*connection{}, onLoad: func(_ context.Context, n LoadNotice) { notices <- n }}
	now := time.Now()
	for _, d := range devices {
		m.active[d.ID] = &connection{ctx: t.Context(), boot: "same-host"}
	}
	for i := 0; i <= 60; i += 5 {
		at := now.Add(time.Duration(i) * time.Second)
		p := domain.SystemPoint{AtMS: at.UnixMilli(), Refresh: 5, CPUPct: new(97.)}
		m.mu.Lock()
		for _, d := range devices {
			c := m.active[d.ID]
			c.points = appendPoint(c.points, p)
			m.checkLoadLocked(c, d, p, at)
		}
		m.mu.Unlock()
	}
	m.wg.Wait()
	v := m.View(now.Add(time.Minute), nil)
	if v.Online != 1 || v.Rows[2].Latest() == nil || len(notices) != 1 || (<-notices).Device.ID != "desk" {
		t.Fatal("notification and online peer disagree", v.Online, len(notices))
	}
}

func TestRemoteLoadWithoutDetails(t *testing.T) {
	d := Device{ID: "desk", Name: "Desk", Direct: true, Alert: true}
	c := &connection{ctx: t.Context(), points: []domain.SystemPoint{{CPUCores: 8}}}
	notices := make(chan LoadNotice, 2)
	m := &Monitor{cfg: config{Devices: []Device{d}}, active: map[string]*connection{d.ID: c}, onLoad: func(_ context.Context, n LoadNotice) { notices <- n }}
	now := time.Now()
	p := domain.SystemPoint{Refresh: 5, CPUPct: new(97.)}
	// A gap between readings cannot count toward the sustained load window.
	for _, i := range []int{0, 10, 20, 50, 60, 70, 80, 90, 100} {
		m.checkLoadLocked(c, d, p, now.Add(time.Duration(i)*time.Second))
	}
	m.wg.Wait()
	if len(notices) != 0 {
		t.Fatal("joined a gap")
	}
	m.checkLoadLocked(c, d, p, now.Add(110*time.Second))
	m.wg.Wait()
	if len(notices) != 1 {
		t.Fatal("missing notification")
	}
	n := <-notices
	if n.Device.ID != d.ID || n.Metric != domain.CPU || n.Percent != 97 || len(n.Usage.Apps) != 0 {
		t.Fatal(n)
	}
}

func TestLoadNoticeEndsOnViewOrRecovery(t *testing.T) {
	d := Device{ID: "desk", Alert: true, Direct: true}
	c := &connection{ctx: t.Context(), points: []domain.SystemPoint{{CPUCores: 4}}}
	var notices []context.Context
	m := &Monitor{cfg: config{Devices: []Device{d}}, active: map[string]*connection{d.ID: c}, onLoad: func(ctx context.Context, _ LoadNotice) { notices = append(notices, ctx) }}
	now := time.Now()
	sample := func(pct float64, steps int) {
		for range steps {
			m.mu.Lock()
			m.checkLoadLocked(c, d, domain.SystemPoint{Refresh: 5, CPUPct: new(pct)}, now)
			m.mu.Unlock()
			now = now.Add(5 * time.Second)
		}
		m.wg.Wait()
	}
	sample(93, 13)
	if len(notices) != 1 || notices[0].Err() != nil {
		t.Fatal("missing initial event")
	}
	done := m.BeginUsageView(d.ID)
	if notices[0].Err() == nil {
		t.Fatal("foreground view left notification active")
	}
	// The subscription belongs to this device even when Retry replaces the stream.
	c = &connection{ctx: t.Context(), points: []domain.SystemPoint{{CPUCores: 4}}}
	m.active[d.ID] = c
	sample(20, 1)
	sample(98, 13)
	done()
	sample(98, 15)
	if len(notices) != 1 {
		t.Fatal("repeated while viewing or after closing", len(notices))
	}
	sample(20, 1)
	sample(95, 13)
	if len(notices) != 2 {
		t.Fatal("did not rearm")
	}
	sample(89.9, 1)
	if notices[1].Err() != nil {
		t.Fatal("single slight dip cleared notification")
	}
	sample(20, 1)
	if notices[1].Err() == nil {
		t.Fatal("recovered alert left active")
	}
}

func TestRemoteAlertsBackgroundOptIn(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	for _, addr := range []string{"a", "b"} {
		if err := m.Save(Device{Address: addr, Alert: addr == "b"}, ""); err != nil {
			t.Fatal(err)
		}
	}
	m.SetLoadHandler(2, func(context.Context, LoadNotice) {})
	list := m.Devices()
	if len(m.active) != 1 || m.active[list[1].ID] == nil {
		t.Fatal("wrong background peers")
	}
	m.Watch(true, 2)
	m.Watch(false, 0)
	if len(m.active) != 1 {
		t.Fatal("background activity changed")
	}
	m.Pause(true)
	if len(m.active) != 0 {
		t.Fatal("connections retained on lock")
	}
}
