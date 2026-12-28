package domain

import (
	"context"
	"errors"
	"time"
)

var ErrClearCompact = errors.New("data cleared but database compaction failed")

// State describes the operational health of a collector capability.
type State string

const (
	Active          State = "active"
	NeedsPermission State = "needs_permission"
	Unsupported     State = "unsupported"
	Error           State = "error"
)

type Permission string

const (
	InputMonitoring Permission = "input_monitoring"
	KeyboardDevice  Permission = "keyboard_device"
	DesktopSession  Permission = "desktop_session"
	SessionFolder   Permission = "session_folder"
)

// Status reports the state of a specific (Source, Capability) pair.
type Status struct {
	Source     string
	Capability string
	State      State
	Permission Permission
	Detail     string
	CheckedMS  int64
	LastOKMS   int64
}

// Collector produces telemetry observations until ctx is canceled.
type Collector interface {
	ID() string
	Run(ctx context.Context, resume []Cursor, emit func(Event) error) error
}

// UsageCollector can reschedule local scans without restarting a session reader.
type UsageCollector interface {
	Collector
	SetUsageRefresh(time.Duration)
}

// A quota collector can listen for manual refreshes during its current run.
// A new channel is supplied after each restart or change of agent selection.
type QuotaCollector interface {
	Collector
	WithQuotaRequests(<-chan struct{}) Collector
}

// Event carries exactly one non-nil payload per emission.
// Service attaches Collector.ID() as Source when routing events.
type Event struct {
	QuotaRefreshed bool // Final status for an explicit refresh, after any quota samples.
	Status         *Status
	Foreground     *Foreground
	Keys           *KeyMinute
	System         *SystemPoint
	AppResources   *AppResourceFrame
	AI             *AIPage
}

// Cursor tracks incremental ingestion progress for an AI stream.
type Cursor struct {
	Source     string
	StreamHash string
	Generation string
	Position   int64
	UpdatedMS  int64
}

// Store is the single-writer SQLite persistence boundary.
type Store interface {
	ReadAgentSpace(context.Context, int64) ([]AgentReading, error)
	LastStorageAlerts(context.Context, int64) ([]AgentAlert, error)
	ReadDashboard(context.Context, Window) (History, error)
	ReadAITokens(context.Context, Window) (TokenUsage, error)
	ReadTray(context.Context, Window, TrayQuery) (History, error)
	AppTrendReader
	QuotaTrendReader
	LoadCursors(ctx context.Context, source string) ([]Cursor, error)
	Write(ctx context.Context, batch Batch) error
	ReadActivity(ctx context.Context, now time.Time) ([]ActivityDay, error)
	Read(ctx context.Context, window Window) (History, error)
	Prune(ctx context.Context, beforeMS int64) error
	RollupAI(ctx context.Context, now time.Time) error
	CompactQuotas(ctx context.Context, now time.Time) (more bool, err error)
	RollupSystem(ctx context.Context, now time.Time) (more bool, err error)
	CountBefore(ctx context.Context, beforeMS int64) (int64, error)
	RecordStorageDay(ctx context.Context, now time.Time) error
	Stats(ctx context.Context) (DBStats, error)
	Clear(ctx context.Context, scope string) error
	// Export may run concurrently with collection.
	Export(ctx context.Context, window Window, format, path string) error
	Close() error
}
