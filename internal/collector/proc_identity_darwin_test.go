//go:build darwin && !ios

package collector

import "testing"

func TestMacHelperEvidence(t *testing.T) {
	host := processIdentity{appID: "app:/Applications/Example.app", appName: "Example", bundle: "test.example"}
	live := map[int32]pidState{33: {processIdentity: host, startAbstime: 10}}
	owners := map[string]processIdentity{host.bundle: host}
	child := pidState{processIdentity: processIdentity{appID: "app:/other/Example.app", appName: "Example", bundle: "test.example.server", parent: 33}, startAbstime: 30}
	if got := processOwner(child, live, owners); got != host {
		t.Fatal("matching app helper", got)
	}
	live[34] = child
	worker := pidState{processIdentity: processIdentity{appID: "app:/other/Worker.app", bundle: child.bundle + ".worker", parent: 34}, startAbstime: 40}
	if got := processOwner(worker, live, owners); got != host {
		t.Fatal("multi-level helper", got)
	}
	child.bundle = "test.example2.server"
	if got := processOwner(child, live, owners); got != child.processIdentity {
		t.Fatal("unrelated app merged by parent or name", got)
	}
	child.bundle = "test.example.server"
	child.startAbstime = 5
	if got := processOwner(child, live, owners); got != child.processIdentity {
		t.Fatal("reused parent PID", got)
	}
	child.parent = 1
	child.container = host.bundle
	if got := processOwner(child, live, owners); got != host {
		t.Fatal("service container", got)
	}
	owners[host.bundle] = processIdentity{}
	if got := processOwner(child, live, owners); got != child.processIdentity {
		t.Fatal("ambiguous service", got)
	}
}
