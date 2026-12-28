package collector

import (
	"encoding/json"
	"strings"
	"testing"

	"shihen/internal/domain"
)

func TestAgentExecutableEvidence(t *testing.T) {
	for _, tc := range []struct{ path, comm, want string }{
		{"/tools/claude/versions/2.1.72", "2.1.72", "claude"},
		{"/tools/demo/versions/2.1.72", "2.1.72", "2.1.72"},
		{"/bin/node", "node", "node"},
		{"/bin/node", "claude", "claude"},
		{"/bin/codex-aarch64-apple-darwin", "codex-aarch64-ap", "codex-aarch64-apple-darwin"},
	} {
		if got := processExecutableName(tc.path, tc.comm); got != tc.want {
			t.Error(tc, got)
		}
	}
}

func TestProcessGroupSnapshots(t *testing.T) {
	index := make(map[string]int)
	g := newProcessGroups(index, 3)
	id := domain.ExecutableID("/private/tools/demo")
	other := domain.ExecutableID("/bin/demo")
	if id == other || strings.Contains(id, "private") {
		t.Fatal("executable identity")
	}
	g.add(id, "Demo", 123, 1, domain.AppResource{Name: "Main", CPUPct: 1, CPUMS: 20, MemBytes: 50, DiskReadBPS: 5, DiskReadTotal: 25, NetRxBytes: 3, ObservedMS: 2000})
	g.add(id, "Demo", 124, 123, domain.AppResource{Name: "Helper", CPUPct: 2, CPUMS: 40, MemBytes: 10, DiskReadBPS: 6, DiskReadTotal: 26, Omitted: domain.Network, ObservedMS: 2000})
	g.add(other, "Demo", 125, 1, domain.AppResource{Name: "External", MemBytes: 2, Omitted: domain.Network, ObservedMS: 2000})
	a := g.apps[0]
	if len(g.apps) != 2 || a.Procs != 2 || a.CPUPct != 3 || a.CPUMS != 60 || a.MemBytes != 60 || a.MemPeakBytes != 60 || a.DiskReadBPS != 11 || a.DiskReadTotal != 51 || a.NetRxBytes != 3 || a.Omitted != 0 || a.ObservedMS != 2000 {
		t.Fatal(g.apps)
	}
	// Reusing the index on the next tick cannot change an earlier snapshot.
	fresh := newProcessGroups(index, 1)
	fresh.add(id, "Demo", 1, 0, domain.AppResource{Name: "New"})
	p := a.Processes
	if p == nil || p.PID != 124 || p.ParentPID != 123 || p.Next == nil || p.Next.Name != "Main" || p.Next.Next != nil {
		t.Fatal(p)
	}
	data, err := json.Marshal(a)
	if err != nil || strings.Contains(string(data), "Helper") || strings.Contains(string(data), "PID") {
		t.Fatal(err, string(data))
	}
}
