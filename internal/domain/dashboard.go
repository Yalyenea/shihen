package domain

import (
	"context"
	"time"
)

// Positive ranges count local calendar days. Last24Hours is a rolling window.
type Range int

const (
	Last24Hours Range = -2
	Custom      Range = -1
	Today       Range = 1
	Days3       Range = 3
	Days7       Range = 7
	Days14      Range = 14
	Days30      Range = 30
	Days90      Range = 90
)

// Window is the resolved half-open [FromMS, ToMS) interval for a Range in Location.
type Window struct {
	Range    Range
	FromMS   int64
	ToMS     int64
	Location *time.Location
}

// Activity summarizes foreground active, idle, unfiltered, switch, and focus metrics.
type Activity struct {
	ActiveMS     int64
	IdleMS       int64
	UnfilteredMS int64
	Sessions     int64
	Switches     int64
	FocusMS      int64
	FocusCount   int64
}

// AppTotal aggregates Activity for a single application.
type AppTotal struct {
	AppID string
	Name  string
	Activity
}

// Keyboard aggregates keystroke totals, coverage, cadence, top shortcuts, and heatmap frequencies.
type Keyboard struct {
	ObservedMS    int64
	Counts        KeyCounts
	Total         int64
	ActiveMinutes int64
	KPM           *float64
	Chords        [6]int64
	KeyCodes      map[int]int64
	Combos        []KeyCombo
}

// AIBucket aggregates AI token, request, and cost totals for an hour or day slot.
type AIBucket struct {
	InputTokens   int64
	CachedTokens  int64
	OutputTokens  int64
	Requests      int64
	CostUSDMicros int64
	Events        int64
	PricedEvents  int64
	CountedEvents int64
}

// Bucket aggregates Activity, Keyboard, AI, and sampled SystemPoint for an hour or day slot.
type Bucket struct {
	StartMS int64
	EndMS   int64
	Activity
	Keys      Keyboard
	AI        AIBucket
	AIByAgent map[string]AIBucket
	System    *SystemPoint
}

// AITotal aggregates AI usage metrics per AIGroup across the selected Window.
type AITotal struct {
	AIGroup
	InputTokens      *int64
	OutputTokens     *int64
	CachedTokens     *int64
	Credits          *float64
	CacheWriteTokens *int64
	ReasoningTokens  *int64 // Included in OutputTokens when reported.
	Requests         *int64
	Sessions         *int64
	CostUSDMicros    *int64
	Estimated        bool
	Partial          bool
	PartialCost      bool
	PartialRequests  bool
}

// History holds all persisted aggregates for the selected Window.
type History struct {
	Window Window
	Activity
	Apps       []AppTotal
	SysApps    []AppResource
	Keys       Keyboard
	Hours      []Bucket
	Days       []Bucket
	AI         []AITotal
	AISessions map[string]int64 // Distinct sessions by agent across models.
	Quotas     []Quota
	LiveQuotas []Quota `json:"-"`
}

// Snapshot is an immutable frame pushed from the service engine to the UI.
type Snapshot struct {
	HistoryRevision uint64 // advances only on a new history query, independently of live samples
	AsOfMS          int64
	LastCommitMS    int64
	Selected        Range
	CustomFromMS    int64
	CustomToMS      int64
	History         *History
	Current         *Foreground
	Recent          []SystemPoint
	LiveApps        []AppResource
	Status          []Status
	KeyboardEnabled bool
	IdleMinutes     int
	RetentionDays   int
}

// Dashboard is the sole interface between the service engine and the native UI.
type Dashboard interface {
	Updates() <-chan *Snapshot
	Select(Range)
	SelectCustom(fromMS, toMS int64)
	SetKeyboard(bool)
	SetIdleMinutes(int)
	SetRetentionDays(int)
	Stats(context.Context) (DBStats, error)
	Clear(context.Context, string) error
	Export(context.Context, Window, string, string) error
}
