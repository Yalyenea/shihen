package domain

import (
	"encoding/json"
	"slices"
	"time"
)

type QuotaSource struct {
	Agent      string
	Refreshing bool
}

// An empty selection enables no agents. Pausing preserves the selection.
type AISettings struct {
	UsageRefreshSeconds int                    `json:"usage_refresh_seconds,omitempty"`
	AgentLimits         map[string]AgentLimits `json:"agent_limits,omitempty"`
	Disabled            bool                   `json:"disabled,omitempty"`
	EnabledAgents       []string               `json:"enabled_agents,omitempty"`
}

// Zero preserves each tool's native scan interval.
func (s AISettings) UsageRefresh() time.Duration {
	switch s.UsageRefreshSeconds {
	case 5, 15, 30, 60:
		return time.Duration(s.UsageRefreshSeconds) * time.Second
	}
	return 0
}

func (s AISettings) Selected(agent string) bool {
	return slices.Contains(s.EnabledAgents, agent)
}

func (s AISettings) WithAgent(agent string, enabled bool) AISettings {
	if s.Selected(agent) == enabled {
		return s
	}
	s.EnabledAgents = slices.Clone(s.EnabledAgents)
	if enabled {
		s.EnabledAgents = append(s.EnabledAgents, agent)
	} else {
		s.EnabledAgents = slices.DeleteFunc(s.EnabledAgents, func(id string) bool { return id == agent })
	}
	return s
}

func (s *AISettings) UnmarshalJSON(data []byte) error {
	type current AISettings
	var saved struct {
		current
		DisabledAgents []string `json:"disabled_agents"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	*s = AISettings(saved.current)
	// Only the original seven collectors existed when preferences used an
	// exclusion list. Never implicitly opt users into later additions.
	if saved.EnabledAgents == nil && saved.DisabledAgents != nil {
		for _, id := range []string{"codex", "claude", "opencode", "qoder", "qoder-cn", "pi", "agy"} {
			if !slices.Contains(saved.DisabledAgents, id) {
				s.EnabledAgents = append(s.EnabledAgents, id)
			}
		}
	}
	return nil
}
