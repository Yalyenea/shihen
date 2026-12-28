package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	"github.com/egoist/mygo/ui"
)

func agentSample(now time.Time) *domain.Snapshot {
	snap := sampleSnapshot(now.UnixMilli())
	snap.Agents = domain.AgentResources{
		Live: []domain.AgentLive{
			{Agent: "codex", CPU: 33, Memory: 5 << 30, Processes: []domain.AgentProcess{
				{PID: 23, ParentPID: 20, Name: "Chromium", Memory: 3 << 30, CPU: 21},
				{PID: 20, ParentPID: 1, Name: "codex", Memory: 2 << 30, CPU: 12},
			}},
			{Agent: "claude", CPU: 2, Memory: 512 << 20, Processes: []domain.AgentProcess{{PID: 30, ParentPID: 1, Name: "claude", Memory: 512 << 20, CPU: 2}}},
		},
		Spaces: []domain.AgentSpace{{Path: "/home/test/.codex", Reading: domain.AgentReading{Agent: "codex", Bytes: 11 << 30, AtMS: now.UnixMilli()}}, {Path: "/home/test/.claude", Reading: domain.AgentReading{Agent: "claude", Bytes: 528 << 20, AtMS: now.UnixMilli()}}},
		Alerts: []domain.AgentAlert{{Agent: "codex", Kind: domain.AgentMemory, StartMS: now.Add(-time.Minute).UnixMilli(), EndMS: now.UnixMilli(), Peak: 5 << 30, Process: "Chromium", ProcessValue: 3 << 30}},
		Recent: []domain.SystemPoint{{AtMS: now.UnixMilli(), CPUPct: new(35.0), MemUsed: new(int64(5<<30 + 512<<20))}},
	}
	return snap
}

func TestAgentResourcesNavigation(t *testing.T) {
	d := newFakeDashboard()
	d.initial = agentSample(time.Now())
	settings := domain.AISettings{EnabledAgents: []string{"codex", "claude"}}
	host := HostActions{AISettings: settings, AIAgents: settings.EnabledAgents, SetAI: func(v domain.AISettings) { settings = v }}
	var seen []domain.AgentAlert
	host.MarkAgentAlertsSeen = func(visible []domain.AgentAlert) { seen = visible }
	tt := ui.NewTester(RootWithHost(d, host), 960, 680)
	defer tt.Close()
	tt.SetLocale("en")
	waitForText(t, tt, "Terminal")
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(name, err, tt.Texts())
		}
		tt.Frame()
	}
	click("AI")
	click("Agent resources")
	click("Show processes · Codex")
	waitForText(t, tt, "Chromium")
	tt.SetDark(true)
	tt.Resize(560, 680)
	click("Storage")
	waitForText(t, tt, ".codex")
	tt.SetWindowActive(false)
	click("High usage")
	waitForText(t, tt, "Ongoing")
	if len(seen) != 0 {
		t.Fatal("read while inactive", seen)
	}
	tt.SetWindowActive(true)
	tt.Frame()
	if len(seen) != 1 || !seen[0].SameEvent(d.initial.Agents.Alerts[0]) {
		t.Fatal("focused log did not acknowledge alert", seen)
	}
	click("Alert settings")
	click("System notifications")
	if !settings.Limits("codex").Notify || settings.Limits("claude").Notify {
		t.Fatal(settings)
	}
}

func TestAgentDisclosureAndRanking(t *testing.T) {
	d := newFakeDashboard()
	d.initial = agentSample(time.Now())
	d.initial.Agents.Live = append(d.initial.Agents.Live, domain.AgentLive{Agent: "opencode"})
	for i := range 7 {
		p := domain.AgentProcess{PID: int32(100 + i), ParentPID: 20, Name: fmt.Sprintf("worker-%d", i), Memory: int64(i+1) << 20, CPU: float64(10 - i)}
		a := &d.initial.Agents.Live[0]
		a.Processes = append(a.Processes, p)
	}
	ids := []string{"codex", "claude", "opencode"}
	host := HostActions{AISettings: domain.AISettings{EnabledAgents: ids}, AIAgents: ids}
	tt := ui.NewTester(RootWithHost(d, host), 560, 880)
	defer tt.Close()
	tt.SetLocale("en")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(label, err, tt.Texts())
		}
		tt.Frame()
	}
	click("AI")
	click("Agent resources")
	if tt.HasText("OpenCode") {
		t.Fatal("inactive agent expanded")
	}
	click("Not running")
	if !tt.HasText("OpenCode") {
		t.Fatal("no inactive agent")
	}
	click("Show processes · Codex")
	if tt.HasText("worker-0") || !tt.HasText("worker-6") {
		t.Fatal("wrong memory ranking", tt.Texts())
	}
	click("Live usage · CPU")
	if !tt.HasText("worker-0") || tt.HasText("worker-6") {
		t.Fatal("CPU sorting did not change visible processes", tt.Texts())
	}
	click("Full process tree")
	if !tt.HasText("worker-6") {
		t.Fatal("full tree unavailable")
	}
	click("Alert settings")
	if tt.HasText("24-hour growth") {
		t.Fatal("storage thresholds expanded by default")
	}
	click("Storage alerts")
	if !tt.HasText("24-hour growth") {
		t.Fatal(tt.Texts())
	}
}

func TestAgentFolderDisclosureAndMonitoring(t *testing.T) {
	now := time.Now()
	snap := agentSample(now)
	ids := []string{"codex", "claude", "agy", "opencode", "gemini", "cursor"}
	for i, id := range ids[2:] {
		snap.Agents.Spaces = append(snap.Agents.Spaces, domain.AgentSpace{
			Path: "/home/test/." + id, Reading: domain.AgentReading{Agent: id, Bytes: int64(4-i) << 20, AtMS: now.UnixMilli()},
		})
	}
	host := HostActions{AISettings: domain.AISettings{EnabledAgents: ids}}
	st := &appState{windowState: newWindowState(ui.NewSignal(snap), DefaultTrayConfig(), nil, host), host: host}
	st.agentMode.Set(agentStorage)
	tt := ui.NewTester(func() { viewAgentResources(st) }, 560, 760)
	defer tt.Close()
	tt.Frame()
	if tt.HasText(".cursor") || !tt.HasText(".gemini") {
		t.Fatal("expected the five largest directories", tt.Texts())
	}
	for _, label := range []string{locales.ShowAll(), locales.Collapse()} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if tt.HasText(".cursor") != (label == locales.ShowAll()) {
			t.Fatal(label, tt.Texts())
		}
	}
	st.recording.Set(domain.HistorySettings{MonitorOff: domain.Disk})
	tt.Frame()
	if tt.HasText(".codex") || !tt.HasText(locales.NoMonitors()) {
		t.Fatal("disabled monitor still showing folder data", tt.Texts())
	}
	if len(tt.Untracked()) != 0 || len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.StaticEffects())
	}
}

func TestAgentMemoryChoices(t *testing.T) {
	snap := agentSample(time.Now())
	cfg := TrayConfig{Style: TrayStyleCompact, HideRanking: true, QuickHidden: domain.SystemMetrics | domain.ActivityMonitor | domain.AIMonitor, QuickAgentMemory: true}
	if s := FormatTrayTitleWithConfig(snap, cfg); strings.Contains(s, "AGT") {
		t.Fatal(s)
	}
	var target Destination
	tt := ui.NewTester(Flyout(ui.NewSignal(snap), 0, cfg, nil, func(p Destination) { target = p }, nil, nil), 348, 540)
	defer tt.Close()
	tt.SetLocale("en")
	tt.Frame()
	if tt.HasText("Claude") || !tt.HasText("5.50 GiB") {
		t.Fatal("expected compact memory summary", tt.Texts())
	}
	if err := tt.Click("Agent memory"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("5.50 GiB") || !tt.HasText("Claude") {
		t.Fatal(tt.Texts())
	}
	if err := tt.Click("Show processes · Codex"); err != nil || target.Agent != "codex" || target.Page != PageAI {
		t.Fatal(err, target)
	}
	cfg.TrayAgentMemory = true
	cfg.QuickAgentMemory = false
	if s := FormatTrayTitleWithConfig(snap, cfg); !strings.Contains(s, "AGT 5.5G") {
		t.Fatal(s)
	}
	if cfg.Visible(domain.Memory).TrayAgentMemory || cfg.Visible(domain.AIMonitor).TrayAgentMemory {
		t.Fatal("disabled metric shown")
	}
}

func TestAgentSeenHidesIndicatorsOnly(t *testing.T) {
	snap := agentSample(time.Now())
	if cols := BuildTrayColumns(snap, TrayConfig{Style: TrayStyleIconOnly}); len(cols) != 0 {
		t.Fatal("an unread alert replaced the application icon", cols)
	}
	cfg := TrayConfig{Style: TrayStyleCompact, TrayAgentMemory: true}
	if !strings.Contains(FormatTrayTitleWithConfig(snap, cfg), "●") || agentWarning(snap) == "" {
		t.Fatal("missing indicator")
	}
	for _, col := range BuildTrayColumns(snap, cfg) {
		light, dark, ok := col.Top.color.Pair()
		if !ok || light.R == 0 || dark.R == 0 {
			t.Fatal("native tray needs concrete light and dark warning colors", col)
		}
	}
	snap.Agents.Alerts[0].Seen = true
	if strings.Contains(FormatTrayTitleWithConfig(snap, cfg), "●") || agentWarning(snap) != "" || trayAgentMemory(snap, cfg).color.IsSet() {
		t.Fatal("read alert still highlighted")
	}
	snap.Agents.Alerts = append(snap.Agents.Alerts, domain.AgentAlert{Agent: "claude", Kind: domain.AgentCPU, Peak: 85})
	if text := agentWarning(snap); !strings.Contains(text, "Claude") || strings.Contains(text, "Codex") {
		t.Fatal(text)
	}
}

func TestAgentKeyboardDuringRefresh(t *testing.T) {
	data := agentSample(time.Now())
	for i := range 6 {
		data.Agents.Live[0].Processes = append(data.Agents.Live[0].Processes, domain.AgentProcess{PID: int32(87 + i), ParentPID: 20, Name: fmt.Sprintf("child-%d", i)})
	}
	frame := ui.NewSignal(data)
	host := HostActions{AISettings: domain.AISettings{EnabledAgents: []string{"codex", "claude"}}}
	st := &appState{windowState: newWindowState(frame, DefaultTrayConfig(), nil, host), host: host}
	tt := ui.NewTester(func() { viewAgentResources(st) }, 960, 720)
	defer tt.Close()
	tt.Frame()
	key := func(label string, k ui.Key) {
		t.Helper()
		if err := tt.Focus(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Key(0, k)
		tt.Frame()
	}
	key(locales.AgentOpenProcess("Codex"), ui.KeyEnter)
	key(locales.AgentProcessTree(), ui.KeySpace)
	for i := range 3 {
		next := agentSample(time.Now())
		next.Agents.Live[0].Processes = data.Agents.Live[0].Processes
		next.Agents.Live[1].Memory = int64(4+i) << 30
		frame.Set(next)
		tt.Frame()
		if !tt.HasText("child-5") || !tt.Focused(locales.AgentProcessTree()) {
			t.Fatal("refresh lost focus or tree", i, tt.Texts())
		}
	}
	key(locales.AgentRules(), ui.KeyEnter)
	key(locales.AgentExtraRules(), ui.KeySpace)
	if !tt.HasText(locales.AgentDiskChange()) {
		t.Fatal("keyboard did not expand storage settings")
	}
}

func TestCurrentAgentNoticeIgnoresHistoryFilter(t *testing.T) {
	now := time.Now()
	data := agentSample(now)
	data.History.Window = domain.Window{Range: domain.Custom, FromMS: now.Add(-48 * time.Hour).UnixMilli(), ToMS: now.Add(-24 * time.Hour).UnixMilli(), Location: time.Local}
	seen := 0
	host := HostActions{MarkAgentAlertsSeen: func(events []domain.AgentAlert) { seen += len(events) }}
	st := &appState{windowState: newWindowState(ui.NewSignal(data), DefaultTrayConfig(), nil, host), host: host}
	tt := ui.NewTester(func() {
		st.historyFrame = ui.NewMemo(func() *domain.Snapshot { return data })
		agentLog(st)
	}, 920, 600)
	defer tt.Close()
	tt.Frame()
	seen = 0
	tt.SetWindowActive(false)
	tt.Frame()
	tt.SetWindowActive(true)
	tt.Frame()
	next := *data
	next.AsOfMS++
	st.snap.Set(&next)
	tt.Frame()
	if seen != 1 || !tt.HasText("Chromium") {
		t.Fatal("missing or repeated acknowledgement", seen, tt.Texts())
	}
}

func TestAgentFolderShares(t *testing.T) {
	one := domain.AgentSpace{Path: "agents/main", Reading: domain.AgentReading{Agent: "codex", Bytes: 1024}}
	shared := one
	shared.Reading.Agent = "claude"
	sub := domain.AgentSpace{Path: "agents/main/sub", Reading: domain.AgentReading{Agent: "pi", Bytes: 512}}
	other := domain.AgentSpace{Path: "agents/main-sibling", Reading: domain.AgentReading{Agent: "agy", Bytes: 512}}
	if n, included := folderShares([]domain.AgentSpace{one, shared, sub, other}); n != 1536 || included[0] || !included[1] || !included[2] || included[3] {
		t.Fatal(n, included)
	}
}
