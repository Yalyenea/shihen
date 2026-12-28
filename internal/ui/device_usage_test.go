package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"shihen/internal/domain"
	"shihen/internal/remote"
)

func TestDeviceUsageNotice(t *testing.T) {
	n := remote.LoadNotice{Device: remote.Device{Name: "Studio"}, Percent: 94, Metric: domain.Memory, Usage: remote.Usage{Apps: []remote.UsageRow{{Name: "Browser", Memory: new(int64(4 << 30))}, {Name: "Editor", Memory: new(int64(1 << 30))}}, Agents: []remote.UsageRow{{Name: "codex", Memory: new(int64(2 << 30))}}}}
	title, body := RemoteNotification(n)
	if !strings.Contains(title, "Studio") || !strings.Contains(body, "94.0%") || !strings.Contains(body, "Browser") || !strings.Contains(body, "Codex") || strings.Contains(body, "Editor") {
		t.Fatal(title, body)
	}
	n.Usage = remote.Usage{}
	_, body = RemoteNotification(n)
	if !strings.Contains(body, "94.0%") || strings.Contains(body, "Browser") {
		t.Fatal(body)
	}
}

func TestDeviceNotificationOpensRankings(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	if err := m.Save(remote.Device{Address: "desk"}, ""); err != nil {
		t.Fatal(err)
	}
	d := newFakeDashboard()
	d.initial = agentSample(time.Now())
	nav := ui.NewSignal(Destination{})
	tt := ui.NewTester(RootWithHost(d, HostActions{Devices: m, NavSignal: nav}), 960, 680)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	nav.Set(Destination{Page: PageSystem, DeviceID: m.Devices()[0].ID, Metric: domain.Memory, DeviceUsage: true})
	waitForText(t, tt, "占用详情 · 内存")
	if !tt.HasText("desk") {
		t.Fatal(tt.Texts())
	}
}
func TestDeviceUsageOnlyWhenViewed(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	m := remote.New(t.Context(), filepath.Join(t.TempDir(), "devices.json"), nil, nil)
	if err := m.Save(remote.Device{Address: "desk"}, ""); err != nil {
		t.Fatal(err)
	}
	host := HostActions{Devices: m}
	snap := agentSample(time.Now())
	snap.LiveApps = []domain.AppResource{{Name: "Editor", CPUPct: 75, MemBytes: 2 << 30}}
	st := &appState{windowState: newWindowState(ui.NewSignal(snap), DefaultTrayConfig(), nil, host), host: host}
	st.page.Set(PageSystem)
	st.sysTab.Set(sysTabDevices)
	st.deviceID.Set(remote.LocalID)
	tt := ui.NewTester(func() { st.bindDevices(); viewDevices(st) }, 960, 700)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	tt.Frame()
	if tt.HasText("Editor") {
		t.Fatal("opened without request")
	}
	if err := tt.Click("占用详情"); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Frame()
	if tt.HasText("合计") {
		t.Fatal("comparison stayed open in details")
	}
	if !tt.HasText("Editor") || !tt.HasText("Codex") {
		t.Fatal(tt.Texts())
	}
	memOnly := agentSample(time.Now())
	for i := range memOnly.Recent {
		memOnly.Recent[i].CPUPct = nil
	}
	memOnly.LiveApps = []domain.AppResource{{Name: "Editor", MemBytes: 2 << 30, Omitted: domain.CPU}}
	st.snap.Set(memOnly)
	tt.Frame()
	if tt.HasText("占用详情 · CPU") || tt.HasText("排序:CPU") || !tt.HasText("Editor") || st.deviceMetric.Peek() != domain.Memory {
		t.Fatal("missing CPU should not be a sort target", tt.Texts())
	}
	st.snap.Set(snap)
	tt.Frame()
	tt.SetDark(true)
	tt.Resize(560, 730)
	tt.Frame()
	if err := tt.Click("占用详情 · 内存"); err != nil || st.deviceMetric.Peek() != domain.Memory {
		t.Fatal(err, tt.Texts())
	}
	tt.SetWindowActive(false)
	tt.Frame()
	if tt.HasText("Editor") {
		t.Fatal("details retained in background")
	}
	tt.SetWindowActive(true)
	tt.Frame()
	if err := tt.Click("实时"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("Editor") {
		t.Fatal("details still visible")
	}
}
