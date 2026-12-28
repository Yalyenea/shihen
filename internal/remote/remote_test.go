package remote

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
)

func TestSSHAddress(t *testing.T) {
	for _, host := range []string{"work", "me@linux.local", "me@10.0.0.1:2222", "[fd00::1]:2200", "fd00::2"} {
		args, err := sshArgs(host, 5)
		if err != nil || !slices.Contains(args, "-oStrictHostKeyChecking=yes") || !slices.Contains(args, "-oBatchMode=yes") || args[len(args)-1] != "5" {
			t.Fatalf("%s: %v %v", host, err, args)
		}
	}
	for _, host := range []string{"", "-Ffile", "-oProxyCommand=x", "@box", "me@-v", "host | x", "x\ny", "host:0", "host:65536", "a@b@c", "box;exit", "127.0.0.1", "[::1]:22", "::ffff:127.0.0.1", "[::ffff:127.0.0.1]:22", "ssh://user:pass@host", "shihen://x#y.z"} {
		if _, err := sshArgs(host, 0); err != ErrAddress {
			t.Errorf("accepted %q", host)
		}
	}
}

func TestCounterIntervals(t *testing.T) {
	prev := counters{Clock: 35, Busy: 100, Idle: 300, Read: new(100.), Write: new(300.), Tx: new(4.)}
	cur := counters{sample: sample{OS: "linux", CPUCores: 4}, Clock: 37, Busy: 120, Idle: 380, Read: new(150.), Write: new(10.), Rx: new(15.), Tx: new(4.)}
	p := cur.delta(prev, 2)
	if p.CPUPct == nil || *p.CPUPct != 20 || *p.ReadBPS != 25 || p.WriteBPS != nil || p.RxBPS != nil || *p.TxBPS != 0 {
		t.Fatal(p)
	}
	for _, clock := range []float64{34, 35, 45} {
		cur.Clock = clock
		p = cur.delta(prev, 2)
		if p.CPUPct != nil || p.ReadBPS != nil || p.TxBPS != nil {
			t.Fatal(clock, p)
		}
	}
}

func TestDeviceTotals(t *testing.T) {
	now := time.Now()
	first := domain.SystemPoint{AtMS: now.UnixMilli(), CPUCores: 2, CPUPct: new(100.), GPUPct: new(40.), MemUsed: new(int64(4)), MemTotal: new(int64(8)), RxBPS: new(4.), TxBPS: new(0.)}
	second := domain.SystemPoint{AtMS: now.UnixMilli(), CPUCores: 6, CPUPct: new(0.), MemUsed: new(int64(16)), MemTotal: new(int64(32)), RxBPS: new(10.), TxBPS: new(3.)}
	snap := &domain.Snapshot{Recent: []domain.SystemPoint{first}}
	m := &Monitor{watching: true, cfg: config{Devices: []Device{{ID: "one"}, {ID: "alias"}, {ID: "paused", Paused: true}}}, active: map[string]*connection{
		"one":   {boot: "b", points: []domain.SystemPoint{second}},
		"alias": {boot: "b", points: []domain.SystemPoint{second}},
	}}
	v := m.View(now, snap)
	p := v.Total.Latest()
	if v.Online != 2 || v.Rows[2].Err != ErrDuplicate || v.Rows[3].Latest() != nil || p.CPUCores != 8 || *p.CPUPct != 25 || *p.GPUPct != 40 || *p.MemUsed != 20 || *p.MemTotal != 40 || *p.RxBPS != 14 || *p.TxBPS != 3 || p.ReadBPS != nil || *first.RxBPS != 4 {
		t.Fatalf("unexpected total: %+v", p)
	}
	m.active["one"].err = ErrOffline
	v = m.View(now, snap)
	if v.Online != 2 || v.Rows[1].Latest() != nil || v.Rows[2].Latest() == nil {
		t.Fatal("offline host should not suppress live alias")
	}
	m.active["alias"].err = ErrOffline
	if p := m.View(now, snap).Total.Latest(); p.CPUCores != 2 || *p.CPUPct != 100 {
		t.Fatalf("counted offline CPU %+v", p)
	}
	m.active["one"].err = nil
	// A small negative skew from lock ordering must not trigger ErrTimeout.
	if v = m.View(now.Add(-50*time.Millisecond), snap); v.Online != 2 || v.Rows[1].Err != nil || v.Total.Latest() == nil {
		t.Fatalf("small negative skew dropped live host: %+v", v.Rows[1])
	}
	if v = m.View(now.Add(time.Minute), snap); v.Online != 0 || v.Total.Latest() != nil || v.Rows[1].Err != ErrTimeout {
		t.Fatal("kept stale readings")
	}
}

func TestRecentWindow(t *testing.T) {
	var pts []domain.SystemPoint
	for i := range 2000 {
		pts = appendPoint(pts, domain.SystemPoint{AtMS: int64(i * 100)})
	}
	if len(pts) < 230 || len(pts) > 241 || pts[len(pts)-1].AtMS-pts[0].AtMS > domain.RecentSpan.Milliseconds() {
		t.Fatal("unbounded buffer")
	}
	if len(appendPoint(pts, domain.SystemPoint{AtMS: 1})) != 1 {
		t.Fatal("clock rollback")
	}
}

type testVault map[string][]byte

func (v testVault) Set(k string, b []byte) error { v[k] = b; return nil }
func (v testVault) Get(k string) ([]byte, error) { return v[k], nil }
func (v testVault) Delete(k string) error        { delete(v, k); return nil }

func TestSettingsAndCredentialIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	vault := testVault{}
	m := New(t.Context(), path, vault, nil)
	id, err := newIdentity("10.0.0.2")
	if err != nil {
		t.Fatal(err)
	}
	link := id.link("10.0.0.2")
	for _, invalid := range []string{"shihen://10.0.0.2", id.link("10.0.0.3"), id.link("1.1.1.1"), link + "\nX: injected"} {
		if _, err := parseLink(invalid); err != ErrPair {
			t.Fatal("bad link accepted")
		}
	}
	if err = m.Save(Device{Name: "desk", Direct: true}, link); err != nil {
		t.Fatal(err)
	}
	if err = m.Save(Device{Name: "Desk", Address: "elsewhere"}, ""); err != ErrDuplicate {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || bytes.Contains(b, []byte(id.Token)) || bytes.Contains(b, []byte(prefix)) {
		t.Fatal("secret in config or config unreadable")
	}
	m = New(t.Context(), path, vault, nil)
	d := m.config().Devices[0]
	d.Paused = true
	if err = m.Save(d, ""); err != nil {
		t.Fatal(err)
	}
	if !m.config().Devices[0].Paused || len(vault) != 1 {
		t.Fatal("edit lost secret or pause state")
	}
	if err = m.Remove(d.ID); err != nil || len(vault) != 0 || len(m.config().Devices) != 0 {
		t.Fatal("remove failed", err)
	}
}

func TestShareEndpoint(t *testing.T) {
	id, err := newIdentity("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(id.Cert)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := serve(listener, id, func() (domain.SystemPoint, domain.ResourceMask) {
		return domain.SystemPoint{AtMS: time.Now().UnixMilli(), CPUCores: 8, CPUPct: new(0.), MemUsed: new(int64(5)), MemTotal: new(int64(10)), RxBPS: new(45.), BatteryPct: new(75.)}, domain.Network | domain.Memory
	}, nil, nil)
	defer srv.Close()
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	defer client.CloseIdleConnections()
	get := func(token, path string, want int) []byte {
		t.Helper()
		req, err := http.NewRequest("GET", "https://"+listener.Addr().String()+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want || res.TLS.Version != tls.VersionTLS13 {
			t.Fatal(res.Status)
		}
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	get("invalid", "/v1/system", 403)
	get(id.Token, "/v1/history", 403)
	b := get(id.Token, "/v1/system", 200)
	var v sample
	if json.Unmarshal(b, &v) != nil || v.CPUPct == nil || *v.CPUPct != 0 || v.MemUsed != nil || v.RxBPS != nil || strings.Contains(string(b), "BatteryPct") {
		t.Fatal("missing or unexpected fields")
	}
}

func TestInvalidConfigIsNotReplaced(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	m := New(t.Context(), path, testVault{}, nil)
	if !errors.Is(m.Save(Device{Address: "desk"}, ""), ErrConfig) {
		t.Fatal("overwrote bad config")
	}
}

func TestSSHProbeExit(t *testing.T) {
	for _, tc := range []struct {
		code    int
		message string
		want    error
	}{
		{1, "Traceback (most recent call last): TypeError", ErrProbe},
		{1, "PermissionError: permission denied", ErrProbe},
		{64, "", ErrProbe}, {127, "", ErrProbe},
		{255, "Permission denied (publickey)", ErrAuth},
		{255, "Host key verification failed.", ErrTrust},
		{255, "Connection reset", ErrOffline},
	} {
		if got := sshExitError(tc.code, tc.message); got != tc.want {
			t.Fatalf("exit %d: got %v want %v", tc.code, got, tc.want)
		}
	}
}

func TestCanceledSSH(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := sshStream(ctx, "host", 1, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestTraySubscriptionSharesWorkers(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	for _, host := range []string{"first", "second"} {
		if err := m.Save(Device{Address: host}, ""); err != nil {
			t.Fatal(err)
		}
	}
	list := m.Devices()
	id := list[0].ID
	closePreview := m.Preview(3, nil)
	initial := m.active[id]
	if initial == nil || len(m.active) != 2 {
		t.Fatal("preview should subscribe to all active devices")
	}
	m.Watch(true, 3)
	closePreview()
	if len(m.active) != 2 || m.active[id] != initial || m.idle != nil {
		t.Fatal("closing preview interrupted the open dashboard")
	}
	stopTemperatures := m.RequestTemperatures()
	closePreview = m.Preview(3, nil)
	stopTemperatures()
	m.Watch(false, 0)
	if len(m.active) != 2 || m.active[id] != initial || m.idle != nil {
		t.Fatal("closing dashboard interrupted the open preview")
	}
	m.Pause(true)
	if len(m.active) != 0 {
		t.Fatal("continued polling during screen lock")
	}
	m.Pause(false)
	if len(m.active) != 2 {
		t.Fatal("did not restore the open preview")
	}
	list[0].Paused = true
	if err := m.Save(list[0], ""); err != nil {
		t.Fatal(err)
	}
	if len(m.active) != 1 || m.active[id] != nil {
		t.Fatal("paused host still connected")
	}
	closePreview()
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.active) != 1 || m.idle == nil {
		t.Fatal("closing the last view should briefly retain warm streams")
	}
	m.idle.Stop()
	m.idle = nil
	m.syncLocked()
	if len(m.active) != 0 {
		t.Fatal("local tray left a connection running")
	}
}

func TestPreviewLimitsConnections(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	for _, host := range []string{"first", "second"} {
		if err := m.Save(Device{Address: host}, ""); err != nil {
			t.Fatal(err)
		}
	}
	hidden := m.Devices()[1].ID
	closePreview := m.Preview(3, []string{TotalID, hidden})
	defer closePreview()
	if len(m.active) != 1 || m.active[hidden] != nil {
		t.Fatal("connected to a hidden device")
	}
	closeTotal := m.Preview(3, []string{hidden})
	if len(m.active) != 2 {
		t.Fatal("total needs every active device")
	}
	closeTotal()
	if len(m.active) != 1 || m.active[hidden] != nil {
		t.Fatal("kept an unneeded connection")
	}
	m.Watch(true, 3)
	if len(m.active) != 2 {
		t.Fatal("tray filters changed dashboard subscriptions")
	}
	m.Watch(false, 0)
	if len(m.active) != 1 || m.active[hidden] != nil {
		t.Fatal("failed to restore filtered preview")
	}
}

func TestPublishedReadingsStayImmutable(t *testing.T) {
	now := time.Unix(1800000000, 0)
	point := domain.SystemPoint{AtMS: now.UnixMilli(), CPUCores: 4, CPUPct: new(10.)}
	c := &connection{points: []domain.SystemPoint{point}}
	m := &Monitor{watching: true, cfg: config{Devices: []Device{{ID: "desk"}}}, active: map[string]*connection{"desk": c}}
	first := m.View(now, nil)
	second := m.View(now.Add(time.Second), nil)
	if first.Total.Latest() != second.Total.Latest() {
		t.Fatal("two surfaces duplicated a sample")
	}
	point.AtMS += 100
	point.CPUPct = new(60.)
	c.points = appendPoint(c.points, point)
	next := m.View(now.Add(100*time.Millisecond), nil)
	if *first.Rows[1].Latest().CPUPct != 10 || *first.Total.Latest().CPUPct != 10 || *next.Total.Latest().CPUPct != 60 {
		t.Fatal("coalescing changed a published frame")
	}
}

func TestIdentityAcrossEdits(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	vault := testVault{}
	m := New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), vault, nil)
	if err := m.Save(Device{Name: "Desk", Address: "desk-old"}, ""); err != nil {
		t.Fatal(err)
	}
	d := m.Devices()[0]
	m.Watch(true, 3)
	old := m.active[d.ID]
	d.Address = "desk-new"
	if err := m.Save(d, ""); err != nil {
		t.Fatal(err)
	}
	if m.Devices()[0].ID != d.ID || m.active[d.ID] == nil || m.active[d.ID] == old {
		t.Fatal("editing SSH address lost the device identity or reused the old connection")
	}
	m.Watch(false, 0)
	d.Direct = true
	for _, ip := range []string{"10.0.0.12", "10.0.0.14"} {
		key, err := newIdentity(ip)
		if err != nil {
			t.Fatal(err)
		}
		if err = m.Save(d, key.link(ip)); err != nil {
			t.Fatal(err)
		}
		if m.Devices()[0].ID != d.ID || len(vault) != 1 {
			t.Fatal("re-pairing changed identity or leaked a credential")
		}
	}
	if err := m.Remove(d.ID); err != nil || len(vault) != 0 {
		t.Fatal("credential not removed", err)
	}
}

type readOnlyVault struct{ testVault }

func (readOnlyVault) Delete(string) error { return errors.New("vault locked") }

func TestFailedDeviceRemovalCanBeRetried(t *testing.T) {
	path := filepath.Join(t.TempDir(), "devices.json")
	vault := testVault{}
	m := New(t.Context(), path, readOnlyVault{vault}, nil)
	id, err := newIdentity("10.0.0.4")
	if err != nil {
		t.Fatal(err)
	}
	link := id.link("10.0.0.4")
	if err := m.Save(Device{Name: "Studio", Direct: true, Paused: true}, link); err != nil {
		t.Fatal(err)
	}
	d := m.Devices()[0]
	if err := m.Remove(d.ID); err != ErrVault || len(m.Devices()) != 1 {
		t.Fatal("failed removal discarded the device", err)
	}
	restarted := New(t.Context(), path, vault, nil)
	if !slices.Equal(restarted.Devices(), []Device{d}) || string(vault["remote:"+d.ID]) != link {
		t.Fatal("settings and stored credentials diverged after failed removal")
	}
	if err := restarted.Remove(d.ID); err != nil || len(vault) != 0 {
		t.Fatal("could not retry removal", err)
	}
}
