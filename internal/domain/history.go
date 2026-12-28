package domain

import "time"

// ResourceMask values are persisted in preferences and app_sys_metrics.omitted.
type ResourceMask uint16

const (
	CPU ResourceMask = 1 << iota
	GPU
	Memory
	Disk
	Network
	Power
	Thermal
	ActivityMonitor
	KeyboardMonitor
	AIMonitor
	AppMetrics    = CPU | GPU | Memory | Disk | Network
	SystemMetrics = AppMetrics | Power | Thermal
)

// A zero value keeps all previously recorded categories enabled.
type HistorySettings struct {
	MonitorOff   ResourceMask   `json:"monitor_off,omitempty"`
	Refresh      RefreshSeconds `json:"refresh_seconds,omitempty"`
	AutoRollup   bool           `json:"auto_rollup,omitempty"`
	AppMinutes   int            `json:"app_minutes,omitempty"`
	ActivityOff  bool           `json:"activity_off,omitempty"`
	SystemOff    bool           `json:"system_off,omitempty"`
	AppsOff      bool           `json:"apps_off,omitempty"`
	SystemOmit   ResourceMask   `json:"system_omit,omitempty"`
	AppsOmit     ResourceMask   `json:"apps_omit,omitempty"`
	KeyCodesOff  bool           `json:"key_codes_off,omitempty"`
	ShortcutsOff bool           `json:"shortcuts_off,omitempty"`
}

// AppPeriod groups new per-app totals without changing live sampling.
func (s HistorySettings) AppPeriod() int {
	switch s.AppMinutes {
	case 1, 15, 60:
		return s.AppMinutes
	default:
		return 60
	}
}

func (s HistorySettings) Disabled(keyboard, ai bool) ResourceMask {
	off := s.MonitorOff
	if !keyboard {
		off |= KeyboardMonitor
	}
	if !ai {
		off |= AIMonitor
	}
	return off
}

type RefreshSeconds int

func (r RefreshSeconds) Seconds() int {
	switch r {
	case 1, 3, 5, 10:
		return int(r)
	default:
		return 2
	}
}

func (r RefreshSeconds) Duration() time.Duration {
	return time.Duration(r.Seconds()) * time.Second
}

// Treat gaps larger than three sample periods as a break (for example, sleep).
func (r RefreshSeconds) MaxGap() time.Duration {
	return 3 * r.Duration()
}
