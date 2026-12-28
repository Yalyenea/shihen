//go:build !android && !ios

package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAgentOptIn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	p := loadAppPrefs(path)
	if len(p.AISettings.EnabledAgents) != 0 || p.AISettings.Disabled {
		t.Fatal("fresh installation should show AI without starting tools", p.AISettings)
	}
	p.AISettings = p.AISettings.WithAgent("pi", true)
	p.SeenAgentStorage = []string{"pi:disk"}
	if err := saveAppPrefs(path, p); err != nil {
		t.Fatal(err)
	}
	p = loadAppPrefs(path)
	if !slices.Equal(p.SeenAgentStorage, []string{"pi:disk"}) {
		t.Fatal(p.SeenAgentStorage)
	}
	if !slices.Equal(p.AISettings.EnabledAgents, []string{"pi"}) {
		t.Fatal(p.AISettings)
	}
	p.AISettings = p.AISettings.WithAgent("pi", false)
	if err := saveAppPrefs(path, p); err != nil {
		t.Fatal(err)
	}
	if got := loadAppPrefs(path); len(got.AISettings.EnabledAgents) != 0 {
		t.Fatal(got.AISettings)
	}
}

func TestAgentPreferencesUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	for _, tc := range []struct {
		input  string
		want   []string
		paused bool
	}{
		{`{"theme":"dark"}`, nil, false},
		{`{"ai":{"disabled":true,"disabled_agents":["agy","claude","qoder","qoder-cn","opencode","codex"]}}`, []string{"pi"}, true},
		{`{"ai":{"enabled_agents":[],"disabled_agents":["pi"]}}`, nil, false},
		{`{"ai":{"enabled_agents":["kimi","pi"]}}`, []string{"kimi", "pi"}, false},
	} {
		input, want := tc.input, tc.want
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		p := loadAppPrefs(path)
		if !slices.Equal(p.AISettings.EnabledAgents, want) || p.AISettings.Disabled != tc.paused {
			t.Fatal(input, p.AISettings)
		}
		if err := saveAppPrefs(path, p); err != nil {
			t.Fatal(err)
		}
		got := loadAppPrefs(path)
		if !slices.Equal(got.AISettings.EnabledAgents, want) || got.AISettings.Disabled != p.AISettings.Disabled {
			t.Fatal("changed after save", got.AISettings)
		}
	}
}

func TestPartialAgentLimitPreferences(t *testing.T) {
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte(`{"ai":{"enabled_agents":["codex"],"agent_limits":{"codex":{"memory":0,"seconds":0,"notify":true}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	got := loadAppPrefs(path).AISettings.Limits("codex")
	if got.CPU != 30 || got.Memory != 0 || got.Disk != 10 || got.Seconds != 60 || !got.Orphans || !got.Notify {
		t.Fatal(got)
	}
}
