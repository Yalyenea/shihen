//go:build (linux && !android) || windows

package collector

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestPortableAppResources(t *testing.T) {
	now := time.Unix(120, 0)
	first := processReading{id: "proc:x", name: "x", start: 10, cpu: time.Second, rss: 100, hasIO: true, read: 2048, written: 128}
	cur := first
	cur.cpu += 3 * time.Second
	cur.read += 4096
	cur.written = 0
	reused := first
	reused.start++
	reused.cpu += 30 * time.Second
	reused.written += 256
	s := portableAppSampler{
		prevAt: now.Add(-2 * time.Second),
		prev:   map[int32]processReading{1: first, 2: first},
		next:   map[int32]processReading{1: cur, 2: reused},
	}
	f := s.group(now, map[int32]float64{1: 5})
	if f.IntervalMS != 2000 || len(f.Apps) != 1 {
		t.Fatalf("invalid app frame: %+v", f)
	}
	a := f.Apps[0]
	if a.Procs != 2 || a.MemBytes != 200 || a.CPUPct != 150 || a.CPUMS != 3000 || a.GPUPct != 5 ||
		a.GPUMS != 100 || a.DiskReadBytes != 4096 || a.DiskReadBPS != 2048 || a.DiskWriteBytes != 0 || a.Omitted != domain.Network {
		t.Fatalf("unexpected process aggregation: %+v", a)
	}
	f = s.group(now.Add(time.Minute), nil)
	if a := f.Apps[0]; f.IntervalMS != 0 || a.CPUPct != 0 || a.DiskReadBPS != 0 || a.Omitted&domain.GPU == 0 {
		t.Fatal("invalid rates across sleep or absent GPU")
	}
}

func TestPortableProcessSnapshot(t *testing.T) {
	s := &portableAppSampler{ctx: t.Context(), off: domain.GPU | domain.Network}
	var point domain.SystemPoint
	now := time.Now()
	f := s.sample(now, &point)
	self := s.prev[int32(os.Getpid())]
	if f == nil || f.IntervalMS != 0 || self.id == "" || self.rss <= 0 {
		t.Fatalf("missing current process: %+v", self)
	}
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	if self.id != domain.ExecutableID(path) {
		t.Fatal("process sample does not match its executable")
	}
	t.Logf("sampled %d processes (%d apps) in %v", len(s.prev), len(f.Apps), time.Since(now))
	s.off = domain.Disk | domain.Memory | domain.GPU
	s.sample(now.Add(time.Second), &point)
	if self := s.prev[int32(os.Getpid())]; self.id == "" || self.hasIO || self.rss != 0 {
		t.Fatal("disabled resources still sampled")
	}
	s.off = domain.ActivityMonitor
	s.gpu = func(_ *domain.SystemPoint, apps bool) map[int32]float64 {
		if apps {
			t.Fatal("requested per-process GPU with apps disabled")
		}
		return nil
	}
	if s.sample(now, &point) != nil {
		t.Fatal("apps disabled")
	}
}
