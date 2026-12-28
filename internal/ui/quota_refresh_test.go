package ui

import (
	"testing"
	"time"

	"shihen/internal/domain"
	"shihen/internal/locales"

	"github.com/egoist/mygo/ui"
)

func TestQuotaActions(t *testing.T) {
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.QuotaSources = []domain.QuotaSource{{Agent: "codex"}, {Agent: "agy"}}
	d := newFakeDashboard()
	d.initial = snap
	var requests []string
	request := func(id string) { requests = append(requests, id) }
	host := HostActions{RefreshQuotas: request, AISettings: domain.AISettings{EnabledAgents: []string{"codex", "agy", "opencode"}}}
	tt := ui.NewTester(RootWithHost(d, host), 960, 1240)
	defer tt.Close()
	tt.SetLocale("zh-Hans")
	waitForText(t, tt, "Terminal")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err, tt.Texts())
		}
		tt.Frame()
	}
	click(locales.RefreshQuotas())
	click("AI")
	tt.Resize(560, 720)
	tt.SetDark(true)
	click(locales.SourceLabel("Codex"))
	label := locales.RefreshAgentQuota("Codex")
	if err := tt.Focus(label); err != nil {
		t.Fatal(err, tt.Texts())
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	click(locales.SourceLabel("OpenCode"))
	if tt.HasText(locales.RefreshQuotas()) {
		t.Fatal("refresh for an unsupported client")
	}
	if len(requests) != 2 || requests[0] != "all" || requests[1] != "codex" {
		t.Fatal(requests)
	}
	if len(tt.Untracked())+len(tt.OwnedWrites())+len(tt.StaticEffects()) != 0 {
		t.Fatal(tt.Untracked(), tt.OwnedWrites(), tt.StaticEffects())
	}
}

func TestQuotaActionsInFlyout(t *testing.T) {
	snap := sampleSnapshot(time.Now().UnixMilli())
	snap.Selected = domain.Custom
	snap.CustomToMS = snap.AsOfMS - 3600_000
	snap.QuotaSources = []domain.QuotaSource{{Agent: "codex"}}
	sig := ui.NewSignal(snap)
	var count int
	act := FlyoutActions{RefreshQuotas: func(id string) {
		if id != "all" {
			t.Error(id)
		}
		count++
	}}
	tt := ui.NewTester(DeviceFlyout(sig, 0, DefaultTrayConfig(), nil, func(Destination) { t.Error("refresh navigated") }, nil, nil, act), 348, 900)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click(locales.RefreshQuotas()); err != nil {
		t.Fatal(err, tt.Texts())
	}
	next := *snap
	next.QuotaSources = []domain.QuotaSource{{Agent: "codex", Refreshing: true}}
	sig.Set(&next)
	tt.Frame()
	_ = tt.Click(locales.RefreshQuotas())
	if count != 1 {
		t.Fatal("busy refresh accepted", count)
	}
	sig.Set(snap)
	tt.Frame()
	if err := tt.Click(locales.RefreshQuotas()); err != nil || count != 2 {
		t.Fatal(err, count)
	}
	history := ui.NewTester(func() { quotaRefreshButton(sig, nil, act.RefreshQuotas, false) }, 440, 120)
	defer history.Close()
	history.Frame()
	if history.HasText(locales.RefreshQuotas()) {
		t.Fatal("old date range offers live refresh")
	}
}
