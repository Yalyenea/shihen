package domain

import (
	"encoding/json"
	"maps"
	"time"
)

const (
	AgentCPU          = "cpu"
	AgentMemory       = "memory"
	AgentDisk         = "disk"
	AgentGrowth       = "growth"
	AgentOrphans      = "orphans"
	AgentScanInterval = 30 * time.Minute
)

// Limits use whole-machine CPU percent and binary GiB. Zero disables a rule.
type AgentLimits struct {
	CPU     int  `json:"cpu"`
	Memory  int  `json:"memory"`
	Disk    int  `json:"disk"`
	Growth  int  `json:"growth"`
	Orphans bool `json:"orphans"`
	Seconds int  `json:"seconds"`
	Notify  bool `json:"notify,omitempty"`
}

func defaultAgentLimits() AgentLimits {
	return AgentLimits{CPU: 30, Memory: 4, Disk: 10, Growth: 1, Orphans: true, Seconds: 60}
}

func (v *AgentLimits) UnmarshalJSON(data []byte) error {
	type limits AgentLimits
	next := limits(defaultAgentLimits())
	if err := json.Unmarshal(data, &next); err != nil {
		return err
	}
	*v = AgentLimits(next)
	return nil
}

func (s AISettings) Limits(id string) AgentLimits {
	if v, ok := s.AgentLimits[id]; ok {
		if v.Seconds <= 0 {
			v.Seconds = defaultAgentLimits().Seconds
		}
		v.CPU, v.Memory, v.Disk, v.Growth = max(0, v.CPU), max(0, v.Memory), max(0, v.Disk), max(0, v.Growth)
		return v
	}
	return defaultAgentLimits()
}

func (s AISettings) WithLimits(id string, v AgentLimits) AISettings {
	s.AgentLimits = maps.Clone(s.AgentLimits)
	if s.AgentLimits == nil {
		s.AgentLimits = make(map[string]AgentLimits)
	}
	s.AgentLimits[id] = v
	return s
}

type AgentProcess struct {
	PID, ParentPID int32
	Name           string
	CPU            float64
	Memory         int64
	Orphan         bool
	IncludesRSS    bool
	Omitted        ResourceMask
}

type AgentLive struct {
	Agent       string
	IncludesRSS bool
	CPU         float64
	Memory      int64
	Omitted     ResourceMask
	Processes   []AgentProcess
}

type AgentReading struct {
	Agent       string
	AtMS, Bytes int64
}

type AgentSpace struct {
	Path             string
	Reading          AgentReading
	Missing, Partial bool
}

// Delta uses the closest reading to the requested boundary. A long gap
// cannot stand in for a day or a week of growth.
func (r AgentReading) Delta(samples []AgentReading, boundary int64) (int64, bool) {
	var base AgentReading
	best := AgentScanInterval.Milliseconds() + 1
	for _, p := range samples {
		if p.Agent != r.Agent || p.AtMS >= r.AtMS {
			continue
		}
		gap := max(p.AtMS-boundary, boundary-p.AtMS)
		if gap < best {
			base, best = p, gap
		}
	}
	return r.Bytes - base.Bytes, base.AtMS != 0
}

type AgentAlert struct {
	Seen           bool `json:"-"`
	Resumed        bool `json:"-"`
	Resolved       bool `json:"-"`
	Agent, Kind    string
	StartMS, EndMS int64
	Peak           float64
	Process        string
	ProcessValue   float64
}

func (a AgentAlert) SameEvent(b AgentAlert) bool {
	return a.Agent == b.Agent && a.Kind == b.Kind && a.StartMS == b.StartMS
}

type AgentResources struct {
	SeenStorage []string
	Pending     []AgentAlert
	Recent      []SystemPoint
	Live        []AgentLive
	Spaces      []AgentSpace
	Readings    []AgentReading
	Alerts      []AgentAlert
	Scanning    bool
}
