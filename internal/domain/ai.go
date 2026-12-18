package domain

import "slices"

// AISettings keeps individual choices while collection is paused globally.
// The zero value retains collection for existing installations.
type AISettings struct {
	Disabled       bool     `json:"disabled,omitempty"`
	DisabledAgents []string `json:"disabled_agents,omitempty"`
}

func (s AISettings) Selected(agent string) bool {
	return !slices.Contains(s.DisabledAgents, agent)
}

func (s AISettings) WithAgent(agent string, enabled bool) AISettings {
	s.DisabledAgents = slices.Clone(s.DisabledAgents)
	if enabled {
		s.DisabledAgents = slices.DeleteFunc(s.DisabledAgents, func(id string) bool { return id == agent })
	} else if s.Selected(agent) {
		s.DisabledAgents = append(s.DisabledAgents, agent)
	}
	return s
}
