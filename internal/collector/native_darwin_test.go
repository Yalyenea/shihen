//go:build darwin && !ios

package collector

import (
	"context"
	"math"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shihen/internal/domain"
)

// Resolve signatures only. Do not request access or create a global tap.
func TestPlatformBindings(t *testing.T) {
	if !hasTap() || !hasSysctl() || !hasPower() || !hasProcessInfo() || !hasIOGPU() || !hasLibproc() || !hasMachHost() || callback() == 0 {
		t.Fatal("unavailable system symbols")
	}
	v := cfString("示例")
	defer cf.release(v)
	if text(v) != "示例" {
		t.Fatal("CFString conversion")
	}
}

func TestDisabledAppSampler(t *testing.T) {
	s := newAppSampler(t.Context(), domain.HistorySettings{MonitorOff: domain.ActivityMonitor}).(*darwinAppSampler)
	var pt domain.SystemPoint
	if s.nettop != nil || s.sample(time.Now(), &pt) != nil || s.pids != nil {
		t.Fatal("per-process sampling should be off")
	}
}

func TestDarwinPerAppParsingAndSample(t *testing.T) {
	if pid, name, ok := parseCreator("pid 926, Obsidian Helper"); !ok || pid != 926 || name != "Obsidian Helper" {
		t.Fatalf("parseCreator: pid=%d name=%q ok=%v", pid, name, ok)
	}
	if pid, nc, ok := parseNettopLine("com.metacubex.C.34876,38844558,18741261,"); !ok || pid != 34876 || nc.name != "com.metacubex.C" || nc.rx != 38844558 || nc.tx != 18741261 {
		t.Fatalf("parseNettopLine: pid=%d nc=%+v ok=%v", pid, nc, ok)
	}
	if pid, c, ok := parseNettopLine("Editor, Inc.12,45,67,"); !ok || pid != 12 || c.name != "Editor, Inc" || c.rx != 45 || c.tx != 67 {
		t.Fatal(pid, c, ok)
	}
	if pid, uid, pcpu, rss, comm, ok := parsePSLine("423 88 39.7 120048 /System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer"); !ok || pid != 423 || uid != 88 || pcpu != 39.7 || rss != 120048 || comm != "/System/Library/PrivateFrameworks/SkyLight.framework/Resources/WindowServer" {
		t.Fatalf("parsePSLine: pid=%d uid=%d cpu=%.1f rss=%d comm=%q ok=%v", pid, uid, pcpu, rss, comm, ok)
	}
	id, name := appIdentityFromPath("/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Helpers/Google Chrome Helper (Renderer).app/Contents/MacOS/Google Chrome Helper (Renderer)", "")
	if id != "app:/Applications/Google Chrome.app" || name != "Google Chrome" {
		t.Fatalf("appIdentityFromPath: id=%q name=%q", id, name)
	}

	if times := cpuTimes(); times == nil || times.Idle+times.User+times.System <= 0 {
		t.Fatalf("invalid macOS CPU times: %+v", times)
	}
	var pt domain.SystemPoint
	memoryStats(&pt)
	diskSpace(&pt)
	if pt.MemTotal == nil || pt.MemUsed == nil || pt.MemApp == nil || pt.MemWired == nil || pt.MemCompressed == nil || pt.MemCached == nil || pt.MemPressure == nil {
		t.Fatalf("incomplete macOS memory stats: %+v", pt)
	}
	t.Logf("RAM used=%.2fG / %.2fG (app=%.2fG wired=%.2fG comp=%.2fG cached=%.2fG pressure=%s)",
		float64(*pt.MemUsed)/(1<<30), float64(*pt.MemTotal)/(1<<30),
		float64(*pt.MemApp)/(1<<30), float64(*pt.MemWired)/(1<<30),
		float64(*pt.MemCompressed)/(1<<30), float64(*pt.MemCached)/(1<<30), *pt.MemPressure)

	s := &darwinAppSampler{
		nettop: &nettopStream{},
		myUID:  os.Getuid(),
		pids:   make(map[int32]pidState, 256),
		pidBuf: make([]int32, 8),
	}
	if !hasLibproc() {
		t.Fatal("libproc unavailable")
	}
	allPIDs := s.listPIDs()
	if !slices.Contains(allPIDs, 1) || !slices.Contains(allPIDs, int32(os.Getpid())) {
		t.Fatalf("listPIDs (%d pids) missing launchd or current process %d", len(allPIDs), os.Getpid())
	}
	t.Logf("listed %d PIDs", len(allPIDs))
	f1 := s.sample(time.Now(), &pt)
	if f1 == nil || len(f1.Apps) == 0 {
		t.Fatalf("expected live apps on first sample, got %+v", f1)
	}
	if self := s.pids[int32(os.Getpid())]; !self.hasRusage || self.appID == "" {
		t.Fatalf("current process missing from resource sample: %+v", self)
	}
	sorted := slices.Clone(f1.Apps)
	slices.SortFunc(sorted, func(a, b domain.AppResource) int {
		if b.MemBytes > a.MemBytes {
			return 1
		}
		if b.MemBytes < a.MemBytes {
			return -1
		}
		return 0
	})
	for i := 0; i < len(sorted) && i < 10; i++ {
		t.Logf("top mem #%d: %-20s %6.1f MB (procs=%d)", i+1, sorted[i].Name, float64(sorted[i].MemBytes)/(1<<20), sorted[i].Procs)
	}
	time.Sleep(150 * time.Millisecond)
	f2 := s.sample(time.Now(), &pt)
	if f2 == nil || f2.IntervalMS <= 0 || len(f2.Apps) == 0 {
		t.Fatalf("expected delta sample, got %+v", f2)
	}
}

func TestConcurrentProcessState(t *testing.T) {
	// Exercise thread changes between native calls, including pool cleanup.
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 1000 {
				var pt domain.SystemPoint
				processState(&pt, 0)
				if pt.Thermal == nil || pt.LowPower == nil {
					t.Error("missing process state")
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestDarwinThermalAndPower(t *testing.T) {
	for state, want := range map[int64]string{-1: "", 0: "nominal", 1: "fair", 2: "serious", 3: "critical", 4: ""} {
		if got := thermalStateName(state); got != want {
			t.Fatalf("thermalStateName(%d) = %q, want %q", state, got, want)
		}
	}
	for _, invalid := range []float64{-1, 0, 10000, 65535, math.NaN(), math.Inf(1)} {
		if got := batteryMinutes(invalid); got != nil {
			t.Fatalf("batteryMinutes(%v) = %d, want nil", invalid, *got)
		}
	}
	if got := batteryMinutes(125); got == nil || *got != 125 {
		t.Fatalf("batteryMinutes(125) = %v, want 125", got)
	}
	if got := batteryMinutes(9999); got == nil || *got != 9999 {
		t.Fatalf("batteryMinutes(9999) = %v, want 9999", got)
	}

	var pt domain.SystemPoint
	power(&pt, 0)
	if pt.Thermal == nil || !slices.Contains([]string{"nominal", "fair", "serious", "critical"}, *pt.Thermal) {
		t.Fatalf("unexpected Thermal: %v", pt.Thermal)
	}
	if pt.LowPower == nil {
		t.Fatal("expected LowPower to be populated")
	}
	t.Logf("thermal=%s lowPower=%v onAC=%v charging=%v batteryMin=%v", *pt.Thermal, *pt.LowPower, pt.OnAC != nil && *pt.OnAC, pt.Charging != nil && *pt.Charging, pt.BatteryMin)
}

func TestOtherUserProcsCache(t *testing.T) {
	calls := 0
	s := &darwinAppSampler{
		visible: true,
		myUID:   501,
		fetchRootProc: func(int) map[int32]psEntry {
			calls++
			return map[int32]psEntry{1: {rss: int64(calls)}}
		},
	}
	t0 := time.Unix(1000, 0)
	if got := s.otherUserProcs(t0, nil); calls != 1 || got[1].rss != 1 {
		t.Fatalf("first fetch: calls=%d got=%+v", calls, got)
	}
	if got := s.otherUserProcs(t0.Add(2*time.Second), nil); calls != 1 || got[1].rss != 1 {
		t.Fatalf("2s cache hit: calls=%d got=%+v", calls, got)
	}
	if got := s.otherUserProcs(t0.Add(5*time.Second), nil); calls != 1 || got[1].rss != 1 {
		t.Fatalf("5s cache hit: calls=%d got=%+v", calls, got)
	}
	if got := s.otherUserProcs(t0.Add(6*time.Second), nil); calls != 2 || got[1].rss != 2 {
		t.Fatalf("6s refresh: calls=%d got=%+v", calls, got)
	}
	// Background mode relaxes /bin/ps cache to 30s, and skips it when per-app history is off.
	s.visible = false
	if got := s.otherUserProcs(t0.Add(20*time.Second), nil); calls != 2 || got[1].rss != 2 {
		t.Fatalf("bg 14s cache hit: calls=%d got=%+v", calls, got)
	}
	if got := s.otherUserProcs(t0.Add(36*time.Second), nil); calls != 3 || got[1].rss != 3 {
		t.Fatalf("bg 30s refresh: calls=%d got=%+v", calls, got)
	}
	s.cfg.AppsOff = true
	if got := s.otherUserProcs(t0.Add(90*time.Second), nil); calls != 3 || got != nil {
		t.Fatalf("bg AppsOff should skip /bin/ps: calls=%d got=%+v", calls, got)
	}
	// Verify desiredNettopSec pacing in foreground vs background.
	if sec := desiredNettopSec(domain.HistorySettings{Refresh: 2}, true); sec != 2 {
		t.Fatalf("visible nettop sec = %d, want 2", sec)
	}
	if sec := desiredNettopSec(domain.HistorySettings{Refresh: 2}, false); sec != 10 {
		t.Fatalf("background nettop sec = %d, want 10", sec)
	}
	if sec := desiredNettopSec(domain.HistorySettings{Refresh: 2, AppsOff: true}, false); sec != 0 {
		t.Fatalf("background AppsOff nettop sec = %d, want 0", sec)
	}
	if sec := desiredNettopSec(domain.HistorySettings{Refresh: 2, AppsOmit: domain.Network}, false); sec != 0 {
		t.Fatalf("background AppsOmit network nettop sec = %d, want 0", sec)
	}
}

func TestKeysPermissionPollAndRetry(t *testing.T) {
	// Ensure real symbols are initialized before swapping for this test.
	_ = hasTap()
	origTap := tap
	origHasTap := hasTap
	origRelease := cf.release
	origInterval := keyPollInterval
	t.Cleanup(func() {
		tap = origTap
		hasTap = origHasTap
		cf.release = origRelease
		keyPollInterval = origInterval
	})

	keyPollInterval = 10 * time.Millisecond
	hasTap = func() bool { return true }
	cf.release = func(uintptr) {}

	var allowed atomic.Bool
	var runErrOnce atomic.Bool
	var invalidates atomic.Int32
	var created atomic.Int32
	tap.allowed = func() bool { return allowed.Load() }
	tap.create = func(uint32, uint32, uint32, uint64, uintptr, uintptr) uintptr {
		return uintptr(created.Add(1))
	}
	tap.source = func(uintptr, uintptr, int64) uintptr { return 100 }
	tap.invalidate = func(uintptr) { invalidates.Add(1) }
	tap.loop = func() uintptr { return 200 }
	tap.add = func(uintptr, uintptr, uintptr) {}
	tap.remove = func(uintptr, uintptr, uintptr) {}
	tap.enable = func(uintptr, bool) {}
	tap.run = func(uintptr, float64, bool) int32 {
		if runErrOnce.Swap(false) {
			return 1
		}
		time.Sleep(5 * time.Millisecond)
		return 2
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()

	states := make(chan domain.State, 16)
	done := make(chan error, 1)
	d := &desktop{}
	go func() {
		done <- d.runKeys(ctx, nil, func(e domain.Event) error {
			if e.Status != nil {
				states <- e.Status.State
			}
			return nil
		})
	}()

	waitState := func(want domain.State) {
		t.Helper()
		select {
		case got := <-states:
			if got != want {
				t.Fatalf("got state %q, want %q", got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("timed out waiting for state %q", want)
		}
	}

	// Starts denied, then grants without restart -> Active.
	waitState(domain.NeedsPermission)
	allowed.Store(true)
	waitState(domain.Active)

	// Tap error while ctx is live -> reports Error, cleans up, retries to Active.
	runErrOnce.Store(true)
	waitState(domain.Error)
	waitState(domain.Active)
	if invalidates.Load() < 1 {
		t.Fatalf("expected tap cleanup before retry, invalidates=%d", invalidates.Load())
	}

	// Permission revoked while running -> reports NeedsPermission, cleans up, then re-attaches when re-granted.
	allowed.Store(false)
	runErrOnce.Store(true)
	waitState(domain.NeedsPermission)
	allowed.Store(true)
	waitState(domain.Active)

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("runKeys returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runKeys did not exit on cancel")
	}
}
